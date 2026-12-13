package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The admin is told when GitHub has a newer release than the running build.

const (
	updateRepo     = "wiktrek/tossr"
	updateInterval = 12 * time.Hour
)

type updateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	URL       string `json:"url"`
	Outdated  bool   `json:"outdated"`
	CheckedAt int64  `json:"checked_at"`
	Error     string `json:"error,omitempty"`
}

var updates struct {
	sync.Mutex
	info    updateInfo
	fetched time.Time
}

// constVersion reads `const Version = "X"` out of version.go.
func constVersion(src string) string {
	for _, line := range strings.Split(src, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "const Version = "); ok {
			return strings.Trim(v, "\" ")
		}
	}
	return ""
}

// latestRelease reads the version from internal/version/version.go on GitHub's main branch.
func latestRelease(ctx context.Context) (tag, url string, err error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://raw.githubusercontent.com/"+updateRepo+"/main/internal/version/version.go", nil)
	req.Header.Set("User-Agent", "tossr/"+version)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", "", fmt.Errorf("GitHub answered %s", res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", "", err
	}
	return constVersion(string(b)), "https://github.com/" + updateRepo, nil
}

// parseVersion reads "v1.2.3" (and git describe's "v1.2.3-4-gabc"); dev builds don't parse.
func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// newerVersion reports whether a is a later release than b.
func newerVersion(a, b string) bool {
	va, ok1 := parseVersion(a)
	vb, ok2 := parseVersion(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return false
}

// checkUpdates returns the cached result, asking GitHub at most every updateInterval
// (or right away when force is set, at most once a minute).
func checkUpdates(ctx context.Context, force bool) updateInfo {
	updates.Lock()
	defer updates.Unlock()
	age := time.Since(updates.fetched)
	if !updates.fetched.IsZero() && age < updateInterval && (!force || age < time.Minute) {
		updates.info.Current = version
		return updates.info
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	info := updateInfo{Current: version, CheckedAt: time.Now().Unix()}
	tag, url, err := latestRelease(ctx)
	if err != nil {
		info.Error = err.Error()
		// keep the last good answer, and retry sooner than usual
		info.Latest, info.URL = updates.info.Latest, updates.info.URL
		updates.fetched = time.Now().Add(-updateInterval + 10*time.Minute)
	} else {
		info.Latest, info.URL = tag, url
		updates.fetched = time.Now()
	}
	info.Outdated = info.Latest != "" && newerVersion(info.Latest, version)
	updates.info = info
	return info
}

// GET /api/admin/version[?refresh=1]
func (a *App) handleVersion(w http.ResponseWriter, r *http.Request, u *User) error {
	return writeJSON(w, 200, checkUpdates(r.Context(), r.URL.Query().Get("refresh") != ""))
}
