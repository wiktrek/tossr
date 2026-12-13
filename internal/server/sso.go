package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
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
