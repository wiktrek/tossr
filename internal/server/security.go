package server

// Security checks shown to admins (Administration → Security) and logged at
// startup. Each one explains the risk in plain words and how to fix it.

import (
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type secCheck struct {
	ID     string `json:"id"`
	Level  string `json:"level"` // "warn" or "info"
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// securityChecks returns current problems. r (may be nil) is used for the
// checks that depend on how the admin is connected.
func (a *App) securityChecks(r *http.Request) []secCheck {
	var out []secCheck
	add := func(id, level, title, detail string) {
		out = append(out, secCheck{id, level, title, detail})
	}

	if a.keyInDataDir {
		add("key", "warn", "The encryption key is stored next to your files",
			"Anyone who gets a copy of the data folder can decrypt everything. Generate a key with `tossr key`, pass it as TOSSR_ENCRYPTION_KEY or TOSSR_ENCRYPTION_KEY_FILE, and keep a copy somewhere safe. If you keep using master.key, back it up separately from the data.")
	}
	if r != nil && !a.isSecure(r) && !isLocalHost(r.Host) {
		add("https", "warn", "Connections aren't encrypted",
			"This page was loaded over plain HTTP, so passwords and files can be read on the way. Set TOSSR_DOMAIN for automatic HTTPS, or put tossr behind a reverse proxy that handles HTTPS.")
	}
	if r != nil {
		forwarded := r.Header.Get("X-Forwarded-For") != ""
		if !a.cfg.TrustProxy && forwarded {
			add("proxy-off", "warn", "tossr is behind a proxy, but TOSSR_TRUST_PROXY is off",
				"All visitors appear to come from the proxy's address, so sign-in limits apply to everyone at once and the activity log can't tell people apart. Set TOSSR_TRUST_PROXY=true.")
		}
		if a.cfg.TrustProxy && !forwarded && !isLoopback(r.RemoteAddr) {
			add("proxy-on", "warn", "TOSSR_TRUST_PROXY is on, but this request didn't come through a proxy",
				"If tossr can be reached without the proxy, people can fake their address and get around sign-in limits. Make tossr's port reachable only from the proxy, or turn the option off.")
		}
	}
	st := a.settings()
	if st.Signup {
		level, detail := "info", "New accounts get the default role and quota from Server settings."
		if st.DefaultQuota == 0 {
			level, detail = "warn", "New accounts have no storage limit, so a stranger could fill your disk. Set a default quota in Server settings, or turn sign-up off."
		}
		add("signup", level, "Anyone can create an account", detail)
	}

	var n int
	if a.db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_admin=1 AND disabled=0 AND totp_secret=''`).Scan(&n) == nil && n > 0 {
		add("admin-2fa", "warn", plural(n, "administrator")+" without two-factor sign-in",
			"An admin account can read every file. Turn on two-factor sign-in under Settings → Two-factor sign-in.")
	}
	if a.db.QueryRow(`SELECT COUNT(*) FROM drops WHERE active=1 AND password_hash='' AND max_total_size=0 AND expires_at=0`).Scan(&n) == nil && n > 0 {
		add("open-drops", "info", plural(n, "drop")+verb(n, " accepts", " accept")+" unlimited uploads from anyone",
			"Anyone who finds the link can keep sending files until the owner's quota is full. Consider a size limit, closing date or password.")
	}
	if a.db.QueryRow(`SELECT COUNT(*) FROM shares WHERE allow_upload=1 AND expires_at=0 AND password_hash=''`).Scan(&n) == nil && n > 0 {
		add("open-upload-links", "info", plural(n, "share link")+verb(n, " accepts", " accept")+" uploads with no password or expiry",
			"Anyone with these links can add files indefinitely. Consider removing them when no longer needed.")
	}
	a.backups.mu.Lock()
	bst := a.backups.st
	a.backups.mu.Unlock()
	if bst.Last != nil && bst.Last.Error != "" && !bst.running {
		add("backup-failed", "warn", "The last backup failed", bst.Last.Error+". See Administration → Backups.")
	} else if bst.settings.Schedule == "off" {
		add("backup-off", "info", "Automatic backups are off",
			"Turn them on under Administration → Backups, or run `tossr backup` from a cron job.")
	}
	if loose := looseFiles(a.cfg.DataDir); len(loose) > 0 {
		add("perms", "warn", "Data files can be read by other users on this computer",
			"Run: chmod 700 "+a.cfg.DataDir+" && chmod 600 "+strings.Join(loose, " "))
	}
	return out
}

// looseFiles lists sensitive files (or the data folder) that other local users can read.
func looseFiles(dir string) []string {
	var out []string
	if fi, err := os.Stat(dir); err == nil && fi.Mode().Perm()&0o007 != 0 {
		for _, name := range []string{"master.key", "secret.key", "tossr.db"} {
			p := filepath.Join(dir, name)
			if fi, err := os.Stat(p); err == nil && fi.Mode().Perm()&0o004 != 0 {
				out = append(out, p)
			}
		}
	}
	return out
}

func (a *App) logSecurityChecks() {
	for _, c := range a.securityChecks(nil) {
		if c.Level == "warn" {
			log.Printf("security: %s. %s", c.Title, c.Detail)
		}
	}
}

func (a *App) handleSecurity(w http.ResponseWriter, r *http.Request, u *User) error {
	return writeJSON(w, 200, a.securityChecks(r))
}

func isLocalHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

func isLoopback(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

func verb(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
