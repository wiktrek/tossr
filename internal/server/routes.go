package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"tossr/web"
)

type asset struct {
	body  []byte
	gzip  []byte // nil when compressing doesn't help (images, tiny files)
	ctype string
	etag  string
}

func (a *App) loadAssets() error {
	a.webAssets = map[string]asset{}
	err := fs.WalkDir(web.Dist, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return err
		}
		b, err := fs.ReadFile(web.Dist, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		ct := mime.TypeByExtension(path.Ext(p))
		if ct == "" {
			ct = "application/octet-stream"
		}
		a.webAssets["/"+p] = asset{
			body: b, gzip: gzipAsset(b, ct), ctype: ct, etag: `"` + hex.EncodeToString(sum[:8]) + `"`,
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, ok := a.webAssets["/index.html"]; !ok {
		return errors.New("web interface is missing: build it with `make web` before `go build`")
	}
	return nil
}

// renderIndex puts the configured app name into index.html, so the tab title
// and link previews are right before any script runs.
func (a *App) renderIndex() error {
	base, ok := a.webAssets["/index.html"]
	if !ok {
		return nil // CLI commands don't serve pages
	}
	name := html.EscapeString(a.settings().AppName)
	b := bytes.Replace(base.body, []byte("<title>"+defaultAppName+"</title>"), []byte("<title>"+name+"</title>"), 1)
	sum := sha256.Sum256(b)
	a.indexPage.Store(&asset{body: b, gzip: gzipAsset(b, base.ctype), ctype: base.ctype, etag: `"` + hex.EncodeToString(sum[:8]) + `"`})
	return nil
}

// gzipAsset compresses text assets once at startup, so requests pay nothing for it.
func gzipAsset(b []byte, ctype string) []byte {
	if len(b) < 1024 || !(strings.HasPrefix(ctype, "text/") || strings.Contains(ctype, "javascript") ||
		strings.Contains(ctype, "json") || strings.Contains(ctype, "svg")) {
		return nil
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = zw.Write(b)
	_ = zw.Close()
	if buf.Len() >= len(b) {
		return nil
	}
	return buf.Bytes()
}

func (a *App) serveAsset(w http.ResponseWriter, r *http.Request, name string) {
	as, ok := a.webAssets[name]
	if !ok && strings.HasPrefix(name, "/assets/") {
		// a file from an older build: answering with index.html would break the page
		http.NotFound(w, r)
		return
	}
	if !ok || name == "/index.html" {
		as = a.webAssets["/index.html"]
		if p := a.indexPage.Load(); p != nil {
			as = *p
		}
	}
	h := w.Header()
	h.Set("Content-Type", as.ctype)
	h.Set("ETag", as.etag)
	h.Add("Vary", "Accept-Encoding")
	if ok && strings.HasPrefix(name, "/assets/") {
		// Vite puts a content hash in these file names, so they never change.
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	body := as.body
	if as.gzip != nil && acceptsGzip(r) {
		h.Set("Content-Encoding", "gzip")
		body = as.gzip
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		enc, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(enc), "gzip") {
			continue
		}
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			q, err := strconv.ParseFloat(v, 64)
			return err == nil && q > 0
		}
		return true
	}
	return false
}

func (a *App) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if r.TLS != nil || (a.cfg.TrustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "private, no-store")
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
		a.guard(w, r, next)
	})
}

func (a *App) routes() http.Handler {
	m := http.NewServeMux()
	a.extraRoutes(m)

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
	m.HandleFunc("POST /api/login/code", a.h(a.handleCodeLogin))
	m.HandleFunc("POST /api/me/login-codes", a.authed(a.handleCreateLoginCode))
	m.HandleFunc("DELETE /api/me/login-codes", a.authed(a.handleCancelLoginCodes))
	m.HandleFunc("POST /api/me/password", a.authedOpts(a.handleChangePassword, true))
	m.HandleFunc("PATCH /api/me", a.authed(a.handleUpdateMe))
	m.HandleFunc("DELETE /api/me/sessions", a.authed(a.handleOtherSessions))
	m.HandleFunc("GET /api/incoming", a.authed(a.handleIncoming))
	m.HandleFunc("GET /api/alerts", a.authed(a.handleAlerts))
	m.HandleFunc("GET /api/admin/public-links", a.admin(a.handlePublicInventory))
	m.HandleFunc("DELETE /api/admin/public-links", a.admin(a.handleEmergency))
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
	m.HandleFunc("GET /api/me/identities", a.authed(a.handleListIdentities))
	m.HandleFunc("DELETE /api/me/identities/{id}", a.authed(a.handleUnlinkIdentity))
	m.HandleFunc("POST /api/me/sso/{id}", a.authed(a.handleSSOLink))

	// single sign-on: browser navigations, they answer with redirects
	m.HandleFunc("GET /api/sso/{id}/start", a.handleSSOStart)
	m.HandleFunc("GET /api/sso/{id}/callback", a.handleSSOCallback)

	// files
	m.HandleFunc("GET /api/folders/{id}", a.authed(a.handleListFolder))
	m.HandleFunc("GET /api/folders/{id}/zip", a.authed(a.handleZip))
	m.HandleFunc("POST /api/folders", a.authed(a.handleCreateFolder))
	m.HandleFunc("POST /api/move", a.authed(a.handleMoveItems))
	m.HandleFunc("PATCH /api/folders/{id}", a.authed(a.handleUpdateFolder))
	m.HandleFunc("DELETE /api/folders/{id}", a.authed(a.handleDeleteFolder))
	m.HandleFunc("GET /api/tree", a.authed(a.handleTree))
	m.HandleFunc("POST /api/library", a.authed(a.library))
	m.HandleFunc("GET /api/archive/{id}", a.authed(a.archive))
	m.HandleFunc("GET /api/search", a.authed(a.handleSearch))
	m.HandleFunc("GET /api/files/{id}/download", a.authed(a.handleDownload))
	m.HandleFunc("GET /api/files/{id}/thumb", a.authed(a.handleThumb))
	m.HandleFunc("PATCH /api/files/{id}", a.authed(a.handleUpdateFile))
	m.HandleFunc("DELETE /api/files/{id}", a.authed(a.handleDeleteFile))
	m.HandleFunc("POST /api/files/{id}/clean", a.authed(a.handleCleanFile))
	m.HandleFunc("GET /api/zip", a.authed(a.handleZipSelection))
	m.HandleFunc("GET /api/tags", a.authed(a.handleListTags))
	m.HandleFunc("POST /api/tags", a.authed(a.handleCreateTag))
	m.HandleFunc("POST /api/tags/apply", a.authed(a.handleApplyTags))
	m.HandleFunc("PATCH /api/tags/{id}", a.authed(a.handleUpdateTag))
	m.HandleFunc("DELETE /api/tags/{id}", a.authed(a.handleDeleteTag))
	m.HandleFunc("GET /api/smart-folders", a.authed(a.handleListSmartFolders))
	m.HandleFunc("POST /api/smart-folders", a.authed(a.handleCreateSmartFolder))
	m.HandleFunc("GET /api/smart-folders/{id}", a.authed(a.handleGetSmartFolder))
	m.HandleFunc("PATCH /api/smart-folders/{id}", a.authed(a.handleUpdateSmartFolder))
	m.HandleFunc("DELETE /api/smart-folders/{id}", a.authed(a.handleDeleteSmartFolder))

	// uploads (chunk endpoints are token-authenticated, shared by owners and drop visitors)
	m.HandleFunc("POST /api/uploads", a.authed(a.handleInitUpload))
	m.HandleFunc("POST /api/devices", a.authed(a.registerDevice))
	m.HandleFunc("POST /api/devices/{id}", a.authed(a.sendDevice))
	m.HandleFunc("GET /api/devices", a.authed(a.listDevices))
	m.HandleFunc("POST /api/p/receive", a.h(a.receiveDevice))
	m.HandleFunc("GET /api/p/send/{token}", a.h(a.downloadTransfer))
	m.HandleFunc("PUT /api/uploads/{id}", a.h(a.handleChunk))
	m.HandleFunc("DELETE /api/uploads/{id}", a.h(a.handleCancelUpload))

	// shares
	m.HandleFunc("GET /api/shares", a.authed(a.handleListShares))
	m.HandleFunc("POST /api/shares", a.authed(a.handleSaveShare))
	m.HandleFunc("PATCH /api/shares/{id}", a.authed(a.handleSaveShare))
	m.HandleFunc("DELETE /api/shares/{id}", a.authed(a.handleDeleteShare))

	// drops
	m.HandleFunc("GET /api/drops", a.authed(a.handleListDrops))
	m.HandleFunc("POST /api/drops", a.authed(a.handleCreateDrop))
	m.HandleFunc("GET /api/drops/{id}", a.authed(a.handleGetDrop))
	m.HandleFunc("PUT /api/drops/{id}", a.authed(a.handleUpdateDrop))
	m.HandleFunc("DELETE /api/drops/{id}", a.authed(a.handleDeleteDrop))
	m.HandleFunc("PATCH /api/submissions/{id}", a.authed(a.reviewSubmission))
	m.HandleFunc("GET /api/p/submissions/{id}/receipt", a.h(a.receipt))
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
	m.HandleFunc("GET /api/admin/sso", a.admin(a.handleGetSSO))
	m.HandleFunc("PUT /api/admin/sso", a.admin(a.handlePutSSO))
	m.HandleFunc("GET /api/admin/activity", a.admin(a.handleAdminActivity))
	m.HandleFunc("GET /api/admin/security", a.admin(a.handleSecurity))
	m.HandleFunc("GET /api/admin/version", a.admin(a.handleVersion))
	m.HandleFunc("GET /api/admin/backups", a.admin(a.handleBackups))
	m.HandleFunc("POST /api/admin/backups", a.admin(a.handleCreateBackup))
	m.HandleFunc("PUT /api/admin/backups/settings", a.admin(a.handlePutBackupSettings))
	m.HandleFunc("GET /api/admin/backups/download", a.admin(a.handleStreamBackup))
	m.HandleFunc("GET /api/admin/backups/{name}", a.admin(a.handleDownloadBackup))
	m.HandleFunc("DELETE /api/admin/backups/{name}", a.admin(a.handleDeleteBackup))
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
