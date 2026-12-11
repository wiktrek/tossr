package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Perms are per-user feature permissions. Admins implicitly have all of them.
type Perms struct {
	Upload bool `json:"upload"` // upload files into their own storage
	Drops  bool `json:"drops"`  // create / run drop links
	Share  bool `json:"share"`  // create public share links
}

// ServerSettings are editable by admins in the UI. Environment variables only
// provide the initial values; once saved from the UI the database wins.
type ServerSettings struct {
	Signup          bool   `json:"signup"`
	DefaultQuota    int64  `json:"default_quota"`
	MaxFileSize     int64  `json:"max_file_size"`
	DefaultPerms    Perms  `json:"default_perms"`
	ChunkSize       int64  `json:"chunk_size"`       // bytes per upload request, multiple of segSize
	ParallelUploads int    `json:"parallel_uploads"` // files uploaded at once by the browser
	SessionDays     int    `json:"session_days"`     // login lifetime
	BaseURL         string `json:"base_url"`         // public URL used in copied links
	ActivityDays    int    `json:"activity_days"`    // how long the activity log is kept
}

func (s *ServerSettings) normalize() error {
	if s.DefaultQuota < 0 || s.MaxFileSize < 0 {
		return errf(400, "sizes can't be negative")
	}
	if s.ChunkSize < 256<<10 || s.ChunkSize > 512<<20 {
		return errf(400, "chunk size must be between 256 KB and 512 MB")
	}
	s.ChunkSize = s.ChunkSize / segSize * segSize
	if s.ParallelUploads < 1 || s.ParallelUploads > 10 {
		return errf(400, "parallel uploads must be between 1 and 10")
	}
	if s.ActivityDays < 1 || s.ActivityDays > 3650 {
		return errf(400, "activity history must be kept between 1 and 3650 days")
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
		Signup:          a.cfg.AllowSignup,
		DefaultQuota:    a.cfg.DefaultQuota,
		MaxFileSize:     a.cfg.MaxFileSize,
		DefaultPerms:    Perms{Upload: true, Drops: true, Share: true},
		ChunkSize:       a.cfg.ChunkSize,
		ParallelUploads: 3,
		SessionDays:     30,
		BaseURL:         a.cfg.BaseURL,
		ActivityDays:    90,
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
	return nil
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
	b, _ := json.Marshal(s)
	if _, err := a.db.Exec(`INSERT INTO settings(key, value) VALUES('server', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(b)); err != nil {
		return err
	}
	a.store.mu.Lock()
	a.store.s = s
	a.store.mu.Unlock()
	a.logEvent(r, Event{Actor: me.ID, Kind: "settings_updated"})
	return writeJSON(w, 200, s)
}
