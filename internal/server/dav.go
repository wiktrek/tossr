package server

// WebDAV access at /dav/, so the library can be mounted as a network drive
// (Finder, Windows Explorer, davfs2, rclone, phone file managers).
//
// Clients sign in with HTTP Basic auth using the account's username and an
// app password created in Settings. App passwords are random tokens, so
// checking one is cheap (clients authenticate every request) and they work
// for accounts with two-factor sign-in.
//
// The file system is backed by the folders/files tables; contents are
// encrypted exactly like browser uploads. Overwriting a file keeps its id, so
// share links to it keep working and show the new contents.

import (
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/webdav"
)

const davPrefix = "/dav"

// ---------- HTTP entry point ----------

// davLocks keeps one lock namespace per user ("/notes.txt" is a different
// file for every account).
type davLocks struct {
	mu sync.Mutex
	m  map[string]webdav.LockSystem
}

func (l *davLocks) get(userID string) webdav.LockSystem {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]webdav.LockSystem{}
	}
	ls := l.m[userID]
	if ls == nil {
		ls = webdav.NewMemLS()
		l.m[userID] = ls
	}
	return ls
}

// bodyTracker records whether the request body was read to a clean end, so a
// PUT cut off midway doesn't replace a file with half of it.
type bodyTracker struct {
	io.ReadCloser
	complete bool
}

func (b *bodyTracker) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.complete = true
	}
	return n, err
}

func davError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, msg+"\n")
}

func (a *App) handleDAV(w http.ResponseWriter, r *http.Request) {
	ip := a.clientIP(r)
	if a.loginRL.exceeded("dav:" + ip) {
		davError(w, http.StatusTooManyRequests, "too many failed sign-ins, try again later")
		return
	}
	u, err := a.davUser(r)
	if err != nil {
		log.Printf("webdav auth: %v", err)
		davError(w, 500, "internal server error")
		return
	}
	if u == nil {
		if login, _, ok := r.BasicAuth(); ok {
			a.failedIP(r)
			a.loginRL.allow("dav:" + ip)
			var owner string // so the account holder sees it in their own log
			_ = a.db.QueryRow(`SELECT id FROM users WHERE username=? OR (email<>'' AND email=? COLLATE NOCASE) LIMIT 1`, login, login).Scan(&owner)
			a.logEvent(r, Event{Owner: owner, Kind: "webdav_login_failed", Target: login, Detail: map[string]any{"agent": describeAgent(r.UserAgent())}})
		}
		realm := strings.NewReplacer(`"`, "", `\`, "").Replace(a.settings().AppName)
		w.Header().Set("WWW-Authenticate", `Basic realm="`+realm+`", charset="UTF-8"`)
		davError(w, http.StatusUnauthorized, "sign in with your username and an app password from Settings")
		return
	}
	if a.settings().RequireMFA && !u.TOTPEnabled {
		davError(w, 403, "set up two-factor sign-in")
		return
	}
	if !u.can("webdav") {
		davError(w, http.StatusForbidden, "your role doesn't allow WebDAV access")
		return
	}
	if !a.stor.available.Load() {
		davError(w, http.StatusServiceUnavailable, errStorageDown.Error())
		return
	}
	if r.URL.Path == davPrefix {
		r.URL.Path = davPrefix + "/"
	}

	body := &bodyTracker{ReadCloser: r.Body}
	r.Body = body
	expected := int64(-1)
	if r.Method == http.MethodPut {
		expected = r.ContentLength
		if expected < 0 { // chunked; macOS Finder announces the size here
			if v, err := strconv.ParseInt(r.Header.Get("X-Expected-Entity-Length"), 10, 64); err == nil && v >= 0 {
				expected = v
			}
		}
	}
	fsys := &davFS{a: a, u: u, r: r, body: body, expected: expected}
	if code, msg := fsys.precheck(r); code != 0 {
		davError(w, code, msg)
		return
	}
	h := &webdav.Handler{
		Prefix:     davPrefix,
		FileSystem: fsys,
		LockSystem: a.davLocks.get(u.ID),
		Logger: func(r *http.Request, err error) {
			if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrExist) &&
				!errors.Is(err, os.ErrPermission) && !errors.Is(err, errDavIncomplete) &&
				!errors.Is(err, io.ErrUnexpectedEOF) {
				log.Printf("webdav %s %s: %v", r.Method, r.URL.Path, err)
			}
		},
	}
	h.ServeHTTP(w, r)
}

// precheck answers requests the role doesn't allow (or that won't fit)
// before the WebDAV handler runs, so clients get a meaningful status code.
// The file system enforces the same rules again.
func (fsys *davFS) precheck(r *http.Request) (int, string) {
	deny := func(p string) (int, string) {
		return http.StatusForbidden, "your role doesn't allow you to " + permNames[p].verb
	}
	name, _ := strings.CutPrefix(r.URL.Path, davPrefix)
	existing := func(n string) *davNode {
		node, err := fsys.resolve(n)
		if err != nil {
			return nil
		}
		return node
	}
	overwrites := func() bool {
		dst := r.Header.Get("Destination")
		if dst == "" || r.Header.Get("Overwrite") == "F" {
			return false
		}
		u, err := url.Parse(dst)
		if err != nil {
			return false
		}
		p, ok := strings.CutPrefix(u.Path, davPrefix+"/")
		return ok && existing(p) != nil
	}
	if r.Method == http.MethodPut || r.Method == "MKCOL" {
		if base := path.Base(name); base != "/" && sanitizeName(base) != base {
			return http.StatusBadRequest, "that name isn't allowed"
		}
	}
	switch r.Method {
	case http.MethodPut:
		if !fsys.u.can("upload") {
			return deny("upload")
		}
		var old int64
		if n := existing(name); n != nil {
			if n.dir {
				return http.StatusMethodNotAllowed, "a folder has that name"
			}
			if !fsys.u.can("delete") {
				return deny("delete")
			}
			old = n.file.Size
		}
		if fsys.expected > 0 {
			if max := fsys.a.settings().MaxFileSize; max > 0 && fsys.expected > max {
				return http.StatusRequestEntityTooLarge, "file is larger than the server allows"
			}
			if err := checkQuota(fsys.a.db, fsys.u.ID, fsys.expected-old); err != nil {
				return http.StatusInsufficientStorage, "not enough storage space"
			}
		}
	case "MKCOL":
		if !fsys.u.can("upload") && !fsys.u.can("organize") {
			return deny("organize")
		}
	case "MOVE":
		if !fsys.u.can("organize") {
			return deny("organize")
		}
		if overwrites() && !fsys.u.can("delete") {
			return deny("delete")
		}
	case "COPY":
		if !fsys.u.can("upload") {
			return deny("upload")
		}
		if overwrites() && !fsys.u.can("delete") {
			return deny("delete")
		}
	case http.MethodDelete:
		if !fsys.u.can("delete") {
			return deny("delete")
		}
	}
	return 0, ""
}
