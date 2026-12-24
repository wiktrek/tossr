package server

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

const sessionCookie = "tossr_session"

func (a *App) sessionUser(r *http.Request) (*User, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	var lastSeen int64
	var pending bool
	th := hashToken(c.Value)
	u, err := scanUser(a.db.QueryRow(`SELECT `+userCols+`, s.last_seen_at,s.pending
		FROM sessions s JOIN users u ON u.id = s.user_id LEFT JOIN roles r ON r.id = u.role_id
		WHERE s.token_hash=? AND s.expires_at > ? AND u.disabled = 0`, th, now()), &lastSeen, &pending)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st := a.settings()
	if st.IdleMinutes > 0 && now()-lastSeen >= int64(st.IdleMinutes)*60 {
		_, _ = a.db.Exec("DELETE FROM sessions WHERE token_hash=? AND last_seen_at=?", th, lastSeen)
		return nil, nil
	}
	if st.RequireMFA && !u.TOTPEnabled {
		u.MFA = "setup"
	} else if u.TOTPEnabled && pending {
		u.MFA = "verify"
	}
	if r.URL.Path != "/api/alerts" && r.URL.Path != "/api/activity" && r.URL.Path != "/api/me/sessions" && r.URL.Path != "/api/status" && now()-lastSeen >= 5 {
		_, _ = a.db.Exec(`UPDATE sessions SET last_seen_at=?, ip=? WHERE token_hash=?`, now(), a.clientIP(r), th)
	}
	return u, err
}

func (a *App) isSecure(r *http.Request) bool {
	return a.cfg.SecureCookie || r.TLS != nil ||
		strings.HasPrefix(a.settings().BaseURL, "https://") ||
		(a.cfg.TrustProxy && r.Header.Get("X-Forwarded-Proto") == "https")
}

func (a *App) startSession(w http.ResponseWriter, r *http.Request, userID string) error {
	tok := randToken(32)
	exp := time.Now().Add(time.Duration(a.settings().SessionDays) * 24 * time.Hour)
	ua := r.UserAgent()
	if len(ua) > 300 {
		ua = ua[:300]
	}
	pending := false
	if r.Pattern == "POST /api/passkeys/login/{step}" || (a.settings().RequireMFA && r.Pattern != "POST /api/login") {
		if err := a.db.QueryRow("SELECT totp_secret<>'' FROM users WHERE id=?", userID).Scan(&pending); err != nil {
			return err
		}
	}
	if _, err := a.db.Exec(`INSERT INTO sessions(token_hash,user_id,expires_at,created_at,last_seen_at,ip,user_agent,pending) VALUES(?,?,?,?,?,?,?,?)`,
		hashToken(tok), userID, exp.Unix(), now(), now(), a.clientIP(r), ua, pending); err != nil {
		return err
	}
	if !pending {
		a.deviceLogin(r, userID)
	}
	_, _ = a.db.Exec(`UPDATE users SET last_login_at=? WHERE id=?`, now(), userID)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: tok, Path: "/", Expires: exp,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: a.isSecure(r),
	})
	return nil
}

type userHandler func(w http.ResponseWriter, r *http.Request, u *User) error

func (a *App) authedOpts(fn userHandler, allowPendingPassword bool) http.HandlerFunc {
	return a.h(func(w http.ResponseWriter, r *http.Request) error {
		u, err := a.sessionUser(r)
		if err != nil {
			return err
		}
		if u == nil {
			return errf(401, "not logged in")
		}
		if u.MustChangePassword && !allowPendingPassword {
			return &apiError{Code: 403, Msg: "you need to change your password first", Data: map[string]any{"must_change_password": true}}
		}
		if u.MFA != "" && !(u.MFA == "setup" && (r.Pattern == "POST /api/me/totp/setup" || r.Pattern == "POST /api/me/totp/enable")) && r.Pattern != "POST /api/me/verify" && !(allowPendingPassword && u.MustChangePassword && u.MFA == "setup") {
			return errf(403, "two-factor sign-in required")
		}
		return fn(w, r, u)
	})
}

// authed wraps a handler that requires a logged-in user (who has set their own password).
func (a *App) authed(fn userHandler) http.HandlerFunc { return a.authedOpts(fn, false) }

func (a *App) admin(fn userHandler) http.HandlerFunc {
	return a.authed(func(w http.ResponseWriter, r *http.Request, u *User) error {
		if !u.IsAdmin {
			return errf(403, "admin only")
		}
		return fn(w, r, u)
	})
}

// ---------- handlers ----------

func (a *App) handleStatus(w http.ResponseWriter, r *http.Request) error {
	n, err := a.userCount()
	if err != nil {
		return err
	}
	u, err := a.sessionUser(r)
	if err != nil {
		return err
	}
	st := a.settings()
	resp := map[string]any{
		"setup_needed":     n == 0,
		"app_name":         st.AppName,
		"signup":           st.Signup,
		"base_url":         st.BaseURL,
		"chunk_size":       st.ChunkSize,
		"parallel_uploads": st.ParallelUploads,
		"activity_keep":    st.ActivityKeep,
		"activity_unit":    st.ActivityUnit,
		"version":          version,
		"user":             nil,
	}
	sso := a.sso()
	resp["sso"] = sso.public()
	resp["password_login"] = sso.passwordLogin()
	if u != nil {
		usage, err := a.usage(u.ID)
		if err != nil {
			return err
		}
		resp["user"] = struct {
			*User
			Used int64 `json:"used"`
		}{u, usage}
	}
	return writeJSON(w, 200, resp)
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Code     string `json:"code"` // two-factor or recovery code
}

func (a *App) handleSetup(w http.ResponseWriter, r *http.Request) error {
	c, err := readNewAccount(w, r)
	if err != nil {
		return err
	}
	// two visitors racing on a fresh install must not both become admin
	a.setupMu.Lock()
	defer a.setupMu.Unlock()
	n, err := a.userCount()
	if err != nil {
		return err
	}
	if n > 0 {
		return errf(409, "already set up")
	}
	c.IsAdmin = true
	u, err := a.createUser(c)
	if err != nil {
		return err
	}
	if err := a.startSession(w, r, u.ID); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) handleSignup(w http.ResponseWriter, r *http.Request) error {
	st := a.settings()
	if !st.Signup {
		return errf(403, "sign-up is disabled")
	}
	if !a.loginRL.allow("signup:" + a.clientIP(r)) {
		return errf(429, "too many attempts, try again later")
	}
	c, err := readNewAccount(w, r)
	if err != nil {
		return err
	}
	c.Quota = st.DefaultQuota
	u, err := a.createUser(c)
	if err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "signup", Target: u.Username})
	if err := a.startSession(w, r, u.ID); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) error {
	rlKey := "login:" + a.clientIP(r)
	if a.loginRL.exceeded(rlKey) {
		return errf(429, "too many attempts, try again later")
	}
	var c credentials
	if err := readJSON(w, r, &c); err != nil {
		return err
	}
	login := strings.TrimSpace(c.Username)
	// a second limit per account stops guessing spread over many addresses
	acctKey := "acct:" + strings.ToLower(login)
	if a.accountRL.exceeded(acctKey) {
		return errf(429, "too many failed sign-ins for this account, try again later")
	}
	countFailure := func() {
		a.failedIP(r)
		a.loginRL.allow(rlKey)
		a.accountRL.allow(acctKey)
	}
	var id, hash string
	var disabled, twoFactor, isAdmin bool
	err := a.db.QueryRow(`SELECT id, password_hash, disabled, totp_secret<>'', is_admin FROM users
		WHERE username=? OR (email<>'' AND email=? COLLATE NOCASE)
		ORDER BY username=? DESC LIMIT 1`, login, login, login).Scan(&id, &hash, &disabled, &twoFactor, &isAdmin)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !checkPassword(hash, c.Password) {
		countFailure()
		// constant-ish time for unknown users and accounts without a password
		if hash == "" {
			checkPassword(dummyHash(), c.Password)
		} else {
			a.logEvent(r, Event{Owner: id, Kind: "login_failed", Detail: map[string]any{"reason": "password"}})
		}
		return errf(401, "wrong username or password")
	}
	// with password sign-in turned off, admins keep it as a way in when the provider is down
	if !isAdmin && !a.sso().passwordLogin() {
		return errf(403, "sign in with single sign-on instead")
	}
	if disabled {
		a.logEvent(r, Event{Owner: id, Kind: "login_failed", Detail: map[string]any{"reason": "disabled"}})
		return errf(403, "this account has been disabled. Contact an administrator.")
	}
	if twoFactor {
		if strings.TrimSpace(c.Code) == "" {
			return &apiError{Code: 401, Msg: "enter the code from your authenticator app", Data: map[string]any{"totp_required": true}}
		}
		if err := a.checkSecondFactor(r, id, c.Code); err != nil {
			countFailure()
			var ae *apiError
			if errors.As(err, &ae) {
				a.logEvent(r, Event{Owner: id, Kind: "login_failed", Detail: map[string]any{"reason": "totp"}})
				ae.Data = map[string]any{"totp_required": true}
			}
			return err
		}
	}
	if err := a.startSession(w, r, id); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: id, Kind: "login", Detail: map[string]any{"agent": describeAgent(r.UserAgent())}})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

var dummyHash = sync.OnceValue(func() string {
	h, _ := hashPassword(randToken(16))
	return h
})

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE token_hash=?`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) handleChangePassword(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	// SSO-only accounts set their first password without a current one
	if u.HasPassword {
		if err := a.confirmPassword(u, body.Current); err != nil {
			return err
		}
	}
	if err := validatePassword(body.New); err != nil {
		return err
	}
	if body.New == body.Current {
		return errf(400, "choose a password different from the current one")
	}
	nh, err := hashPassword(body.New)
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`UPDATE users SET password_hash=?, must_change_password=0 WHERE id=?`, nh, u.ID); err != nil {
		return err
	}
	// log out other sessions
	c, _ := r.Cookie(sessionCookie)
	if _, err = a.db.Exec(`DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, u.ID, hashToken(c.Value)); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "password_changed"})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

// PATCH /api/me — users edit their own profile.
func (a *App) handleUpdateMe(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct {
		DisplayName   *string `json:"display_name"`
		Email         *string `json:"email"`
		StripMetadata *bool   `json:"strip_metadata"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if body.DisplayName != nil || body.Email != nil {
		if err := patchProfile(u, body.DisplayName, body.Email); err != nil {
			return err
		}
		if _, err := a.db.Exec(`UPDATE users SET display_name=?, email=? WHERE id=?`, u.DisplayName, u.Email, u.ID); err != nil {
			return uniqueErr(err)
		}
	}
	if body.StripMetadata != nil {
		if _, err := a.db.Exec(`UPDATE users SET strip_metadata=? WHERE id=?`, *body.StripMetadata, u.ID); err != nil {
			return err
		}
	}
	return writeJSON(w, 200, map[string]any{"ok": true})
}

type Session struct {
	ID         string `json:"id"`
	IP         string `json:"ip"`
	UserAgent  string `json:"user_agent"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	Current    bool   `json:"current"`
}

func (a *App) listSessions(r *http.Request, userID string) ([]*Session, error) {
	cur := ""
	if c, err := r.Cookie(sessionCookie); err == nil {
		cur = hashToken(c.Value)
	}
	rows, err := a.db.Query(`SELECT token_hash, ip, user_agent, created_at, last_seen_at FROM sessions
		WHERE user_id=? AND expires_at > ? ORDER BY last_seen_at DESC`, userID, now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Session{}
	for rows.Next() {
		s := &Session{}
		if err := rows.Scan(&s.ID, &s.IP, &s.UserAgent, &s.CreatedAt, &s.LastSeenAt); err != nil {
			return nil, err
		}
		s.Current = s.ID == cur
		s.ID = s.ID[:24] // enough to identify, never usable as a credential
		out = append(out, s)
	}
	return out, rows.Err()
}

func (a *App) handleMySessions(w http.ResponseWriter, r *http.Request, u *User) error {
	s, err := a.listSessions(r, u.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, s)
}

func (a *App) handleRevokeMySession(w http.ResponseWriter, r *http.Request, u *User) error {
	id := r.PathValue("id")
	if len(id) < 24 {
		return errNotFound
	}
	res, err := a.db.Exec(`DELETE FROM sessions WHERE user_id=? AND substr(token_hash,1,24)=?`, u.ID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		a.logEvent(r, Event{Actor: u.ID, Kind: "session_revoked"})
	}
	return writeJSON(w, 200, map[string]any{"ok": true})
}
