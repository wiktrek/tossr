package server

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	tversion "tossr/internal/version"

	"tossr/internal/database"
	"tossr/internal/encryption"
	"tossr/internal/size"
	"tossr/internal/sysinfo"
	"tossr/internal/webhook"
)

// version is set by Main from the build (see Makefile).
var version = tversion.Version

type Config struct {
	Addr         string
	DataDir      string
	StorageDir   string // file contents; defaults to DataDir
	BackupDir    string // backups made by the server; defaults to DataDir/backups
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
	AppName      string // initial interface name; admins can change it later
	WebhookLAN   bool   // let drop webhooks reach loopback and private addresses
}

type App struct {
	bandwidth     shareRates
	transferMu    sync.Mutex
	transfers     map[string]int
	notifyLimit   chan struct{}
	cfg           Config
	db            *sql.DB
	stor          *storage
	thumbQueue    chan string
	secret        []byte
	masterKey     encryption.Key
	keyInDataDir  bool
	loginRL       *rateLimiter // sign-in attempts per address
	accountRL     *rateLimiter // failed sign-ins per account, from any address
	webhookClient *http.Client
	ssoClient     *http.Client
	ssoCfg        atomic.Pointer[SSOSettings]
	oidcCache     oidcCache
	davLocks      davLocks
	publicRL      *rateLimiter
	webAssets     map[string]asset
	indexPage     atomic.Pointer[asset] // index.html with the configured app name
	setupMu       sync.Mutex
	store         settingsStore
	backups       backupState
}

func loadConfig() Config {
	c := Config{
		Addr:         env("TOSSR_ADDR", ":8080"),
		DataDir:      env("TOSSR_DATA", "./data"),
		StorageDir:   env("TOSSR_STORAGE", ""),
		BackupDir:    env("TOSSR_BACKUP_DIR", ""),
		BaseURL:      strings.TrimRight(env("TOSSR_BASE_URL", ""), "/"),
		AllowSignup:  envBool("TOSSR_SIGNUP", false),
		TrustProxy:   envBool("TOSSR_TRUST_PROXY", false),
		SecureCookie: envBool("TOSSR_SECURE_COOKIE", false),
		TLSCert:      env("TOSSR_TLS_CERT", ""),
		TLSKey:       env("TOSSR_TLS_KEY", ""),
		Domain:       strings.ToLower(strings.TrimSpace(env("TOSSR_DOMAIN", ""))),
		ACMEEmail:    env("TOSSR_ACME_EMAIL", ""),
		AppName:      env("TOSSR_APP_NAME", defaultAppName),
		WebhookLAN:   envBool("TOSSR_WEBHOOK_ALLOW_PRIVATE", false),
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
	if c.BackupDir == "" {
		c.BackupDir = filepath.Join(c.DataDir, "backups")
	}
	var err error
	if c.ChunkSize, err = size.Parse(env("TOSSR_CHUNK_SIZE", "8MB")); err != nil || c.ChunkSize < 256*1024 {
		log.Fatalf("invalid TOSSR_CHUNK_SIZE")
	}
	if c.MaxFileSize, err = size.Parse(env("TOSSR_MAX_FILE_SIZE", "0")); err != nil {
		log.Fatalf("invalid TOSSR_MAX_FILE_SIZE: %v", err)
	}
	if c.DefaultQuota, err = size.Parse(env("TOSSR_DEFAULT_QUOTA", "0")); err != nil {
		log.Fatalf("invalid TOSSR_DEFAULT_QUOTA: %v", err)
	}
	return c
}

func newApp(cfg Config) (*App, error) {
	a := &App{
		cfg:           cfg,
		notifyLimit:   make(chan struct{}, 8),
		loginRL:       newRateLimiter(10, 10*time.Minute),
		accountRL:     newRateLimiter(30, 15*time.Minute),
		webhookClient: webhook.NewClient(cfg.WebhookLAN),
		ssoClient:     &http.Client{Timeout: 15 * time.Second},
		publicRL:      newRateLimiter(60, 10*time.Minute),
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, err
	}
	if sysinfo.IsNetworkFS(sysinfo.FSType(cfg.DataDir)) {
		log.Printf("warning: %s is on a network filesystem; SQLite can corrupt there. "+
			"Keep TOSSR_DATA on local disk and put files on the share with TOSSR_STORAGE", cfg.DataDir)
	}
	db, err := database.Open(filepath.Join(cfg.DataDir, "tossr.db"))
	if err != nil {
		return nil, err
	}
	a.db = db
	if a.masterKey, a.keyInDataDir, err = encryption.LoadMasterKey(filepath.Join(cfg.DataDir, "master.key")); err != nil {
		return nil, err
	}
	if a.secret, err = loadSecret(filepath.Join(cfg.DataDir, "secret.key")); err != nil {
		return nil, err
	}
	if err := a.loadAssets(); err != nil {
		return nil, err
	}
	if err := a.loadSettings(); err != nil {
		return nil, err
	}
	if err := a.loadSSO(); err != nil {
		return nil, err
	}
	if err := a.loadBackupState(); err != nil {
		return nil, err
	}
	if err := a.ensureRoles(); err != nil {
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

// Main runs the tossr command with the given arguments and returns its exit code.
func Main(buildVersion string, args []string) int {
	if buildVersion != "" {
		version = buildVersion
	}
	if len(args) > 0 && args[0] != "serve" {
		return runCLI(args)
	}
	serve()
	return 0
}

// serve runs the web server until SIGINT or SIGTERM.
func serve() {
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
	go a.backupScheduler(ctx)
	a.thumbQueue = make(chan string, 1000)
	go a.thumbWorker()
	go func() {
		where := cfg.DataDir
		if cfg.StorageDir != cfg.DataDir {
			where += ", files: " + cfg.StorageDir
			if sysinfo.IsNetworkFS(a.stor.fs) {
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
