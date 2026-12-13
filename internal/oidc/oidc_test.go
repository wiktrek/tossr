package oidc

import (
	"encoding/base64"
	"testing"
	"time"
)

func token(payload string) string {
	return "e30." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".sig"
}

func TestCheckIDToken(t *testing.T) {
	p := &Provider{Issuer: "https://id.example.com"}
	now := time.Unix(1000, 0)
	c, err := p.checkIDToken(token(`{"iss":"https://id.example.com/","aud":["x","app"],"exp":2000,"nonce":"n","sub":"42","email":"a@b.c","email_verified":"true"}`), "app", "n", now)
	if err != nil || c.Subject != "42" || !c.EmailVerified {
		t.Fatalf("valid token: %v %+v", err, c)
	}
	bad := map[string]string{
		"issuer":  `{"iss":"https://evil.com","aud":"app","nonce":"n","sub":"1"}`,
		"aud":     `{"iss":"https://id.example.com","aud":"other","nonce":"n","sub":"1"}`,
		"nonce":   `{"iss":"https://id.example.com","aud":"app","nonce":"x","sub":"1"}`,
		"expired": `{"iss":"https://id.example.com","aud":"app","nonce":"n","sub":"1","exp":900}`,
		"subject": `{"iss":"https://id.example.com","aud":"app","nonce":"n"}`,
	}
	for name, payload := range bad {
		if _, err := p.checkIDToken(token(payload), "app", "n", now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
