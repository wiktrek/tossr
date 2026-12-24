package server

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Signing in with a code from another device: someone signed in on their
// phone asks for a short code and types it into a TV, a shared computer or a
// new laptop. The code works once, for a few minutes. Two-factor sign-in and
// single sign-on aren't asked for again: the device that made the code
// already passed them.

const (
	loginCodeTTL = 5 * time.Minute
	loginCodeLen = 8 // from a 32-letter alphabet: 40 bits, against 10 guesses per address per 10 minutes
	// letters people don't confuse when reading a code off another screen
	loginCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

func newLoginCode() string {
	b := make([]byte, loginCodeLen)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = loginCodeAlphabet[b[i]%byte(len(loginCodeAlphabet))] // 32 divides 256: no bias
	}
	return string(b)
}

// normalizeLoginCode accepts what people type: any case, with spaces or dashes.
func normalizeLoginCode(s string) string {
	return strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(strings.TrimSpace(s)))
}

func formatLoginCode(c string) string { return c[:4] + "-" + c[4:] }

// POST /api/me/login-codes — a new code; earlier unused ones stop working.
func (a *App) handleCreateLoginCode(w http.ResponseWriter, r *http.Request, u *User) error {
	code := newLoginCode()
	exp := time.Now().Add(loginCodeTTL).Unix()
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM login_codes WHERE user_id=?`, u.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO login_codes(code_hash, user_id, expires_at, created_at) VALUES(?,?,?,?)`,
		hashToken(code), u.ID, exp, now()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"code": formatLoginCode(code), "expires_at": exp})
}

// DELETE /api/me/login-codes — the person closed the code without using it.
func (a *App) handleCancelLoginCodes(w http.ResponseWriter, r *http.Request, u *User) error {
	if _, err := a.db.Exec(`DELETE FROM login_codes WHERE user_id=?`, u.ID); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"ok": true})
}

// POST /api/login/code {code}
func (a *App) handleCodeLogin(w http.ResponseWriter, r *http.Request) error {
	rlKey := "login:" + a.clientIP(r)
	if a.loginRL.exceeded(rlKey) {
		return errf(429, "too many attempts, try again later")
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	code := normalizeLoginCode(body.Code)
	var userID string
	var disabled bool
	// deleting it first makes the code single-use even if two devices race
	err := a.db.QueryRow(`DELETE FROM login_codes WHERE code_hash=? AND expires_at>? RETURNING user_id`, hashToken(code), now()).Scan(&userID)
	if err == nil {
		err = a.db.QueryRow(`SELECT disabled FROM users WHERE id=?`, userID).Scan(&disabled)
	}
	if errors.Is(err, sql.ErrNoRows) {
		a.failedIP(r)
		a.loginRL.allow(rlKey)
		return errf(401, "that code is wrong or has expired; get a new one on your other device")
	}
	if err != nil {
		return err
	}
	if disabled {
		return errf(403, "this account has been disabled. Contact an administrator.")
	}
	if err := a.startSession(w, r, userID); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: userID, Kind: "login", Detail: map[string]any{"agent": describeAgent(r.UserAgent()), "via": "a code from another device"}})
	return writeJSON(w, 200, map[string]any{"ok": true})
}
