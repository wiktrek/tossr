package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// fakeIdP is a minimal OpenID provider that signs in whoever it's told to.
type fakeIdP struct {
	*httptest.Server
	claims    map[string]any
	nonce     string
	challenge string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	f := &fakeIdP{}
	mux := http.NewServeMux()
	f.Server = httptest.NewServer(mux)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.URL, "authorization_endpoint": f.URL + "/auth", "token_endpoint": f.URL + "/token",
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := r.BasicAuth()
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if id != "tossr" || secret != "s3cret" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge || r.FormValue("code") != "good" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		c := map[string]any{"iss": f.URL, "aud": "tossr", "nonce": f.nonce}
		for k, v := range f.claims {
			c[k] = v
		}
		b, _ := json.Marshal(c)
		tok := "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "id_token": tok})
	})
	t.Cleanup(f.Close)
	return f
}

func TestSSOSignIn(t *testing.T) {
	idp := newFakeIdP(t)
	dir := t.TempDir()
	a, err := newApp(Config{DataDir: dir, StorageDir: dir, AppName: "tossr", ChunkSize: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if _, err := a.createUser(NewUser{Username: "admin", Password: "password1", Email: "boss@example.com", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}
	sso := SSOSettings{Providers: []SSOProvider{{ID: "idp", Name: "Test IdP", Issuer: idp.URL, ClientID: "tossr", ClientSecret: "s3cret", AutoCreate: true}}}
	if err := a.normalizeSSO(&sso, a.sso()); err != nil {
		t.Fatal(err)
	}
	a.ssoCfg.Store(&sso)
	srv := httptest.NewServer(a.routes())
	defer srv.Close()

	signIn := func(claims map[string]any, code string) (*http.Client, string) {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := c.Get(srv.URL + "/api/sso/idp/start?next=/drops")
		if err != nil {
			t.Fatal(err)
		}
		loc, _ := url.Parse(res.Header.Get("Location"))
		q := loc.Query()
		if !strings.HasPrefix(loc.String(), idp.URL+"/auth") || q.Get("redirect_uri") != srv.URL+"/api/sso/idp/callback" {
			t.Fatalf("start redirected to %s", loc)
		}
		idp.nonce, idp.challenge, idp.claims = q.Get("nonce"), q.Get("code_challenge"), claims
		res, err = c.Get(srv.URL + "/api/sso/idp/callback?code=" + code + "&state=" + q.Get("state"))
		if err != nil {
			t.Fatal(err)
		}
		return c, res.Header.Get("Location")
	}
	status := func(c *http.Client) map[string]any {
		res, err := c.Get(srv.URL + "/api/status")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var s map[string]any
		_ = json.NewDecoder(res.Body).Decode(&s)
		u, _ := s["user"].(map[string]any)
		return u
	}

	// a new person gets an account without a password
	c, to := signIn(map[string]any{"sub": "u1", "email": "Anna.K@example.com", "email_verified": true, "name": "Anna K"}, "good")
	if to != "/drops" {
		t.Fatalf("sign-in went to %q", to)
	}
	u := status(c)
	if u == nil || u["username"] != "Anna.K" || u["has_password"] != false || u["display_name"] != "Anna K" {
		t.Fatalf("unexpected user %v", u)
	}
	// the same subject signs in to the same account
	c, _ = signIn(map[string]any{"sub": "u1"}, "good")
	if u2 := status(c); u2 == nil || u2["id"] != u["id"] {
		t.Fatalf("second sign-in got %v", u2)
	}
	// an existing email isn't taken over unless the provider links by email
	if _, to = signIn(map[string]any{"sub": "u2", "email": "boss@example.com", "email_verified": true}, "good"); !strings.Contains(to, "sso_error=") {
		t.Fatalf("email collision went to %q", to)
	}
	// a rejected code ends on the login page with the reason
	if _, to = signIn(map[string]any{"sub": "u3"}, "bad"); !strings.HasPrefix(to, "/login?sso_error=") || !strings.Contains(to, "invalid_grant") {
		t.Fatalf("bad code went to %q", to)
	}
	// a callback without the cookie from the start is refused
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).
		Get(srv.URL + "/api/sso/idp/callback?code=good&state=x")
	if err != nil {
		t.Fatal(err)
	}
	if to := res.Header.Get("Location"); !strings.HasPrefix(to, "/login?sso_error=") {
		t.Fatalf("forged callback went to %q", to)
	}
}

func TestLocalPath(t *testing.T) {
	for in, want := range map[string]string{"/drops": "/drops", "//evil.com": "/", "https://evil.com": "/", "/\\evil.com": "/", "": "/"} {
		if got := localPath(in); got != want {
			t.Errorf("localPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoginCode(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(Config{DataDir: dir, StorageDir: dir, AppName: "tossr", ChunkSize: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if _, err := a.createUser(NewUser{Username: "anna", Password: "password1"}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	post := func(c *http.Client, path, body string) (int, map[string]any) {
		req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
		req.Header.Set("X-Tossr", "1")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	client := func() *http.Client { jar, _ := cookiejar.New(nil); return &http.Client{Jar: jar} }

	phone := client()
	if code, _ := post(phone, "/api/login", `{"username":"anna","password":"password1"}`); code != 200 {
		t.Fatalf("login: %d", code)
	}
	_, out := post(phone, "/api/me/login-codes", ``)
	code, _ := out["code"].(string)
	if len(code) != 9 || code[4] != '-' {
		t.Fatalf("code %q", code)
	}
	// typed sloppily on the TV: lowercase, with a space
	tv := client()
	if st, out := post(tv, "/api/login/code", `{"code":"`+strings.ToLower(code[:4])+" "+code[5:]+`"}`); st != 200 {
		t.Fatalf("code sign-in: %d %v", st, out)
	}
	// used codes don't work twice
	if st, _ := post(client(), "/api/login/code", `{"code":"`+code+`"}`); st != 401 {
		t.Fatalf("reused code: %d", st)
	}
	// a new code replaces the previous one
	_, out = post(phone, "/api/me/login-codes", ``)
	first := out["code"].(string)
	post(phone, "/api/me/login-codes", ``)
	if st, _ := post(client(), "/api/login/code", `{"code":"`+first+`"}`); st != 401 {
		t.Fatalf("replaced code: %d", st)
	}
	// signed-out visitors can't make codes
	if st, _ := post(client(), "/api/me/login-codes", ``); st != 401 {
		t.Fatalf("anonymous code: %d", st)
	}
}
