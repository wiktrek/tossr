package server

import (
	"encoding/json"
	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
	"net/http"
	"net/url"
)

type keyUser struct {
	id, name string
	creds    []wa.Credential
}

func (u keyUser) WebAuthnID() []byte                   { return []byte(u.id) }
func (u keyUser) WebAuthnName() string                 { return u.name }
func (u keyUser) WebAuthnDisplayName() string          { return u.name }
func (u keyUser) WebAuthnCredentials() []wa.Credential { return u.creds }
func (a *App) keyUser(id string) (keyUser, error) {
	u := keyUser{id: id}
	if err := a.db.QueryRow("SELECT username FROM users WHERE id=? AND disabled=0 AND (is_admin OR ?)", id, a.sso().passwordLogin()).Scan(&u.name); err != nil {
		return u, err
	}
	rows, err := a.db.Query("SELECT data FROM passkeys WHERE user_id=?", id)
	if err != nil {
		return u, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var c wa.Credential
		if err := rows.Scan(&raw); err != nil {
			return u, err
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return u, err
		}
		u.creds = append(u.creds, c)
	}
	return u, rows.Err()
}
func (a *App) keyRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/passkeys/login/{step}", a.h(func(w http.ResponseWriter, r *http.Request) error { return a.keyFlow(w, r, nil) }))
	m.HandleFunc("POST /api/me/passkeys/{step}", a.authed(a.keyFlow))
	m.HandleFunc("DELETE /api/me/passkeys", a.authed(func(w http.ResponseWriter, r *http.Request, u *User) error {
		if _, err := a.db.Exec("DELETE FROM passkeys WHERE user_id=?", u.ID); err != nil {
			return err
		}
		a.logEvent(r, Event{Actor: u.ID, Kind: "passkeys_removed"})
		return writeJSON(w, 200, true)
	}))
}
func (a *App) keyFlow(w http.ResponseWriter, r *http.Request, me *User) error {
	base := a.settings().BaseURL
	origin, err := url.Parse(base)
	if err != nil || origin.Hostname() == "" || (origin.Scheme != "https" && origin.Hostname() != "localhost") {
		return errf(400, "configure an HTTPS public URL for passkeys")
	}
	auth, err := wa.New(&wa.Config{RPDisplayName: a.settings().AppName, RPID: origin.Hostname(), RPOrigins: []string{origin.Scheme + "://" + origin.Host}, AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired}})
	if err != nil {
		return err
	}
	var u keyUser
	subject := "login"
	if me != nil {
		c, _ := r.Cookie(sessionCookie)
		subject = hashToken(c.Value)
		u, err = a.keyUser(me.ID)
		if err != nil {
			return err
		}
	}
	if !a.publicRL.allow("keys:" + a.clientIP(r)) {
		return errf(429, "try again later")
	}
	if r.PathValue("step") == "begin" {
		var options any
		var data *wa.SessionData
		if me == nil {
			options, data, err = auth.BeginDiscoverableLogin(wa.WithUserVerification(protocol.VerificationRequired))
		} else {
			var body struct{ Password string }
			if err := readJSON(w, r, &body); err != nil {
				return err
			}
			if err := a.confirmPassword(me, body.Password); err != nil {
				a.failedIP(r)
				return err
			}
			options, data, err = auth.BeginRegistration(u, wa.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired))
		}
		if err != nil {
			return err
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		token := randToken(32)
		if _, err = a.db.Exec("INSERT INTO ceremonies VALUES(?,?,?,?)", hashToken(token), subject, string(raw), now()+300); err != nil {
			return err
		}
		http.SetCookie(w, &http.Cookie{Name: "tossr_key", Value: token, Path: "/", HttpOnly: true, Secure: origin.Scheme == "https", SameSite: http.SameSiteStrictMode, MaxAge: 300})
		return writeJSON(w, 200, options)
	}
	if r.PathValue("step") != "finish" {
		return errNotFound
	}
	cookie, err := r.Cookie("tossr_key")
	if err != nil {
		return errf(400, "start again")
	}
	var raw string
	var data wa.SessionData
	if err = a.db.QueryRow("DELETE FROM ceremonies WHERE hash=? AND subject=? AND expires>? RETURNING data", hashToken(cookie.Value), subject, now()).Scan(&raw); err != nil || json.Unmarshal([]byte(raw), &data) != nil {
		return errf(400, "challenge expired")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if me != nil {
		c, err := auth.FinishRegistration(u, data, r)
		if err != nil {
			return errf(400, "passkey registration failed")
		}
		b, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if _, err = a.db.Exec("INSERT INTO passkeys VALUES(?,?,?)", c.ID, u.id, string(b)); err != nil {
			return errf(409, "could not save passkey")
		}
		a.logEvent(r, Event{Actor: u.id, Kind: "passkey_added"})
	} else {
		user, c, err := auth.FinishPasskeyLogin(func(_, handle []byte) (wa.User, error) { return a.keyUser(string(handle)) }, data, r)
		if err != nil || c.Authenticator.CloneWarning {
			a.failedIP(r)
			return errf(401, "passkey verification failed")
		}
		id := string(user.WebAuthnID())
		b, err := json.Marshal(c)
		if err != nil {
			return err
		}
		res, err := a.db.Exec("UPDATE passkeys SET data=? WHERE id=? AND user_id=?", string(b), c.ID, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errf(401, "passkey removed")
		}
		if err = a.startSession(w, r, id); err != nil {
			return err
		}
		a.logEvent(r, Event{Actor: id, Kind: "login", Detail: map[string]any{"via": "passkey"}})
	}
	return writeJSON(w, 200, true)
}
