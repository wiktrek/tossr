package server

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"tossr/internal/oidc"
)

// ---------- provider discovery ----------

type oidcCache struct {
	mu sync.Mutex
	m  map[string]cachedProvider
}

type cachedProvider struct {
	p  *oidc.Provider
	at time.Time
}

func (a *App) discover(ctx context.Context, issuer string) (*oidc.Provider, error) {
	c := &a.oidcCache
	c.mu.Lock()
	hit, ok := c.m[issuer]
	c.mu.Unlock()
	if ok && time.Since(hit.at) < time.Hour {
		return hit.p, nil
	}
	p, err := oidc.Discover(ctx, a.ssoClient, issuer)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]cachedProvider{}
	}
	c.m[issuer] = cachedProvider{p, time.Now()}
	c.mu.Unlock()
	return p, nil
}

func (a *App) oidcClient(r *http.Request, p *SSOProvider) (oidc.Client, error) {
	c := oidc.Client{ID: p.ClientID, RedirectURL: a.publicBase(r) + "/api/sso/" + p.ID + "/callback", Scopes: strings.Fields(p.Scopes)}
	if len(c.Scopes) == 0 {
		c.Scopes = []string{"email", "profile"}
	}
	if p.SealedSecret != "" {
		secret, err := a.unseal(ssoPurpose, p.SealedSecret, p.ID)
		if err != nil {
			return c, errors.New("the client secret can't be decrypted (was the encryption key changed?)")
		}
		c.Secret = string(secret)
	}
	return c, nil
}

// ---------- sign-in flow ----------

// ssoState travels in a signed, short-lived cookie from the start of the
// sign-in to the callback, tying the callback to this browser.
type ssoState struct {
	Provider string `json:"p"`
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Next     string `json:"x,omitempty"`
	LinkUser string `json:"u,omitempty"` // linking to a signed-in account instead of signing in
}

func (a *App) beginSSO(w http.ResponseWriter, r *http.Request, p *SSOProvider, st ssoState) (string, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	prov, err := a.discover(ctx, p.Issuer)
	if err != nil {
		return "", err
	}
	c, err := a.oidcClient(r, p)
	if err != nil {
		return "", err
	}
	st.Provider, st.State, st.Nonce, st.Verifier = p.ID, oidc.NewVerifier(), oidc.NewVerifier(), oidc.NewVerifier()
	b, _ := json.Marshal(st)
	payload := base64.RawURLEncoding.EncodeToString(b)
	http.SetCookie(w, &http.Cookie{
		Name: ssoCookie, Value: payload + "." + a.signKey("sso|"+payload, ssoTTL), Path: "/api/sso/",
		MaxAge: int(ssoTTL.Seconds()), HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: a.isSecure(r),
	})
	return prov.AuthCodeURL(c, st.State, st.Nonce, st.Verifier), nil
}

func (a *App) readSSOState(w http.ResponseWriter, r *http.Request) (*ssoState, bool) {
	c, err := r.Cookie(ssoCookie)
	http.SetCookie(w, &http.Cookie{Name: ssoCookie, Path: "/api/sso/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	if err != nil {
		return nil, false
	}
	payload, sig, ok := strings.Cut(c.Value, ".")
	if !ok || !a.verifyKey("sso|"+payload, sig) {
		return nil, false
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	var st ssoState
	if err != nil || json.Unmarshal(b, &st) != nil {
		return nil, false
	}
	return &st, true
}

// localPath accepts only paths on this site as where to go after signing in.
func localPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n") {
		return "/"
	}
	return p
}

func ssoFail(w http.ResponseWriter, r *http.Request, page, msg string) {
	http.Redirect(w, r, page+"?sso_error="+url.QueryEscape(msg), http.StatusSeeOther)
}

// GET /api/sso/{id}/start — the button on the login page.
func (a *App) handleSSOStart(w http.ResponseWriter, r *http.Request) {
	p := a.sso().provider(r.PathValue("id"))
	if p == nil {
		ssoFail(w, r, "/login", "this sign-in option no longer exists")
		return
	}
	to, err := a.beginSSO(w, r, p, ssoState{Next: localPath(r.URL.Query().Get("next"))})
	if err != nil {
		log.Printf("sso %s: %v", p.ID, err)
		ssoFail(w, r, "/login", p.Name+" can't be reached right now: "+err.Error())
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// POST /api/me/sso/{id} — starts linking a provider to the signed-in account.
func (a *App) handleSSOLink(w http.ResponseWriter, r *http.Request, u *User) error {
	p := a.sso().provider(r.PathValue("id"))
	if p == nil {
		return errNotFound
	}
	to, err := a.beginSSO(w, r, p, ssoState{LinkUser: u.ID})
	if err != nil {
		return errf(502, "%s can't be reached right now: %v", p.Name, err)
	}
	return writeJSON(w, 200, map[string]any{"url": to})
}

// GET /api/sso/{id}/callback — the provider sends the browser back here.
func (a *App) handleSSOCallback(w http.ResponseWriter, r *http.Request) {
	st, ok := a.readSSOState(w, r)
	page := "/login"
	if ok && st.LinkUser != "" {
		page = "/settings"
	}
	q := r.URL.Query()
	p := a.sso().provider(r.PathValue("id"))
	switch {
	case !ok:
		ssoFail(w, r, page, "the sign-in took too long or was started in another browser; try again")
		return
	case p == nil || st.Provider != p.ID:
		ssoFail(w, r, page, "this sign-in option no longer exists")
		return
	case q.Get("error") != "":
		msg := q.Get("error_description")
		if msg == "" {
			msg = q.Get("error")
		}
		ssoFail(w, r, page, p.Name+": "+msg)
		return
	case subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(st.State)) != 1:
		ssoFail(w, r, page, "the sign-in didn't match this browser; try again")
		return
	}
	claims, err := a.finishSSO(r, p, st, q.Get("code"))
	if err != nil {
		log.Printf("sso %s: %v", p.ID, err)
		ssoFail(w, r, page, fmt.Sprintf("Signing in with %s failed: %v", p.Name, err))
		return
	}
	if !p.allowsEmail(claims.Email, claims.EmailVerified) {
		ssoFail(w, r, page, fmt.Sprintf("your %s account (%s) isn't allowed to sign in here", p.Name, claims.Email))
		return
	}
	if st.LinkUser != "" {
		if err := a.linkIdentity(r, st.LinkUser, p, claims); err != nil {
			ssoFail(w, r, page, err.Error())
			return
		}
		http.Redirect(w, r, "/settings?sso_linked="+url.QueryEscape(p.Name), http.StatusSeeOther)
		return
	}
	userID, err := a.ssoAccount(r, p, claims)
	if err == nil {
		err = a.ssoSignIn(w, r, p, userID)
	}
	if err != nil {
		var ae *apiError
		if !errors.As(err, &ae) {
			log.Printf("sso %s: %v", p.ID, err)
			err = errors.New("something went wrong on the server")
		}
		ssoFail(w, r, page, err.Error())
		return
	}
	http.Redirect(w, r, localPath(st.Next), http.StatusSeeOther)
}

func (a *App) finishSSO(r *http.Request, p *SSOProvider, st *ssoState, code string) (*oidc.Claims, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	prov, err := a.discover(ctx, p.Issuer)
	if err != nil {
		return nil, err
	}
	c, err := a.oidcClient(r, p)
	if err != nil {
		return nil, err
	}
	return prov.Exchange(ctx, a.ssoClient, c, code, st.Verifier, st.Nonce)
}

// ssoAccount finds (or, if the provider allows it, links or creates) the
// account for someone who signed in with a provider.
func (a *App) ssoAccount(r *http.Request, p *SSOProvider, c *oidc.Claims) (string, error) {
	var userID string
	err := a.db.QueryRow(`SELECT user_id FROM identities WHERE provider=? AND subject=?`, p.ID, c.Subject).Scan(&userID)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return userID, err
	}
	email := ""
	if c.EmailVerified {
		email = c.Email
	}
	if email != "" {
		err := a.db.QueryRow(`SELECT id FROM users WHERE email=? COLLATE NOCASE`, email).Scan(&userID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if userID != "" {
			if !p.LinkByEmail {
				return "", errf(409, "an account with %s already exists. Sign in with your password, then link %s under Settings.", email, p.Name)
			}
			return userID, a.linkIdentity(r, userID, p, c)
		}
	}
	if !p.AutoCreate {
		return "", errf(403, "no account is linked to this %s account. Sign in another way and link it under Settings, or ask an administrator.", p.Name)
	}
	username, err := a.freeUsername(c)
	if err != nil {
		return "", err
	}
	u, err := a.createUser(NewUser{Username: username, DisplayName: c.Name, Email: email, NoPassword: true, Quota: a.settings().DefaultQuota})
	if err != nil {
		return "", err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "signup", Target: u.Username, Detail: map[string]any{"via": p.Name}})
	return u.ID, a.linkIdentity(r, u.ID, p, c)
}

func (a *App) linkIdentity(r *http.Request, userID string, p *SSOProvider, c *oidc.Claims) error {
	_, err := a.db.Exec(`INSERT INTO identities(id, user_id, provider, subject, email, created_at) VALUES(?,?,?,?,?,?)`,
		newID(), userID, p.ID, c.Subject, c.Email, now())
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		var owner string
		_ = a.db.QueryRow(`SELECT user_id FROM identities WHERE provider=? AND subject=?`, p.ID, c.Subject).Scan(&owner)
		if owner == userID {
			return nil // already linked
		}
		if owner != "" {
			return errf(409, "this %s account is already linked to another user", p.Name)
		}
		return errf(409, "a different %s account is already linked; remove it first", p.Name)
	}
	if err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: userID, Kind: "sso_linked", Target: p.Name, Detail: map[string]any{"email": c.Email}})
	return nil
}

func (a *App) ssoSignIn(w http.ResponseWriter, r *http.Request, p *SSOProvider, userID string) error {
	var disabled bool
	if err := a.db.QueryRow(`SELECT disabled FROM users WHERE id=?`, userID).Scan(&disabled); err != nil {
		return err
	}
	if disabled {
		a.logEvent(r, Event{Owner: userID, Kind: "login_failed", Detail: map[string]any{"reason": "disabled", "via": p.Name}})
		return errf(403, "this account has been disabled. Contact an administrator.")
	}
	if err := a.startSession(w, r, userID); err != nil {
		return err
	}
	_, _ = a.db.Exec(`UPDATE identities SET last_used_at=? WHERE user_id=? AND provider=?`, now(), userID, p.ID)
	a.logEvent(r, Event{Actor: userID, Kind: "login", Detail: map[string]any{"agent": describeAgent(r.UserAgent()), "via": p.Name}})
	return nil
}

// freeUsername picks an unused username from what the provider knows about the person.
func (a *App) freeUsername(c *oidc.Claims) (string, error) {
	base := c.PreferredUsername
	if base == "" {
		base = c.Email
	}
	base, _, _ = strings.Cut(base, "@")
	if base == "" {
		base = c.Name
	}
	base = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
			return r
		case r == ' ':
			return '.'
		}
		return -1
	}, base)
	if len(base) > 28 {
		base = base[:28]
	}
	if len(base) < 2 {
		base = "user"
	}
	for i := 1; i < 100; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s%d", base, i)
		}
		var n int
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM users WHERE username=?`, name).Scan(&n); err != nil {
			return "", err
		}
		if n == 0 {
			return name, nil
		}
	}
	return base + "-" + randString(3), nil
}
