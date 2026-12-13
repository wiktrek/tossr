package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"time"
)

const sessionCookie = "tossr_session"

type User struct {
	ID                 string `json:"id"`
	Username           string `json:"username"`
	DisplayName        string `json:"display_name"`
	Email              string `json:"email"`
	IsAdmin            bool   `json:"is_admin"`
	Disabled           bool   `json:"disabled"`
	MustChangePassword bool   `json:"must_change_password"`
	Quota              int64  `json:"quota"`
	RoleID             string `json:"role_id"`
	Role               string `json:"role"`
	Perms              Perms  `json:"perms"` // effective: everything for admins
	MaxShareDays       int    `json:"max_share_days"`
	CreatedAt          int64  `json:"created_at"`
	LastLoginAt        int64  `json:"last_login_at"`
	TOTPEnabled        bool   `json:"totp_enabled"`
	RecoveryLeft       int    `json:"recovery_left"`
	StripMetadata      bool   `json:"strip_metadata"` // clean photos this user uploads
	HasPassword        bool   `json:"has_password"`   // false for accounts that only sign in with SSO
}

// can reports whether the user has a permission; admins can do everything.
func (u *User) can(p string) bool {
	if u.IsAdmin {
		return true
	}
	n, ok := permNames[p]
	return ok && n.get(&u.Perms)
}

func requirePerm(u *User, p string) error {
	if u.can(p) {
		return nil
	}
	return errf(403, "your role doesn't allow you to %s. Ask an administrator.", permNames[p].verb)
}

const userCols = `u.id, u.username, u.display_name, u.email, u.is_admin, u.disabled, u.must_change_password,
	u.quota_bytes, COALESCE(u.role_id,''), COALESCE(r.name,''), COALESCE(r.perms,'{}'), COALESCE(r.max_share_days,0),
	u.created_at, u.last_login_at, u.totp_secret<>'',
	CASE WHEN u.recovery_codes='' THEN 0 ELSE json_array_length(u.recovery_codes) END, u.strip_metadata, u.password_hash<>''`

// userJoin joins the role, for use with userCols.
const userJoin = `users u LEFT JOIN roles r ON r.id = u.role_id`

func scanUser(s interface{ Scan(...any) error }, extra ...any) (*User, error) {
	u := &User{}
	var perms string
	dst := []any{&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.IsAdmin, &u.Disabled, &u.MustChangePassword,
		&u.Quota, &u.RoleID, &u.Role, &perms, &u.MaxShareDays, &u.CreatedAt, &u.LastLoginAt, &u.TOTPEnabled, &u.RecoveryLeft, &u.StripMetadata, &u.HasPassword}
	if err := s.Scan(append(dst, extra...)...); err != nil {
		return u, err
	}
	_ = json.Unmarshal([]byte(perms), &u.Perms)
	if u.IsAdmin {
		u.Perms, u.Role, u.MaxShareDays = allPerms, "Administrator", 0
	}
	return u, nil
}

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{2,32}$`)

func validateUsername(username string) error {
	if !usernameRe.MatchString(username) {
		return errf(400, "username must be 2–32 characters: letters, digits, . _ -")
	}
	return nil
}

func validatePassword(password string) error {
	if len(password) < 8 {
		return errf(400, "password must be at least 8 characters")
	}
	if len(password) > 72 {
		return errf(400, "password must be at most 72 characters")
	}
	return nil
}

func normalizeProfile(displayName, email string) (string, string, error) {
	displayName = strings.TrimSpace(displayName)
	email = strings.TrimSpace(email)
	if len(displayName) > 80 {
		return "", "", errf(400, "display name is too long")
	}
	if email != "" {
		addr, err := mail.ParseAddress(email)
		if err != nil || addr.Address != email || len(email) > 200 {
			return "", "", errf(400, "invalid email address")
		}
	}
	return displayName, email, nil
}

// patchProfile applies optional changes to a display name and email and validates the result.
func patchProfile(u *User, displayName, email *string) error {
	dn, em := u.DisplayName, u.Email
	if displayName != nil {
		dn = *displayName
	}
	if email != nil {
		em = *email
	}
	var err error
	u.DisplayName, u.Email, err = normalizeProfile(dn, em)
	return err
}

type NewUser struct {
	Username           string `json:"username"`
	Password           string `json:"password"`
	DisplayName        string `json:"display_name"`
	Email              string `json:"email"`
	IsAdmin            bool   `json:"is_admin"`
	Quota              int64  `json:"quota"`
	RoleID             string `json:"role_id"` // empty: the default role
	MustChangePassword bool   `json:"must_change_password"`
	NoPassword         bool   `json:"-"` // SSO-only account: password sign-in stays impossible until one is set
}

// readNewAccount reads a sign-up or first-run form, keeping only the fields
// people may choose for themselves.
func readNewAccount(w http.ResponseWriter, r *http.Request) (NewUser, error) {
	var c NewUser
	err := readJSON(w, r, &c)
	return NewUser{Username: c.Username, Password: c.Password, DisplayName: c.DisplayName, Email: c.Email}, err
}

func uniqueErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		if strings.Contains(err.Error(), "email") {
			return errf(409, "that email is already used by another account")
		}
		return errf(409, "username is taken")
	}
	return err
}

func (a *App) createUser(n NewUser) (*User, error) {
	n.Username = strings.TrimSpace(n.Username)
	if err := validateUsername(n.Username); err != nil {
		return nil, err
	}
	dn, email, err := normalizeProfile(n.DisplayName, n.Email)
	if err != nil {
		return nil, err
	}
	hash := ""
	if !n.NoPassword {
		if err := validatePassword(n.Password); err != nil {
			return nil, err
		}
		if hash, err = hashPassword(n.Password); err != nil {
			return nil, err
		}
	}
	role := n.RoleID
	if role == "" {
		if role, err = a.defaultRoleID(a.db); err != nil {
			return nil, err
		}
	} else if _, err := getRole(a.db, role); err != nil {
		return nil, err
	}
	id := newID()
	_, err = a.db.Exec(`INSERT INTO users(id, username, password_hash, display_name, email, is_admin, quota_bytes,
		role_id, must_change_password, created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		id, n.Username, hash, dn, email, n.IsAdmin, max(0, n.Quota), role, n.MustChangePassword, now())
	if err != nil {
		return nil, uniqueErr(err)
	}
	return getUser(a.db, id)
}

func (a *App) userCount() (int, error) {
	var n int
	err := a.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (a *App) sessionUser(r *http.Request) (*User, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	var lastSeen int64
	th := hashToken(c.Value)
	u, err := scanUser(a.db.QueryRow(`SELECT `+userCols+`, s.last_seen_at
		FROM sessions s JOIN users u ON u.id = s.user_id LEFT JOIN roles r ON r.id = u.role_id
		WHERE s.token_hash=? AND s.expires_at > ? AND u.disabled = 0`, th, now()), &lastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err == nil && now()-lastSeen > 300 {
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
	if _, err := a.db.Exec(`INSERT INTO sessions(token_hash, user_id, expires_at, created_at, last_seen_at, ip, user_agent) VALUES(?,?,?,?,?,?,?)`,
		hashToken(tok), userID, exp.Unix(), now(), now(), a.clientIP(r), ua); err != nil {
		return err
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

func (a *App) usage(userID string) (int64, error) {
	var used int64
	err := a.db.QueryRow(`SELECT COALESCE((SELECT SUM(size) FROM files WHERE user_id=?),0) +
		COALESCE((SELECT SUM(size) FROM uploads WHERE user_id=?),0)`, userID, userID).Scan(&used)
	return used, err
}

// checkQuota verifies that `extra` more bytes fit into the user's quota.
func checkQuota(q querier, userID string, extra int64) error {
	var quota, used int64
	err := q.QueryRow(`SELECT quota_bytes,
		COALESCE((SELECT SUM(size) FROM files WHERE user_id=users.id),0) +
		COALESCE((SELECT SUM(size) FROM uploads WHERE user_id=users.id),0)
		FROM users WHERE id=?`, userID).Scan(&quota, &used)
	if err != nil {
		return err
	}
	if quota > 0 && used+extra > quota {
		return errf(413, "not enough storage space")
	}
	return nil
}

// ownerActive reports whether a user exists, isn't disabled and has permission p.
func ownerActive(q querier, userID, p string) bool {
	u, err := scanUser(q.QueryRow(`SELECT `+userCols+` FROM `+userJoin+` WHERE u.id=?`, userID))
	return err == nil && !u.Disabled && u.can(p)
}
