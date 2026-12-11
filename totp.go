package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Two-factor sign-in with time-based one-time codes (RFC 6238: SHA-1,
// 6 digits, 30 s steps), as used by every authenticator app. Secrets are
// stored encrypted with a key derived from the master key. Ten single-use
// recovery codes are issued when it's turned on.

const (
	totpStep   = 30
	totpDigits = 6
	totpSkew   = 1 // accept the previous and next step for clock drift
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func hotp(secret []byte, counter uint64) string {
	m := hmac.New(sha1.New, secret)
	var c [8]byte
	binary.BigEndian.PutUint64(c[:], counter)
	m.Write(c[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, v%1_000_000)
}

// totpMatch returns the time step the code belongs to, if it is valid now
// and newer than the last step used (so a code can't be replayed).
func totpMatch(secret []byte, code string, last int64, at time.Time) (int64, bool) {
	cur := at.Unix() / totpStep
	for d := int64(-totpSkew); d <= totpSkew; d++ {
		step := cur + d
		if step > last && subtle.ConstantTimeCompare([]byte(hotp(secret, uint64(step))), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func (a *App) totpAEAD() (cipher.AEAD, error) {
	m := hmac.New(sha256.New, a.masterKey)
	m.Write([]byte("tossr/totp/v1"))
	block, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (a *App) sealSecret(secret []byte, userID string) (string, error) {
	aead, err := a.totpAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, secret, []byte(userID))), nil
}

func (a *App) openSecret(sealed, userID string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return nil, err
	}
	aead, err := a.totpAEAD()
	if err != nil {
		return nil, err
	}
	if len(b) < aead.NonceSize() {
		return nil, errCorrupt
	}
	return aead.Open(nil, b[:aead.NonceSize()], b[aead.NonceSize():], []byte(userID))
}

// normalizeCode strips spaces and dashes people type or paste.
func normalizeCode(c string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(c))
}

func newRecoveryCodes() (plain []string, hashed string) {
	hashes := make([]string, 0, 10)
	for range 10 {
		c := strings.ToLower(randString(10))
		plain = append(plain, c[:5]+"-"+c[5:])
		hashes = append(hashes, hashToken(c))
	}
	b, _ := json.Marshal(hashes)
	return plain, string(b)
}

// checkSecondFactor verifies a TOTP or recovery code for a user that has
// two-factor sign-in enabled. It records the used step or consumes the code.
func (a *App) checkSecondFactor(r *http.Request, userID, code string) error {
	var sealed, recovery string
	var last int64
	if err := a.db.QueryRow(`SELECT totp_secret, totp_last, recovery_codes FROM users WHERE id=?`, userID).Scan(&sealed, &last, &recovery); err != nil {
		return err
	}
	code = normalizeCode(code)
	if len(code) == totpDigits {
		secret, err := a.openSecret(sealed, userID)
		if err != nil {
			return errors.New("two-factor secret can't be decrypted (was the encryption key changed?)")
		}
		step, ok := totpMatch(secret, code, last, time.Now())
		if !ok {
			return errf(401, "wrong or expired code")
		}
		// conditional update: two requests racing with the same code can't both win
		res, err := a.db.Exec(`UPDATE users SET totp_last=? WHERE id=? AND totp_last<?`, step, userID, step)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errf(401, "that code was already used, wait for the next one")
		}
		return nil
	}
	var hashes []string
	_ = json.Unmarshal([]byte(recovery), &hashes)
	for i, h := range hashes {
		if tokenMatches(code, h) {
			rest := append(append([]string{}, hashes[:i]...), hashes[i+1:]...)
			b, _ := json.Marshal(rest)
			res, err := a.db.Exec(`UPDATE users SET recovery_codes=? WHERE id=? AND recovery_codes=?`, string(b), userID, recovery)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return errf(401, "wrong or expired code")
			}
			a.logEvent(r, Event{Actor: userID, Kind: "recovery_code_used", Detail: map[string]any{"left": len(rest)}})
			return nil
		}
	}
	return errf(401, "wrong or expired code")
}

// POST /api/me/totp/setup — starts enrolment: a new secret, kept pending
// until a code from it is confirmed.
func (a *App) handleTOTPSetup(w http.ResponseWriter, r *http.Request, u *User) error {
	secret := make([]byte, 20)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	sealed, err := a.sealSecret(secret, u.ID)
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`UPDATE users SET totp_pending=? WHERE id=?`, sealed, u.ID); err != nil {
		return err
	}
	enc := b32.EncodeToString(secret)
	issuer := "tossr"
	if base := a.publicBase(r); base != "" {
		if pu, err := url.Parse(base); err == nil && pu.Hostname() != "" {
			issuer = "tossr (" + pu.Hostname() + ")"
		}
	}
	uri := (&url.URL{Scheme: "otpauth", Host: "totp", Path: "/" + issuer + ":" + u.Username,
		RawQuery: url.Values{"secret": {enc}, "issuer": {issuer}, "digits": {"6"}, "period": {"30"}}.Encode()}).String()
	return writeJSON(w, 200, map[string]any{"secret": enc, "uri": uri})
}

// POST /api/me/totp/enable {code}
func (a *App) handleTOTPEnable(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	var pending string
	if err := a.db.QueryRow(`SELECT totp_pending FROM users WHERE id=?`, u.ID).Scan(&pending); err != nil {
		return err
	}
	if pending == "" {
		return errf(400, "start the setup again")
	}
	secret, err := a.openSecret(pending, u.ID)
	if err != nil {
		return err
	}
	step, ok := totpMatch(secret, normalizeCode(body.Code), 0, time.Now())
	if !ok {
		return errf(400, "that code doesn't match; check the time on your phone and try the next code")
	}
	plain, hashed := newRecoveryCodes()
	if _, err := a.db.Exec(`UPDATE users SET totp_secret=totp_pending, totp_pending='', totp_last=?, recovery_codes=? WHERE id=?`,
		step, hashed, u.ID); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "totp_enabled"})
	return writeJSON(w, 200, map[string]any{"recovery_codes": plain})
}

func (a *App) confirmPassword(u *User, password string) error {
	var hash string
	if err := a.db.QueryRow(`SELECT password_hash FROM users WHERE id=?`, u.ID).Scan(&hash); err != nil {
		return err
	}
	if !checkPassword(hash, password) {
		return errf(400, "the password is wrong")
	}
	return nil
}

// POST /api/me/totp/disable {password}
func (a *App) handleTOTPDisable(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if err := a.confirmPassword(u, body.Password); err != nil {
		return err
	}
	if err := clearTOTP(a.db, u.ID); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "totp_disabled"})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

// POST /api/me/totp/recovery {password} — replaces the recovery codes.
func (a *App) handleTOTPRecovery(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if !u.TOTPEnabled {
		return errf(400, "two-factor sign-in is off")
	}
	if err := a.confirmPassword(u, body.Password); err != nil {
		return err
	}
	plain, hashed := newRecoveryCodes()
	if _, err := a.db.Exec(`UPDATE users SET recovery_codes=? WHERE id=?`, hashed, u.ID); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"recovery_codes": plain})
}

func clearTOTP(q querier, userID string) error {
	_, err := q.Exec(`UPDATE users SET totp_secret='', totp_pending='', totp_last=0, recovery_codes='' WHERE id=?`, userID)
	return err
}

// POST /api/admin/users/{id}/totp-reset — for users who lost their phone and codes.
func (a *App) handleAdminTOTPReset(w http.ResponseWriter, r *http.Request, me *User) error {
	u, err := getUser(a.db, r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := clearTOTP(a.db, u.ID); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: me.ID, Owner: u.ID, Kind: "totp_reset", Target: u.Username})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

func userIDByName(q querier, name string) (string, error) {
	var id string
	err := q.QueryRow(`SELECT id FROM users WHERE username=?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("no such user")
	}
	return id, err
}
