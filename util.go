package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// ---------- env / config helpers ----------

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.ToLower(env(key, ""))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// parseSize parses "10GB", "512MB", "1.5G", "1024" into bytes (binary units).
func parseSize(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	if s == "" || s == "0" {
		return 0, nil
	}
	mult := int64(1)
	units := []struct {
		suf string
		m   int64
	}{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"T", 1 << 40}, {"G", 1 << 30}, {"M", 1 << 20}, {"K", 1 << 10}, {"B", 1}}
	for _, u := range units {
		if strings.HasSuffix(s, u.suf) {
			mult = u.m
			s = strings.TrimSpace(strings.TrimSuffix(s, u.suf))
			break
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	return int64(f * float64(mult)), nil
}

func formatSize(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

// ---------- ids, tokens, hashing ----------

const idAlphabet = "abcdefghijkmnopqrstuvwxyz23456789"

func randString(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, n)
	for i, c := range b {
		out[i] = idAlphabet[int(c)%len(idAlphabet)]
	}
	return string(out)
}

func newID() string { return randString(16) }

func randToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func tokenMatches(token, hash string) bool {
	return token != "" && subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(hash)) == 1
}

func hashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

func checkPassword(hash, pw string) bool {
	return hash != "" && bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

// signedKey produces a short-lived key proving a share password was entered.
func (a *App) signKey(subject string, ttl time.Duration) string {
	exp := strconv.FormatInt(time.Now().Add(ttl).Unix(), 36)
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(subject + "|" + exp))
	return exp + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))[:27]
}

func (a *App) verifyKey(subject, key string) bool {
	exp, sig, ok := strings.Cut(key, ".")
	if !ok {
		return false
	}
	ts, err := strconv.ParseInt(exp, 36, 64)
	if err != nil || time.Now().Unix() > ts {
		return false
	}
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(subject + "|" + exp))
	want := base64.RawURLEncoding.EncodeToString(m.Sum(nil))[:27]
	return hmac.Equal([]byte(sig), []byte(want))
}

func now() int64 { return time.Now().Unix() }

// ---------- names ----------

func sanitizeName(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '/' || r == '\\':
			return '_'
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	for utf8.RuneCountInString(s) > 200 {
		ext := path.Ext(s)
		if len(ext) > 20 {
			ext = ""
		}
		r := []rune(strings.TrimSuffix(s, ext))
		s = string(r[:200-utf8.RuneCountInString(ext)]) + ext
	}
	if s == "" || s == "." || s == ".." {
		return "unnamed"
	}
	return s
}

// uniqueName returns name, or "name (n).ext", so it doesn't collide with an
// existing file or folder inside the given folder.
func uniqueName(q querier, userID, folderID, name string) (string, error) {
	ext := path.Ext(name)
	if ext == name {
		ext = ""
	}
	base := strings.TrimSuffix(name, ext)
	candidate := name
	for i := 1; i < 10000; i++ {
		var n int
		err := q.QueryRow(`SELECT (SELECT COUNT(*) FROM files WHERE user_id=? AND folder_id IS ? AND name=?) +
			(SELECT COUNT(*) FROM folders WHERE user_id=? AND parent_id IS ? AND name=?)`,
			userID, nullable(folderID), candidate, userID, nullable(folderID), candidate).Scan(&n)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
	return name + "-" + randString(6), nil
}

// ---------- HTTP helpers ----------

type apiError struct {
	Code int
	Msg  string
	Data map[string]any
}

func (e *apiError) Error() string { return e.Msg }

func errf(code int, format string, args ...any) *apiError {
	return &apiError{Code: code, Msg: fmt.Sprintf(format, args...)}
}

var errNotFound = errf(http.StatusNotFound, "not found")

func writeJSON(w http.ResponseWriter, code int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	return json.NewEncoder(w).Encode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return errf(http.StatusBadRequest, "invalid request body")
	}
	return nil
}

type handlerFunc func(w http.ResponseWriter, r *http.Request) error

func (a *App) h(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := fn(w, r)
		if err == nil {
			return
		}
		var ae *apiError
		if errors.As(err, &ae) {
			body := map[string]any{"error": ae.Msg}
			for k, v := range ae.Data {
				body[k] = v
			}
			_ = writeJSON(w, ae.Code, body)
			return
		}
		if errors.Is(err, errClientGone) {
			return
		}
		log.Printf("error %s %s: %v", r.Method, r.URL.Path, err)
		_ = writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal server error"})
	}
}

var errClientGone = errors.New("client disconnected")

func (a *App) clientIP(r *http.Request) string {
	if a.cfg.TrustProxy {
		if v := r.Header.Get("X-Forwarded-For"); v != "" {
			first, _, _ := strings.Cut(v, ",")
			return strings.TrimSpace(first)
		}
		if v := r.Header.Get("X-Real-IP"); v != "" {
			return strings.TrimSpace(v)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---------- rate limiting ----------

type rateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*rlEntry
}

type rlEntry struct {
	n     int
	start time.Time
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{max: max, window: window, hits: map[string]*rlEntry{}}
}

func (l *rateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := time.Now()
	if len(l.hits) > 10000 {
		for k, e := range l.hits {
			if t.Sub(e.start) > l.window {
				delete(l.hits, k)
			}
		}
	}
	e := l.hits[key]
	if e == nil || t.Sub(e.start) > l.window {
		l.hits[key] = &rlEntry{n: 1, start: t}
		return true
	}
	e.n++
	return e.n <= l.max
}

// exceeded reports whether key is over the limit, without counting a hit.
func (l *rateLimiter) exceeded(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.hits[key]
	return e != nil && time.Since(e.start) <= l.window && e.n >= l.max
}

// copyCtx copies like io.Copy but reports a dedicated error if the client vanished.
func copyCtx(dst io.Writer, src io.Reader) (int64, error) {
	n, err := io.Copy(dst, src)
	if err != nil {
		return n, errClientGone
	}
	return n, nil
}
