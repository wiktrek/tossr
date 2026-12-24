package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"tossr/internal/encryption"
)

// ServerSettings are editable by admins in the UI. Environment variables only
// provide the initial values; once saved from the UI the database wins.
type ServerSettings struct {
	IdleMinutes       int    `json:"idle_minutes"`
	RequireMFA        bool   `json:"require_mfa"`
	ParallelDownloads int    `json:"parallel_downloads"`
	UploadHours       int    `json:"upload_hours"`
	IPAllow           string `json:"ip_allow"`
	IPBlock           string `json:"ip_block"`
	CountryAllow      string `json:"country_allow"`
	CountryBlock      string `json:"country_block"`
	AppName           string `json:"app_name"` // shown in the interface, page titles and notifications
	Signup            bool   `json:"signup"`
	DefaultQuota      int64  `json:"default_quota"`
	MaxFileSize       int64  `json:"max_file_size"`
	DefaultRole       string `json:"default_role"`     // role id for new accounts
	ChunkSize         int64  `json:"chunk_size"`       // bytes per upload request, multiple of encryption.SegSize
	ParallelUploads   int    `json:"parallel_uploads"` // files uploaded at once by the browser
	SessionDays       int    `json:"session_days"`     // login lifetime
	BaseURL           string `json:"base_url"`         // public URL used in copied links
	ActivityKeep      int    `json:"activity_keep"`    // how long the activity log is kept, in ActivityUnit
	ActivityUnit      string `json:"activity_unit"`    // day, month or year

	// ActivityDays is the old retention setting, only read to migrate saved settings.
	ActivityDays int `json:"activity_days,omitempty"`
}

// activityLimits caps the activity history at about ten years in every unit.
var activityLimits = map[string]int{"day": 3650, "month": 120, "year": 10}

// activityCutoff is the unix time before which activity events are deleted.
func (s ServerSettings) activityCutoff(t time.Time) int64 {
	switch s.ActivityUnit {
	case "year":
		return t.AddDate(-s.ActivityKeep, 0, 0).Unix()
	case "month":
		return t.AddDate(0, -s.ActivityKeep, 0).Unix()
	}
	return t.AddDate(0, 0, -s.ActivityKeep).Unix()
}

const defaultAppName = "tossr"

func (s *ServerSettings) normalize() error {
	s.AppName = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s.AppName)), " ")
	if s.AppName == "" {
		s.AppName = defaultAppName
	}
	if utf8.RuneCountInString(s.AppName) > 40 {
		return errf(400, "the app name can be at most 40 characters")
	}
	if s.DefaultQuota < 0 || s.MaxFileSize < 0 {
		return errf(400, "sizes can't be negative")
	}
	if s.ChunkSize < 256<<10 || s.ChunkSize > 512<<20 {
		return errf(400, "chunk size must be between 256 KB and 512 MB")
	}
	s.ChunkSize = s.ChunkSize / encryption.SegSize * encryption.SegSize
	if s.ParallelUploads < 1 || s.ParallelUploads > 10 {
		return errf(400, "parallel uploads must be between 1 and 10")
	}
	if s.ActivityUnit == "" { // settings saved before units existed
		s.ActivityUnit, s.ActivityKeep = "day", s.ActivityDays
		if s.ActivityKeep == 0 {
			s.ActivityKeep = 90
		}
	}
	s.ActivityDays = 0
	limit, ok := activityLimits[s.ActivityUnit]
	if !ok {
		return errf(400, "activity history must be kept in days, months or years")
	}
	if s.ActivityKeep < 1 || s.ActivityKeep > limit {
		return errf(400, "activity history must be kept between 1 and %d %ss", limit, s.ActivityUnit)
	}
	if s.ParallelDownloads == 0 {
		s.ParallelDownloads = 8
	}
	if s.UploadHours == 0 {
		s.UploadHours = 168
	}
	if s.IdleMinutes < 0 || s.IdleMinutes > 525600 || s.ParallelDownloads < 1 || s.ParallelDownloads > 100 || s.UploadHours < 1 || s.UploadHours > 2160 {
		return errf(400, "invalid idle or transfer limits")
	}
	if err := s.checkLists(); err != nil {
		return err
	}
	if s.SessionDays < 1 || s.SessionDays > 365 {
		return errf(400, "session length must be between 1 and 365 days")
	}
	s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	if s.BaseURL != "" {
		u, err := url.Parse(s.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errf(400, "public URL must look like https://files.example.com")
		}
	}
	return nil
}

type settingsStore struct {
	mu sync.RWMutex
	s  ServerSettings
}

func (a *App) settings() ServerSettings {
	a.store.mu.RLock()
	defer a.store.mu.RUnlock()
	return a.store.s
}

func (a *App) loadSettings() error {
	s := ServerSettings{
		AppName:         a.cfg.AppName,
		Signup:          a.cfg.AllowSignup,
		DefaultQuota:    a.cfg.DefaultQuota,
		MaxFileSize:     a.cfg.MaxFileSize,
		ChunkSize:       a.cfg.ChunkSize,
		ParallelUploads: 3,
		SessionDays:     30,
		BaseURL:         a.cfg.BaseURL,
		// activity retention defaults (90 days) are filled in by normalize
	}
	var raw string
	err := a.db.QueryRow(`SELECT value FROM settings WHERE key='server'`).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			return err
		}
	}
	if err := s.normalize(); err != nil {
		return err
	}
	a.store.mu.Lock()
	a.store.s = s
	a.store.mu.Unlock()
	return a.renderIndex()
}

func (a *App) handleGetSettings(w http.ResponseWriter, r *http.Request, _ *User) error {
	return writeJSON(w, 200, a.settings())
}

func (a *App) handlePutSettings(w http.ResponseWriter, r *http.Request, me *User) error {
	var s ServerSettings
	if err := readJSON(w, r, &s); err != nil {
		return err
	}
	if err := s.normalize(); err != nil {
		return err
	}
	if !a.networkAllowed(r, s) {
		return errf(400, "these rules would block your current connection")
	}
	if s.RequireMFA && !me.TOTPEnabled {
		return errf(400, "set up two-factor sign-in first")
	}
	if s.DefaultRole != "" {
		if _, err := getRole(a.db, s.DefaultRole); err != nil {
			return errf(400, "the default role doesn't exist")
		}
	}
	b, _ := json.Marshal(s)
	if _, err := a.db.Exec(`INSERT INTO settings(key, value) VALUES('server', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(b)); err != nil {
		return err
	}
	a.store.mu.Lock()
	a.store.s = s
	a.store.mu.Unlock()
	if err := a.renderIndex(); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: me.ID, Kind: "settings_updated"})
	return writeJSON(w, 200, s)
}
