package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

type asset struct {
	body  []byte
	ctype string
	etag  string
}

func (a *App) loadAssets() error {
	a.webAssets = map[string]asset{}
	return fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := webFS.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		ct := mime.TypeByExtension(path.Ext(p))
		if ct == "" {
			ct = "application/octet-stream"
		}
		a.webAssets["/"+strings.TrimPrefix(p, "web/")] = asset{body: b, ctype: ct, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
		return nil
	})
}

func (a *App) serveAsset(w http.ResponseWriter, r *http.Request, name string) {
	as, ok := a.webAssets[name]
	if !ok {
		as = a.webAssets["/index.html"]
	}
	w.Header().Set("Content-Type", as.ctype)
	w.Header().Set("ETag", as.etag)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(as.body))
}

func (a *App) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if r.TLS != nil || (a.cfg.TrustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), interest-cohort=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; "+
				"style-src 'self' 'unsafe-inline'; script-src 'self'; frame-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'self'")
		}
		// CSRF protection: state-changing API calls must carry a custom header,
		// which browsers won't send cross-origin without a (refused) CORS preflight.
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Method != http.MethodHead &&
			r.Header.Get("X-Tossr") == "" {
			_ = writeJSON(w, http.StatusForbidden, map[string]any{"error": "missing X-Tossr header"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) routes() http.Handler {
	m := http.NewServeMux()

	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if !a.stor.available.Load() {
			http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})

	// auth
	m.HandleFunc("GET /api/status", a.h(a.handleStatus))
	m.HandleFunc("POST /api/setup", a.h(a.handleSetup))
	m.HandleFunc("POST /api/login", a.h(a.handleLogin))
	m.HandleFunc("POST /api/signup", a.h(a.handleSignup))
	m.HandleFunc("POST /api/logout", a.h(a.handleLogout))
	m.HandleFunc("POST /api/me/password", a.authedOpts(a.handleChangePassword, true))
	m.HandleFunc("PATCH /api/me", a.authed(a.handleUpdateMe))
	m.HandleFunc("GET /api/me/sessions", a.authed(a.handleMySessions))
	m.HandleFunc("DELETE /api/me/sessions/{id}", a.authed(a.handleRevokeMySession))
	m.HandleFunc("GET /api/activity", a.authed(a.handleMyActivity))
	m.HandleFunc("POST /api/me/totp/setup", a.authed(a.handleTOTPSetup))
	m.HandleFunc("POST /api/me/totp/enable", a.authed(a.handleTOTPEnable))
	m.HandleFunc("POST /api/me/totp/disable", a.authed(a.handleTOTPDisable))
	m.HandleFunc("POST /api/me/totp/recovery", a.authed(a.handleTOTPRecovery))
	m.HandleFunc("GET /api/me/app-passwords", a.authed(a.handleListAppPasswords))
	m.HandleFunc("POST /api/me/app-passwords", a.authed(a.handleCreateAppPassword))
	m.HandleFunc("DELETE /api/me/app-passwords/{id}", a.authed(a.handleDeleteAppPassword))

	// files
	m.HandleFunc("GET /api/folders/{id}", a.authed(a.handleListFolder))
	m.HandleFunc("GET /api/folders/{id}/zip", a.authed(a.handleZip))
	m.HandleFunc("POST /api/folders", a.authed(a.handleCreateFolder))
	m.HandleFunc("PATCH /api/folders/{id}", a.authed(a.handleUpdateFolder))
	m.HandleFunc("DELETE /api/folders/{id}", a.authed(a.handleDeleteFolder))
	m.HandleFunc("GET /api/tree", a.authed(a.handleTree))
	m.HandleFunc("GET /api/search", a.authed(a.handleSearch))
	m.HandleFunc("GET /api/files/{id}/download", a.authed(a.handleDownload))
	m.HandleFunc("GET /api/files/{id}/thumb", a.authed(a.handleThumb))
	m.HandleFunc("PATCH /api/files/{id}", a.authed(a.handleUpdateFile))
	m.HandleFunc("DELETE /api/files/{id}", a.authed(a.handleDeleteFile))

	// uploads (chunk endpoints are token-authenticated, shared by owners and drop visitors)
	m.HandleFunc("POST /api/uploads", a.authed(a.handleInitUpload))
	m.HandleFunc("PUT /api/uploads/{id}", a.h(a.handleChunk))
	m.HandleFunc("DELETE /api/uploads/{id}", a.h(a.handleCancelUpload))

	// shares
	m.HandleFunc("GET /api/shares", a.authed(a.handleListShares))
	m.HandleFunc("POST /api/shares", a.authed(a.handleCreateShare))
	m.HandleFunc("DELETE /api/shares/{id}", a.authed(a.handleDeleteShare))

	// drops
	m.HandleFunc("GET /api/drops", a.authed(a.handleListDrops))
	m.HandleFunc("POST /api/drops", a.authed(a.handleCreateDrop))
	m.HandleFunc("GET /api/drops/{id}", a.authed(a.handleGetDrop))
	m.HandleFunc("PUT /api/drops/{id}", a.authed(a.handleUpdateDrop))
	m.HandleFunc("DELETE /api/drops/{id}", a.authed(a.handleDeleteDrop))
	m.HandleFunc("DELETE /api/submissions/{id}", a.authed(a.handleDeleteSubmission))
	m.HandleFunc("POST /api/drops/{id}/webhook-test", a.authed(a.handleTestWebhook))

	// admin
	m.HandleFunc("GET /api/admin/users", a.admin(a.handleAdminUsers))
	m.HandleFunc("POST /api/admin/users", a.admin(a.handleAdminCreateUser))
	m.HandleFunc("PATCH /api/admin/users/{id}", a.admin(a.handleAdminUpdateUser))
	m.HandleFunc("DELETE /api/admin/users/{id}", a.admin(a.handleAdminDeleteUser))
	m.HandleFunc("POST /api/admin/users/{id}/reset-password", a.admin(a.handleAdminResetPassword))
	m.HandleFunc("GET /api/admin/users/{id}/sessions", a.admin(a.handleAdminUserSessions))
	m.HandleFunc("DELETE /api/admin/users/{id}/sessions", a.admin(a.handleAdminRevokeSessions))
	m.HandleFunc("POST /api/admin/users/{id}/totp-reset", a.admin(a.handleAdminTOTPReset))
	m.HandleFunc("GET /api/admin/settings", a.admin(a.handleGetSettings))
	m.HandleFunc("PUT /api/admin/settings", a.admin(a.handlePutSettings))
	m.HandleFunc("GET /api/admin/activity", a.admin(a.handleAdminActivity))
	m.HandleFunc("GET /api/admin/security", a.admin(a.handleSecurity))
	m.HandleFunc("GET /api/admin/roles", a.admin(a.handleListRoles))
	m.HandleFunc("POST /api/admin/roles", a.admin(a.handleCreateRole))
	m.HandleFunc("PUT /api/admin/roles/{id}", a.admin(a.handleUpdateRole))
	m.HandleFunc("DELETE /api/admin/roles/{id}", a.admin(a.handleDeleteRole))

	// public
	m.HandleFunc("GET /api/p/drops/{slug}", a.h(a.handlePublicDrop))
	m.HandleFunc("POST /api/p/drops/{slug}/unlock", a.h(a.handleUnlockDrop))
	m.HandleFunc("POST /api/p/drops/{slug}/submissions", a.h(a.handleCreateSubmission))
	m.HandleFunc("POST /api/p/submissions/{id}/finish", a.h(a.handleFinishSubmission))
	m.HandleFunc("GET /api/p/shares/{token}", a.h(a.handlePublicShare))
	m.HandleFunc("POST /api/p/shares/{token}/unlock", a.h(a.handleUnlockShare))
	m.HandleFunc("GET /api/p/shares/{token}/files/{file}", a.h(a.handlePublicShareFile))
	m.HandleFunc("GET /api/p/shares/{token}/zip", a.h(a.handlePublicShareZip))
	m.HandleFunc("POST /api/p/shares/{token}/uploads", a.h(a.handlePublicShareUpload))
	m.HandleFunc("GET /api/p/shares/{token}/thumbs/{file}", a.h(a.handlePublicShareThumb))

	// WebDAV (Basic auth with app passwords)
	m.HandleFunc(davPrefix, a.handleDAV)
	m.HandleFunc(davPrefix+"/", a.handleDAV)

	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		_ = writeJSON(w, 404, map[string]any{"error": "not found"})
	})
	// SPA: real assets by path, everything else gets index.html
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		a.serveAsset(w, r, r.URL.Path)
	})
	return a.securityHeaders(m)
}
