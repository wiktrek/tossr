package server

// Automatic HTTPS: with TOSSR_DOMAIN set, tossr gets and renews a
// certificate from Let's Encrypt by itself, so no reverse proxy is needed.
// Ports 80 and 443 on the domain must reach this server.

import (
	"crypto/tls"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/acme/autocert"
)

func (a *App) serveAutoTLS(srv *http.Server) error {
	m := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(a.cfg.Domain),
		Cache:      autocert.DirCache(filepath.Join(a.cfg.DataDir, "certs")),
		Email:      a.cfg.ACMEEmail,
	}
	// port 80: certificate checks, the Docker health check, and a redirect for everyone else
	plain := &http.Server{
		Addr:              a.cfg.HTTPAddr,
		ReadHeaderTimeout: srv.ReadHeaderTimeout,
		Handler: m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/healthz" {
				srv.Handler.ServeHTTP(w, r)
				return
			}
			http.Redirect(w, r, "https://"+a.cfg.Domain+r.URL.RequestURI(), http.StatusMovedPermanently)
		})),
	}
	go func() {
		if err := plain.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP on %s (needed for certificates): %v", a.cfg.HTTPAddr, err)
		}
	}()
	srv.RegisterOnShutdown(func() { _ = plain.Close() })
	tc := m.TLSConfig()
	tc.MinVersion = tls.VersionTLS12
	srv.TLSConfig = tc
	log.Printf("automatic HTTPS for %s (certificates in %s)", a.cfg.Domain, filepath.Join(a.cfg.DataDir, "certs"))
	return srv.ListenAndServeTLS("", "")
}

// firstRunURL is where to send someone to create the first account.
func (a *App) firstRunURL() string {
	if a.cfg.BaseURL != "" {
		return a.cfg.BaseURL
	}
	addr := a.cfg.Addr
	if strings.HasPrefix(addr, ":") {
		addr = "localhost" + addr
	}
	scheme := "http"
	if a.cfg.TLSCert != "" {
		scheme = "https"
	}
	return scheme + "://" + addr
}
