package server

import (
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"tossr/internal/encryption"
	"tossr/internal/size"
)

func runCLI(args []string) int {
	usage := func() int {
		fmt.Fprint(os.Stderr, `tossr — self-hosted file storage & drop links

Usage:
  tossr [serve]                     start the server
  tossr user list                   list users
  tossr user add <name> [--admin]   create a user (prints a generated password)
  tossr user passwd <name>          reset a user's password (prints a temporary one)
  tossr user admin <name> on|off    grant / revoke admin
  tossr user role <name> <role>     assign a role (see: tossr user roles)
  tossr user roles                  list roles
  tossr user 2fa-off <name>         turn off two-factor sign-in (lost phone)
  tossr user enable|disable <name>  unlock / lock an account
  tossr backup <file.db>            consistent database snapshot, safe while running
  tossr backup --full <file.tar|->  database snapshot plus stored (encrypted) files
  tossr verify [--quick]            check every file decrypts; --quick only checks presence and size
  tossr key                         print a new encryption key for TOSSR_ENCRYPTION_KEY
  tossr healthcheck                 exit 0 if the server answers (for Docker)
  tossr version

Configuration is done with environment variables, see README.md.
`)
		return 2
	}
	if args[0] == "version" {
		fmt.Println(version)
		return 0
	}
	if args[0] == "key" {
		fmt.Println(encryption.NewKeyText())
		return 0
	}
	if args[0] == "healthcheck" {
		return healthcheck()
	}
	if args[0] == "backup" || args[0] == "verify" {
		cfg := loadConfig()
		a, err := newApp(cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer a.db.Close()
		if a.stor, err = a.openStorage(cfg.StorageDir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if args[0] == "backup" {
			if err := a.runBackup(args[1:]); err != nil {
				fmt.Fprintln(os.Stderr, "backup failed:", err)
				return 1
			}
			return 0
		}
		ok, err := a.runVerify(args[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, "verify failed:", err)
			return 1
		}
		if !ok {
			return 1
		}
		return 0
	}
	if args[0] != "user" || len(args) < 2 {
		return usage()
	}
	a, err := newApp(loadConfig())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer a.db.Close()
	fail := func(err error) int { fmt.Fprintln(os.Stderr, "error:", err); return 1 }
	switch args[1] {
	case "list":
		rows, err := a.db.Query(`SELECT u.username, u.is_admin, u.quota_bytes, u.disabled, COALESCE(r.name,'') FROM ` + userJoin + ` ORDER BY u.created_at`)
		if err != nil {
			return fail(err)
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			var admin bool
			var quota int64
			var disabled bool
			var role string
			_ = rows.Scan(&name, &admin, &quota, &disabled, &role)
			if admin {
				role = "admin"
			}
			q := "unlimited"
			if quota > 0 {
				q = size.Format(quota)
			}
			state := ""
			if disabled {
				state = " (disabled)"
			}
			fmt.Printf("%-24s %-16s quota=%s%s\n", name, role, q, state)
		}
		return 0
	case "add":
		if len(args) < 3 {
			return usage()
		}
		admin := len(args) > 3 && args[3] == "--admin"
		pw := randToken(12)
		st := a.settings()
		if _, err := a.createUser(NewUser{Username: args[2], Password: pw, IsAdmin: admin, Quota: st.DefaultQuota, MustChangePassword: true}); err != nil {
			return fail(err)
		}
		fmt.Printf("created %s\ntemporary password: %s (must be changed at first login)\n", args[2], pw)
		return 0
	case "passwd":
		if len(args) < 3 {
			return usage()
		}
		pw := randToken(12)
		hash, _ := hashPassword(pw)
		res, err := a.db.Exec(`UPDATE users SET password_hash=?, must_change_password=1, disabled=0 WHERE username=?`, hash, args[2])
		if err != nil {
			return fail(err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fail(errors.New("no such user"))
		}
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE user_id=(SELECT id FROM users WHERE username=?)`, args[2])
		fmt.Printf("temporary password for %s: %s (must be changed at next login; account re-enabled)\n", args[2], pw)
		return 0
	case "enable", "disable":
		if len(args) < 3 {
			return usage()
		}
		res, err := a.db.Exec(`UPDATE users SET disabled=? WHERE username=?`, args[1] == "disable", args[2])
		if err != nil {
			return fail(err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fail(errors.New("no such user"))
		}
		if args[1] == "disable" {
			_, _ = a.db.Exec(`DELETE FROM sessions WHERE user_id=(SELECT id FROM users WHERE username=?)`, args[2])
		}
		fmt.Println("ok")
		return 0
	case "role":
		if len(args) < 4 {
			return usage()
		}
		role, err := roleByName(a.db, args[3])
		if err != nil {
			return fail(err)
		}
		res, err := a.db.Exec(`UPDATE users SET role_id=? WHERE username=?`, role.ID, args[2])
		if err != nil {
			return fail(err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fail(errors.New("no such user"))
		}
		fmt.Println("ok")
		return 0
	case "2fa-off":
		if len(args) < 3 {
			return usage()
		}
		id, err := userIDByName(a.db, args[2])
		if err != nil {
			return fail(err)
		}
		if err := clearTOTP(a.db, id); err != nil {
			return fail(err)
		}
		fmt.Println("two-factor sign-in turned off for", args[2])
		return 0
	case "roles":
		roles, err := listRoles(a.db)
		if err != nil {
			return fail(err)
		}
		for _, r := range roles {
			b, _ := json.Marshal(r.Perms)
			fmt.Printf("%-24s users=%-4d %s\n", r.Name, r.Users, b)
		}
		return 0
	case "admin":
		if len(args) < 4 {
			return usage()
		}
		res, err := a.db.Exec(`UPDATE users SET is_admin=? WHERE username=?`, args[3] == "on", args[2])
		if err != nil {
			return fail(err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fail(errors.New("no such user"))
		}
		fmt.Println("ok")
		return 0
	}
	return usage()
}

// healthcheck pings the local server; used by Docker's HEALTHCHECK (distroless has no curl).
func healthcheck() int {
	addr := env("TOSSR_ADDR", ":8080")
	if env("TOSSR_DOMAIN", "") != "" {
		addr = env("TOSSR_HTTP_ADDR", ":80") // the HTTP side answers /healthz too
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	} else if host, port, err := net.SplitHostPort(addr); err == nil && (host == "0.0.0.0" || host == "::" || host == "") {
		addr = net.JoinHostPort("127.0.0.1", port)
	}
	scheme := "http"
	c := http.Client{Timeout: 3 * time.Second}
	if env("TOSSR_TLS_CERT", "") != "" && env("TOSSR_DOMAIN", "") == "" {
		scheme = "https" // local self-check only; the certificate is for the public name
		c.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	}
	res, err := c.Get(scheme + "://" + addr + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		return 1
	}
	return 0
}

func userIDByName(q querier, name string) (string, error) {
	var id string
	err := q.QueryRow(`SELECT id FROM users WHERE username=?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("no such user")
	}
	return id, err
}
