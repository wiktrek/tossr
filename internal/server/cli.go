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

// needs says how much of the app a command must open before it runs.
type needs int

const (
	needNothing needs = iota
	needDB
	needStorage
)

var (
	errUsage      = errors.New("usage")
	errSilentFail = errors.New("failed") // exit 1; the command already reported why
)

type command struct {
	name  string // e.g. "user add"
	args  string // shown in help
	help  string
	nargs int // minimum positional arguments after the name
	needs needs
	run   func(a *App, args []string) error
}

var commands = []command{
	{name: "serve", help: "start the server"},
	{name: "user list", help: "list users", needs: needDB, run: cmdUserList},
	{name: "user add", args: "<name> [--admin]", help: "create a user (prints a generated password)", nargs: 1, needs: needDB, run: cmdUserAdd},
	{name: "user passwd", args: "<name>", help: "reset a user's password (prints a temporary one)", nargs: 1, needs: needDB, run: cmdUserPasswd},
	{name: "user admin", args: "<name> on|off", help: "grant / revoke admin", nargs: 2, needs: needDB, run: cmdUserAdmin},
	{name: "user role", args: "<name> <role>", help: "assign a role (see: tossr user roles)", nargs: 2, needs: needDB, run: cmdUserRole},
	{name: "user roles", help: "list roles", needs: needDB, run: cmdUserRoles},
	{name: "user 2fa-off", args: "<name>", help: "turn off two-factor sign-in (lost phone)", nargs: 1, needs: needDB, run: cmdUser2FAOff},
	{name: "user enable", args: "<name>", help: "unlock an account", nargs: 1, needs: needDB, run: cmdUserEnable(true)},
	{name: "user disable", args: "<name>", help: "lock an account", nargs: 1, needs: needDB, run: cmdUserEnable(false)},
	{name: "backup", args: "<file.db>", help: "consistent database snapshot, safe while running", nargs: 1, needs: needStorage, run: cmdBackup},
	{name: "backup --full", args: "<file.tar|->", help: "database snapshot plus stored (encrypted) files"},
	{name: "verify", args: "[--quick]", help: "check every file decrypts; --quick only checks presence and size", needs: needStorage, run: cmdVerify},
	{name: "key", help: "print a new encryption key for TOSSR_ENCRYPTION_KEY", run: func(*App, []string) error {
		fmt.Println(encryption.NewKeyText())
		return nil
	}},
	{name: "healthcheck", help: "exit 0 if the server answers (for Docker)", run: func(*App, []string) error { return healthcheck() }},
	{name: "version", help: "print the version", run: func(*App, []string) error {
		fmt.Println(version)
		return nil
	}},
}

// findCommand picks the longest command name that prefixes args.
func findCommand(args []string) (*command, []string) {
	var best *command
	var rest []string
	for i := range commands {
		c := &commands[i]
		words := strings.Fields(c.name)
		if c.run == nil || len(words) > len(args) || strings.Join(args[:len(words)], " ") != c.name {
			continue
		}
		if best == nil || len(words) > len(strings.Fields(best.name)) {
			best, rest = c, args[len(words):]
		}
	}
	return best, rest
}

func usage() int {
	var b strings.Builder
	b.WriteString("tossr — self-hosted file storage & drop links\n\nUsage:\n")
	for _, c := range commands {
		fmt.Fprintf(&b, "  %-33s %s\n", strings.TrimSpace("tossr "+c.name+" "+c.args), c.help)
	}
	b.WriteString("\nConfiguration is done with environment variables, see README.md.\n")
	fmt.Fprint(os.Stderr, b.String())
	return 2
}

func runCLI(args []string) int {
	c, rest := findCommand(args)
	if c == nil || len(rest) < c.nargs {
		return usage()
	}
	a, err := openForCLI(c.needs)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if a != nil {
		defer a.db.Close()
	}
	switch err := c.run(a, rest); {
	case errors.Is(err, errUsage):
		return usage()
	case errors.Is(err, errSilentFail):
		return 1
	case err != nil:
		fmt.Fprintf(os.Stderr, "%s: %v\n", c.name, err)
		return 1
	}
	return 0
}

func openForCLI(n needs) (*App, error) {
	if n == needNothing {
		return nil, nil
	}
	cfg := loadConfig()
	a, err := newApp(cfg)
	if err != nil {
		return nil, err
	}
	if n == needStorage {
		if a.stor, err = a.openStorage(cfg.StorageDir); err != nil {
			a.db.Close()
			return nil, err
		}
	}
	return a, nil
}

// ---------- commands ----------

func cmdBackup(a *App, args []string) error { return a.runBackup(args) }

func cmdVerify(a *App, args []string) error {
	ok, err := a.runVerify(args)
	if err == nil && !ok {
		return errSilentFail
	}
	return err
}

func cmdUserList(a *App, _ []string) error {
	rows, err := a.db.Query(`SELECT u.username, u.is_admin, u.quota_bytes, u.disabled, COALESCE(r.name,'') FROM ` + userJoin + ` ORDER BY u.created_at`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name, role string
		var admin, disabled bool
		var quota int64
		if err := rows.Scan(&name, &admin, &quota, &disabled, &role); err != nil {
			return err
		}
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
	return rows.Err()
}

func cmdUserAdd(a *App, args []string) error {
	pw := randToken(12)
	admin := len(args) > 1 && args[1] == "--admin"
	_, err := a.createUser(NewUser{Username: args[0], Password: pw, IsAdmin: admin, Quota: a.settings().DefaultQuota, MustChangePassword: true})
	if err != nil {
		return err
	}
	fmt.Printf("created %s\ntemporary password: %s (must be changed at first login)\n", args[0], pw)
	return nil
}

func cmdUserPasswd(a *App, args []string) error {
	pw := randToken(12)
	hash, err := hashPassword(pw)
	if err != nil {
		return err
	}
	if err := updateUser(a.db, args[0], `password_hash=?, must_change_password=1, disabled=0`, hash); err != nil {
		return err
	}
	if err := endSessions(a.db, args[0]); err != nil {
		return err
	}
	fmt.Printf("temporary password for %s: %s (must be changed at next login; account re-enabled)\n", args[0], pw)
	return nil
}

func cmdUserEnable(enable bool) func(*App, []string) error {
	return func(a *App, args []string) error {
		if err := updateUser(a.db, args[0], `disabled=?`, !enable); err != nil {
			return err
		}
		if !enable {
			if err := endSessions(a.db, args[0]); err != nil {
				return err
			}
		}
		fmt.Println("ok")
		return nil
	}
}

func cmdUserAdmin(a *App, args []string) error {
	var on bool
	switch args[1] {
	case "on":
		on = true
	case "off":
	default:
		return errUsage
	}
	if err := updateUser(a.db, args[0], `is_admin=?`, on); err != nil {
		return err
	}
	fmt.Println("ok")
	return nil
}

func cmdUserRole(a *App, args []string) error {
	role, err := roleByName(a.db, args[1])
	if err != nil {
		return err
	}
	if err := updateUser(a.db, args[0], `role_id=?`, role.ID); err != nil {
		return err
	}
	fmt.Println("ok")
	return nil
}

func cmdUserRoles(a *App, _ []string) error {
	roles, err := listRoles(a.db)
	if err != nil {
		return err
	}
	for _, r := range roles {
		b, _ := json.Marshal(r.Perms)
		fmt.Printf("%-24s users=%-4d %s\n", r.Name, r.Users, b)
	}
	return nil
}

func cmdUser2FAOff(a *App, args []string) error {
	id, err := userIDByName(a.db, args[0])
	if err != nil {
		return err
	}
	if err := clearTOTP(a.db, id); err != nil {
		return err
	}
	fmt.Println("two-factor sign-in turned off for", args[0])
	return nil
}

// updateUser sets columns on a user found by name. set is a constant SQL
// fragment from the caller; values always go in as parameters.
func updateUser(q querier, username, set string, args ...any) error {
	res, err := q.Exec(`UPDATE users SET `+set+` WHERE username=?`, append(args, username)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("no such user")
	}
	return nil
}

func endSessions(q querier, username string) error {
	_, err := q.Exec(`DELETE FROM sessions WHERE user_id=(SELECT id FROM users WHERE username=?)`, username)
	return err
}

func userIDByName(q querier, name string) (string, error) {
	var id string
	err := q.QueryRow(`SELECT id FROM users WHERE username=?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("no such user")
	}
	return id, err
}

// healthcheck pings the local server; used by Docker's HEALTHCHECK (distroless has no curl).
func healthcheck() error {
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
		return err
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	return nil
}
