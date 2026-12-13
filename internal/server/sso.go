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
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"tossr/internal/oidc"
)

// Single sign-on with OpenID Connect providers. Admins add providers under
// Administration → Single sign-on; people then sign in with a button on the
// login page, and can link a provider to an existing account in Settings.

const (
	ssoPurpose = "tossr/sso/v1"
	ssoCookie  = "tossr_sso"
	ssoTTL     = 10 * time.Minute
)

type SSOProvider struct {
	ID             string `json:"id"` // in URLs and linked identities, so it never changes
	Name           string `json:"name"`
	Issuer         string `json:"issuer"`
	ClientID       string `json:"client_id"`
	ClientSecret   string `json:"client_secret,omitempty"` // only sent by the admin UI; stored sealed
	SealedSecret   string `json:"sealed_secret,omitempty"`
	HasSecret      bool   `json:"has_secret"`
	Scopes         string `json:"scopes"`          // besides openid; "email profile" if empty
	AutoCreate     bool   `json:"auto_create"`     // create an account on first sign-in
	LinkByEmail    bool   `json:"link_by_email"`   // a verified email signs in to the account with that email
	AllowedDomains string `json:"allowed_domains"` // email domains allowed to sign in, empty = any
}

type SSOSettings struct {
	Providers []SSOProvider `json:"providers"`
	// only admins may sign in with a password (a way in when the provider is down)
	DisablePasswordLogin bool `json:"disable_password_login"`
}

type ssoButton struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *SSOSettings) public() []ssoButton {
	out := []ssoButton{}
	for _, p := range s.Providers {
		out = append(out, ssoButton{p.ID, p.Name})
	}
	return out
}

func (s *SSOSettings) passwordLogin() bool { return !s.DisablePasswordLogin || len(s.Providers) == 0 }

func (s *SSOSettings) provider(id string) *SSOProvider {
	for i := range s.Providers {
		if s.Providers[i].ID == id {
			return &s.Providers[i]
		}
	}
	return nil
}

func (p *SSOProvider) allowsEmail(email string, verified bool) bool {
	if p.AllowedDomains == "" {
		return true
	}
	_, domain, ok := strings.Cut(strings.ToLower(email), "@")
	if !ok || !verified {
		return false
	}
	for _, d := range strings.Fields(p.AllowedDomains) {
		if domain == d {
			return true
		}
	}
	return false
}

func (a *App) sso() *SSOSettings {
	if s := a.ssoCfg.Load(); s != nil {
		return s
	}
	return &SSOSettings{}
}

func (a *App) loadSSO() error {
	var raw string
	err := a.db.QueryRow(`SELECT value FROM settings WHERE key='sso'`).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	s := &SSOSettings{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), s); err != nil {
			return err
		}
	}
	a.ssoCfg.Store(s)
	return nil
}

var ssoIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// normalize validates providers from the admin UI and seals new client secrets,
// keeping the saved secret where none was entered.
func (a *App) normalizeSSO(s *SSOSettings, old *SSOSettings) error {
	seen := map[string]bool{}
	for i := range s.Providers {
		p := &s.Providers[i]
		p.ID = strings.ToLower(strings.TrimSpace(p.ID))
		p.Name = strings.TrimSpace(p.Name)
		p.Issuer = strings.TrimRight(strings.TrimSpace(p.Issuer), "/")
		p.ClientID = strings.TrimSpace(p.ClientID)
		p.Scopes = strings.Join(strings.Fields(p.Scopes), " ")
		p.AllowedDomains = strings.Join(strings.Fields(strings.ToLower(strings.NewReplacer(",", " ", "@", "").Replace(p.AllowedDomains))), " ")
		switch {
		case !ssoIDRe.MatchString(p.ID):
			return errf(400, "provider IDs use lowercase letters, digits and dashes (up to 32)")
		case seen[p.ID]:
			return errf(400, "two providers have the ID %q", p.ID)
		case p.Name == "" || utf8.RuneCountInString(p.Name) > 40:
			return errf(400, "give %s a name of up to 40 characters", p.ID)
		case p.ClientID == "":
			return errf(400, "%s needs a client ID", p.Name)
		}
		seen[p.ID] = true
		if u, err := url.Parse(p.Issuer); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return errf(400, "the issuer of %s must look like https://accounts.example.com", p.Name)
		}
		p.SealedSecret = ""
		if p.ClientSecret != "" {
			sealed, err := a.seal(ssoPurpose, []byte(p.ClientSecret), p.ID)
			if err != nil {
				return err
			}
			p.SealedSecret, p.ClientSecret = sealed, ""
		} else if prev := old.provider(p.ID); prev != nil {
			p.SealedSecret = prev.SealedSecret
		}
		p.HasSecret = p.SealedSecret != ""
	}
	return nil
}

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

// ---------- linked accounts in Settings ----------

type identity struct {
	ID           string `json:"id"`
	Provider     string `json:"provider"`
	ProviderName string `json:"provider_name"`
	Email        string `json:"email"`
	CreatedAt    int64  `json:"created_at"`
	LastUsedAt   int64  `json:"last_used_at"`
}

func (a *App) handleListIdentities(w http.ResponseWriter, r *http.Request, u *User) error {
	rows, err := a.db.Query(`SELECT id, provider, email, created_at, last_used_at FROM identities WHERE user_id=? ORDER BY created_at`, u.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	sso := a.sso()
	out := []identity{}
	for rows.Next() {
		var i identity
		if err := rows.Scan(&i.ID, &i.Provider, &i.Email, &i.CreatedAt, &i.LastUsedAt); err != nil {
			return err
		}
		i.ProviderName = i.Provider
		if p := sso.provider(i.Provider); p != nil {
			i.ProviderName = p.Name
		}
		out = append(out, i)
	}
	return writeJSON(w, 200, out)
}

func (a *App) handleUnlinkIdentity(w http.ResponseWriter, r *http.Request, u *User) error {
	if !u.HasPassword {
		var n int
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM identities WHERE user_id=?`, u.ID).Scan(&n); err != nil {
			return err
		}
		if n <= 1 {
			return errf(400, "set a password first, or you won't be able to sign in")
		}
	}
	var provider string
	err := a.db.QueryRow(`DELETE FROM identities WHERE id=? AND user_id=? RETURNING provider`, r.PathValue("id"), u.ID).Scan(&provider)
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	name := provider
	if p := a.sso().provider(provider); p != nil {
		name = p.Name
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "sso_unlinked", Target: name})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------- admin ----------

func (a *App) ssoForAdmin(r *http.Request, s *SSOSettings) map[string]any {
	out := *s
	out.Providers = make([]SSOProvider, len(s.Providers))
	for i, p := range s.Providers {
		p.SealedSecret = ""
		out.Providers[i] = p
	}
	return map[string]any{"settings": out, "callback_url": a.publicBase(r) + "/api/sso/{id}/callback"}
}

func (a *App) handleGetSSO(w http.ResponseWriter, r *http.Request, _ *User) error {
	return writeJSON(w, 200, a.ssoForAdmin(r, a.sso()))
}

func (a *App) handlePutSSO(w http.ResponseWriter, r *http.Request, me *User) error {
	var s SSOSettings
	if err := readJSON(w, r, &s); err != nil {
		return err
	}
	old := a.sso()
	if err := a.normalizeSSO(&s, old); err != nil {
		return err
	}
	// check new or changed issuers now, so a typo shows up here and not on the login page
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	for _, p := range s.Providers {
		if prev := old.provider(p.ID); prev == nil || prev.Issuer != p.Issuer {
			if _, err := a.discover(ctx, p.Issuer); err != nil {
				return errf(400, "%s: can't read the provider's settings from %s (%v)", p.Name, p.Issuer, err)
			}
		}
	}
	b, _ := json.Marshal(s)
	if _, err := a.db.Exec(`INSERT INTO settings(key, value) VALUES('sso', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(b)); err != nil {
		return err
	}
	a.ssoCfg.Store(&s)
	a.logEvent(r, Event{Actor: me.ID, Kind: "settings_updated", Detail: map[string]any{"section": "sso"}})
	return writeJSON(w, 200, a.ssoForAdmin(r, &s))
}
