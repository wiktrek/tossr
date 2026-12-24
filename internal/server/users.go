package server

import (
	"encoding/json"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
)

type User struct {
	MFA                string `json:"mfa,omitempty"`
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
func (a *App) usage(userID string) (int64, error) {
	var used int64
	err := a.db.QueryRow(`SELECT COALESCE((SELECT SUM(size) FROM files WHERE user_id=?1),0) + COALESCE((SELECT SUM(size) FROM bin WHERE user_id=?1),0) +
		COALESCE((SELECT SUM(size) FROM uploads WHERE user_id=?),0)`, userID, userID).Scan(&used)
	return used, err
}

// checkQuota verifies that `extra` more bytes fit into the user's quota.
func checkQuota(q querier, userID string, extra int64) error {
	var quota, used int64
	err := q.QueryRow(`SELECT quota_bytes,
		COALESCE((SELECT SUM(size) FROM files WHERE user_id=users.id),0) + COALESCE((SELECT SUM(size) FROM bin WHERE user_id=users.id),0) +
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
