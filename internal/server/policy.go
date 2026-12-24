package server

import (
	"net/http"
	"net/netip"
	"strings"
	"time"
)

func entries(s string) []string { return strings.Fields(strings.ReplaceAll(s, ",", " ")) }
func (s ServerSettings) checkLists() error {
	for _, v := range entries(s.IPAllow + " " + s.IPBlock) {
		if _, err := netip.ParsePrefix(v); err != nil {
			if _, err = netip.ParseAddr(v); err != nil {
				return errf(400, "invalid IP address or CIDR")
			}
		}
	}
	for _, v := range entries(strings.ToUpper(s.CountryAllow + " " + s.CountryBlock)) {
		if len(v) != 2 || v[0] < 'A' || v[0] > 'Z' || v[1] < 'A' || v[1] > 'Z' {
			return errf(400, "use two-letter country codes")
		}
	}
	return nil
}
func (a *App) networkAllowed(r *http.Request, s ServerSettings) bool {
	ip, _ := netip.ParseAddr(a.clientIP(r))
	country := ""
	if a.cfg.TrustProxy {
		country = r.Header.Get("X-Tossr-Country")
	}
	match := func(list string, geo bool) bool {
		for _, v := range entries(list) {
			if geo {
				if strings.EqualFold(country, v) {
					return true
				}
				continue
			}
			if prefix, err := netip.ParsePrefix(v); err == nil && prefix.Contains(ip.Unmap()) {
				return true
			}
			if addr, err := netip.ParseAddr(v); err == nil && addr.Unmap() == ip.Unmap() {
				return true
			}
		}
		return false
	}
	if len(entries(s.CountryAllow+s.CountryBlock)) > 0 && len(country) != 2 {
		return false
	}
	return !match(s.IPBlock, false) && !match(s.CountryBlock, true) && (len(entries(s.IPAllow)) == 0 || match(s.IPAllow, false)) && (len(entries(s.CountryAllow)) == 0 || match(s.CountryAllow, true))
}
func (a *App) failedIP(r *http.Request) {
	ip := a.clientIP(r)
	if a.loginRL.allow("ban:"+ip) && a.loginRL.exceeded("ban:"+ip) {
		a.logEvent(r, Event{Kind: "ip_banned"})
	}
}
func (a *App) guard(w http.ResponseWriter, r *http.Request, next http.Handler) {
	p := r.URL.Path
	if p == "/healthz" {
		next.ServeHTTP(w, r)
		return
	}
	st := a.settings()
	if !a.networkAllowed(r, st) {
		http.Error(w, "Network access denied", 403)
		return
	}
	ip := a.clientIP(r)
	if a.loginRL.exceeded("ban:" + ip) {
		w.Header().Set("Retry-After", "600")
		http.Error(w, "Temporarily blocked after repeated failures", 429)
		return
	}
	limit := 0
	key := "down:" + ip
	if r.Method == "GET" && (strings.HasSuffix(p, "/download") || strings.HasSuffix(p, "/zip") || strings.Contains(p, "/files/") || strings.HasPrefix(p, "/dav/")) {
		limit = st.ParallelDownloads
	}
	if r.Method == "PUT" && (strings.HasPrefix(p, "/api/uploads/") || strings.HasPrefix(p, "/dav/")) {
		limit = st.ParallelUploads
		key = "up:" + ip
	}
	if limit > 0 {
		a.transferMu.Lock()
		if a.transfers == nil {
			a.transfers = map[string]int{}
		}
		if a.transfers[key] >= limit {
			a.transferMu.Unlock()
			w.Header().Set("Retry-After", "2")
			_ = writeJSON(w, 429, map[string]string{"error": "parallel transfer limit reached"})
			return
		}
		a.transfers[key]++
		a.transferMu.Unlock()
		defer func() {
			a.transferMu.Lock()
			defer a.transferMu.Unlock()
			a.transfers[key]--
			if a.transfers[key] == 0 {
				delete(a.transfers, key)
			}
		}()
	}
	next.ServeHTTP(w, r)
}
func (a *App) handleVerify(w http.ResponseWriter, r *http.Request, u *User) error {
	if u.MFA != "verify" {
		return errf(400, "no pending verification")
	}
	var b struct{ Code string }
	if err := readJSON(w, r, &b); err != nil {
		return err
	}
	if a.accountRL.exceeded("verify:" + u.ID) {
		return errf(429, "try again later")
	}
	if err := a.checkSecondFactor(r, u.ID, b.Code); err != nil {
		a.failedIP(r)
		a.accountRL.allow("verify:" + u.ID)
		a.logEvent(r, Event{Owner: u.ID, Kind: "login_failed"})
		return err
	}
	c, _ := r.Cookie(sessionCookie)
	if _, err := a.db.Exec("UPDATE sessions SET pending=0 WHERE token_hash=?", hashToken(c.Value)); err != nil {
		return err
	}
	a.deviceLogin(r, u.ID)
	return writeJSON(w, 200, true)
}

const trustedCookie = "tossr_device"

func (a *App) trusted(r *http.Request, id string) bool {
	c, err := r.Cookie(trustedCookie)
	if err != nil {
		return false
	}
	var n int
	return a.db.QueryRow("SELECT 1 FROM trusted_devices WHERE hash=? AND user_id=? AND expires>?", hashToken(c.Value), id, now()).Scan(&n) == nil
}
func (a *App) deviceLogin(r *http.Request, id string) {
	if !a.trusted(r, id) {
		a.logEvent(r, Event{Owner: id, Kind: "new_device", Target: describeAgent(r.UserAgent())})
	}
}
func (a *App) handleTrust(w http.ResponseWriter, r *http.Request, u *User) error {
	if r.Method == "GET" {
		return writeJSON(w, 200, a.trusted(r, u.ID))
	}
	token := randToken(32)
	ttl := 90 * 24 * time.Hour
	if r.Method == "DELETE" {
		if _, err := a.db.Exec("DELETE FROM trusted_devices WHERE user_id=?", u.ID); err != nil {
			return err
		}
		ttl = -time.Hour
	} else if _, err := a.db.Exec("INSERT INTO trusted_devices VALUES(?,?,?)", hashToken(token), u.ID, time.Now().Add(ttl).Unix()); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: trustedCookie, Value: token, Path: "/", HttpOnly: true, Secure: a.isSecure(r), SameSite: http.SameSiteLaxMode, Expires: time.Now().Add(ttl)})
	a.logEvent(r, Event{Actor: u.ID, Kind: "device_trust_changed", Target: r.Method})
	return writeJSON(w, 200, true)
}
func (a *App) extraRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/me/verify", a.authedOpts(a.handleVerify, true))
	for _, method := range []string{"GET", "POST", "DELETE"} {
		m.HandleFunc(method+" /api/me/trust", a.authed(a.handleTrust))
	}
	a.keyRoutes(m)
	a.teamRoutes(m)
}
