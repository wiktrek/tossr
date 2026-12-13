// Package oidc implements the parts of OpenID Connect a web app needs to let
// people sign in with an identity provider (Google, Microsoft, Authentik,
// Keycloak, Authelia, …): discovery, the authorization code flow with PKCE,
// and reading the signed-in person's claims.
//
// The ID token is read straight from the token endpoint over TLS, so its
// signature isn't checked; OpenID Connect Core 3.1.3.7 allows trusting the
// TLS connection to the issuer instead. Issuer, audience, expiry and nonce are
// still verified.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Provider holds the endpoints from an issuer's discovery document.
type Provider struct {
	Issuer      string   `json:"issuer"`
	AuthURL     string   `json:"authorization_endpoint"`
	TokenURL    string   `json:"token_endpoint"`
	UserinfoURL string   `json:"userinfo_endpoint"`
	AuthMethods []string `json:"token_endpoint_auth_methods_supported"`
}

// Client identifies this app to a provider.
type Client struct {
	ID          string
	Secret      string
	RedirectURL string
	Scopes      []string // "openid" is always added
}

// Claims are what tossr needs to know about the person who signed in.
type Claims struct {
	Subject           string `json:"sub"`
	Email             string `json:"email"`
	EmailVerified     bool   `json:"-"`
	Name              string `json:"name"`
	PreferredUsername string `json:"preferred_username"`
}

// Discover fetches the issuer's /.well-known/openid-configuration.
func Discover(ctx context.Context, hc *http.Client, issuer string) (*Provider, error) {
	issuer = strings.TrimRight(issuer, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	var p Provider
	if err := doJSON(hc, req, &p); err != nil {
		return nil, fmt.Errorf("discovery: %w", err)
	}
	if strings.TrimRight(p.Issuer, "/") != issuer {
		return nil, fmt.Errorf("discovery: the provider calls itself %q, not %q", p.Issuer, issuer)
	}
	if p.AuthURL == "" || p.TokenURL == "" {
		return nil, errors.New("discovery: authorization or token endpoint missing")
	}
	return &p, nil
}

// NewVerifier returns a random PKCE code verifier; random state and nonce
// values can be made with it too.
func NewVerifier() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// AuthCodeURL is where to send the browser to sign in.
func (p *Provider) AuthCodeURL(c Client, state, nonce, verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {c.ID},
		"redirect_uri":          {c.RedirectURL},
		"scope":                 {strings.Join(scopes(c.Scopes), " ")},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	sep := "?"
	if strings.Contains(p.AuthURL, "?") {
		sep = "&"
	}
	return p.AuthURL + sep + q.Encode()
}

func scopes(extra []string) []string {
	out := []string{"openid"}
	for _, s := range extra {
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Exchange trades the code from the callback for the person's claims.
func (p *Provider) Exchange(ctx context.Context, hc *http.Client, c Client, code, verifier, nonce string) (*Claims, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {c.RedirectURL},
		"code_verifier": {verifier},
	}
	// client_secret_basic is the default; use the form only if the provider says it doesn't support basic
	basic := len(p.AuthMethods) == 0 || slices.Contains(p.AuthMethods, "client_secret_basic")
	if !basic {
		form.Set("client_id", c.ID)
		form.Set("client_secret", c.Secret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basic {
		req.SetBasicAuth(url.QueryEscape(c.ID), url.QueryEscape(c.Secret))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	if err := doJSON(hc, req, &tok); err != nil {
		return nil, fmt.Errorf("token: %w", err)
	}
	claims, err := p.checkIDToken(tok.IDToken, c.ID, nonce, time.Now())
	if err != nil {
		return nil, err
	}
	if p.UserinfoURL != "" && tok.AccessToken != "" && (claims.Email == "" || claims.Name == "") {
		if err := p.addUserinfo(ctx, hc, tok.AccessToken, claims); err != nil {
			return nil, err
		}
	}
	return claims, nil
}

// rawClaims decodes the claims that providers send in different shapes.
type rawClaims struct {
	Claims
	Issuer        string          `json:"iss"`
	Audience      json.RawMessage `json:"aud"`
	Expiry        int64           `json:"exp"`
	Nonce         string          `json:"nonce"`
	EmailVerified json.RawMessage `json:"email_verified"`
}

func (r *rawClaims) claims() *Claims {
	c := r.Claims
	// most send a boolean, some (older Cognito, a few Azure setups) a string
	v := strings.Trim(string(r.EmailVerified), `"`)
	c.EmailVerified = v == "true"
	return &c
}

func (p *Provider) checkIDToken(token, clientID, nonce string, now time.Time) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("the provider didn't return an ID token (is the openid scope allowed?)")
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, errors.New("ID token: bad encoding")
	}
	var raw rawClaims
	if err := json.Unmarshal(payload, &raw); err != nil {
		return nil, errors.New("ID token: bad claims")
	}
	var aud []string
	if json.Unmarshal(raw.Audience, &aud) != nil {
		var one string
		_ = json.Unmarshal(raw.Audience, &one)
		aud = []string{one}
	}
	switch {
	case strings.TrimRight(raw.Issuer, "/") != strings.TrimRight(p.Issuer, "/"):
		return nil, errors.New("ID token: wrong issuer")
	case !slices.Contains(aud, clientID):
		return nil, errors.New("ID token: issued for another client")
	case raw.Expiry != 0 && now.Unix() > raw.Expiry+60:
		return nil, errors.New("ID token: expired (is the server clock right?)")
	case raw.Nonce != nonce:
		return nil, errors.New("ID token: nonce mismatch")
	case raw.Subject == "":
		return nil, errors.New("ID token: no subject")
	}
	return raw.claims(), nil
}

func (p *Provider) addUserinfo(ctx context.Context, hc *http.Client, accessToken string, c *Claims) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.UserinfoURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	var raw rawClaims
	if err := doJSON(hc, req, &raw); err != nil {
		return fmt.Errorf("userinfo: %w", err)
	}
	if raw.Subject != c.Subject {
		return errors.New("userinfo: subject doesn't match the ID token")
	}
	u := raw.claims()
	if c.Email == "" {
		c.Email, c.EmailVerified = u.Email, u.EmailVerified
	}
	if c.Name == "" {
		c.Name = u.Name
	}
	if c.PreferredUsername == "" {
		c.PreferredUsername = u.PreferredUsername
	}
	return nil
}

func doJSON(hc *http.Client, req *http.Request, v any) error {
	req.Header.Set("Accept", "application/json")
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error != "" {
			return fmt.Errorf("%s %s", e.Error, e.Description)
		}
		return fmt.Errorf("%s answered %s", req.URL.Host, res.Status)
	}
	return json.Unmarshal(body, v)
}
