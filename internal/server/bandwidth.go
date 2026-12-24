package server

import (
	"context"
	"net/http"
	"sync"
	"time"
)

type shareRates struct {
	sync.Mutex
	active map[string]*shareRate
}
type shareRate struct {
	users int
	gate  chan struct{}
}
type pacedWriter struct {
	http.ResponseWriter
	ctx            context.Context
	rate           *shareRate
	bytesPerSecond int64
}

func (a *App) limitShare(w http.ResponseWriter, r *http.Request, s *Share) (http.ResponseWriter, func()) {
	if s.Bandwidth == 0 {
		return w, func() {}
	}
	pool := &a.bandwidth
	pool.Lock()
	defer pool.Unlock()
	if pool.active == nil {
		pool.active = make(map[string]*shareRate)
	}
	rate := pool.active[s.ID]
	if rate == nil {
		rate = &shareRate{gate: make(chan struct{}, 1)}
		pool.active[s.ID] = rate
	}
	rate.users++
	return &pacedWriter{w, r.Context(), rate, s.Bandwidth * 1024}, func() {
		pool.Lock()
		defer pool.Unlock()
		rate.users--
		if rate.users == 0 {
			delete(pool.active, s.ID)
		}
	}
}

// Serialize small slices across concurrent transfers on the same link.
func (w *pacedWriter) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		n := min(len(p), int(w.bytesPerSecond/10), 65536)
		select {
		case w.rate.gate <- struct{}{}:
		case <-w.ctx.Done():
			return total, w.ctx.Err()
		}
		timer := time.NewTimer(time.Duration(int64(n) * int64(time.Second) / w.bytesPerSecond))
		select {
		case <-timer.C:
		case <-w.ctx.Done():
			timer.Stop()
			<-w.rate.gate
			return total, w.ctx.Err()
		}
		<-w.rate.gate
		written, err := w.ResponseWriter.Write(p[:n])
		total += written
		if err != nil {
			return total, err
		}
		p = p[written:]
	}
	return total, nil
}
