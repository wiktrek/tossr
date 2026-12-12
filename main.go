package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed web
var webFS embed.FS

var version = "dev"

type Config struct {
	Addr         string
	DataDir      string
	StorageDir   string // file contents; defaults to DataDir
	BaseURL      string
	AllowSignup  bool
	TrustProxy   bool
	ChunkSize    int64
	MaxFileSize  int64 // hard cap per file, 0 = unlimited
	DefaultQuota int64 // quota for newly created users, 0 = unlimited
	SecureCookie bool
	TLSCert      string
	TLSKey       string
	Domain       string // automatic HTTPS with Let's Encrypt
	HTTPAddr     string // with Domain: plain HTTP for certificate checks and redirects
	ACMEEmail    string
}

type App struct {
	cfg          Config
	db           *sql.DB
	stor         *storage
	thumbQueue   chan string
	secret       []byte
	masterKey    []byte
	keyInDataDir bool
	loginRL      *rateLimiter
	davLocks     davLocks
	publicRL     *rateLimiter
	webAssets    map[string]asset
	store        settingsStore
}

func loadConfig() Config {
	c := Config{
		Addr:         env("TOSSR_ADDR", ":8080"),
		DataDir:      env("TOSSR_DATA", "./data"),
		StorageDir:   env("TOSSR_STORAGE", ""),
		BaseURL:      strings.TrimRight(env("TOSSR_BASE_URL", ""), "/"),
		AllowSignup:  envBool("TOSSR_SIGNUP", false),
		TrustProxy:   envBool("TOSSR_TRUST_PROXY", false),
		SecureCookie: envBool("TOSSR_SECURE_COOKIE", false),
		TLSCert:      env("TOSSR_TLS_CERT", ""),
		TLSKey:       env("TOSSR_TLS_KEY", ""),
		Domain:       strings.ToLower(strings.TrimSpace(env("TOSSR_DOMAIN", ""))),
		ACMEEmail:    env("TOSSR_ACME_EMAIL", ""),
	}
	if c.Domain != "" {
		// one setting for a public server: HTTPS on 443, HTTP on 80 for redirects
		c.Domain = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(c.Domain, "https://"), "http://"), "/")
		c.Addr = env("TOSSR_ADDR", ":443")
		c.HTTPAddr = env("TOSSR_HTTP_ADDR", ":80")
		c.SecureCookie = true
		if c.BaseURL == "" {
			c.BaseURL = "https://" + c.Domain
		}
		if c.TLSCert != "" {
			log.Fatal("set either TOSSR_DOMAIN (automatic certificates) or TOSSR_TLS_CERT/TOSSR_TLS_KEY, not both")
		}
	}
	if c.StorageDir == "" {
		c.StorageDir = c.DataDir
	}
	var err error
	if c.ChunkSize, err = parseSize(env("TOSSR_CHUNK_SIZE", "8MB")); err != nil || c.ChunkSize < 256*1024 {
		log.Fatalf("invalid TOSSR_CHUNK_SIZE")
	}
	if c.MaxFileSize, err = parseSize(env("TOSSR_MAX_FILE_SIZE", "0")); err != nil {
		log.Fatalf("invalid TOSSR_MAX_FILE_SIZE: %v", err)
	}
	if c.DefaultQuota, err = parseSize(env("TOSSR_DEFAULT_QUOTA", "0")); err != nil {
		log.Fatalf("invalid TOSSR_DEFAULT_QUOTA: %v", err)
	}
	return c
}

func newApp(cfg Config) (*App, error) {
	a := &App{
		cfg:      cfg,
		loginRL:  newRateLimiter(10, 10*time.Minute),
		publicRL: newRateLimiter(60, 10*time.Minute),
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, err
	}
	if isNetworkFS(fsType(cfg.DataDir)) {
		log.Printf("warning: %s is on a network filesystem; SQLite can corrupt there. "+
			"Keep TOSSR_DATA on local disk and put files on the share with TOSSR_STORAGE", cfg.DataDir)
	}
	db, err := openDB(filepath.Join(cfg.DataDir, "tossr.db"))
	if err != nil {
		return nil, err
	}
	a.db = db
	if a.masterKey, a.keyInDataDir, err = loadMasterKey(filepath.Join(cfg.DataDir, "master.key")); err != nil {
		return nil, err
	}
	if a.secret, err = loadSecret(filepath.Join(cfg.DataDir, "secret.key")); err != nil {
		return nil, err
	}
	if err := a.loadSettings(); err != nil {
		return nil, err
	}
	if err := a.ensureRoles(); err != nil {
		return nil, err
	}
	if err := a.loadAssets(); err != nil {
		return nil, err
	}
	return a, nil
}

func loadSecret(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err == nil && len(b) >= 32 {
		return b, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	b = make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, os.WriteFile(path, b, 0o600)
}

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] != "serve" {
		os.Exit(runCLI(args))
	}
	cfg := loadConfig()
	a, err := newApp(cfg)
	if err != nil {
		log.Fatal(err)
	}
	if a.stor, err = a.openStorage(cfg.StorageDir); err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           a.routes(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go a.janitor(ctx)
	go a.stor.monitor(ctx)
	a.thumbQueue = make(chan string, 1000)
	go a.thumbWorker()
	go func() {
		where := cfg.DataDir
		if cfg.StorageDir != cfg.DataDir {
			where += ", files: " + cfg.StorageDir
			if isNetworkFS(a.stor.fs) {
				where += " (" + a.stor.fs + ")"
			}
		}
		log.Printf("tossr %s listening on %s (data: %s)", version, cfg.Addr, where)
		a.logSecurityChecks()
		if n, _ := a.userCount(); n == 0 {
			log.Printf("no accounts yet: open %s to create the admin account", a.firstRunURL())
		}
		var err error
		if cfg.Domain != "" {
			err = a.serveAutoTLS(srv)
		} else if cfg.TLSCert != "" && cfg.TLSKey != "" {
			srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
			err = srv.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey)
		} else {
			err = srv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	log.Println("shutting down…")
	sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	_ = a.db.Close()
}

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
		fmt.Println(newKeyText())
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
				q = formatSize(quota)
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
