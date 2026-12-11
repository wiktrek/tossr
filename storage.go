package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// File contents live under a storage root, which can be on a different
// filesystem than the database (typically an NFS or SMB share on a NAS).
// The database must stay on local disk: SQLite locking is unreliable over
// network filesystems.
//
// The root holds a marker file with an ID that is also recorded in the
// database. It catches two failure modes that would otherwise lose data
// silently: starting while the share is not mounted (we'd write into the
// empty mountpoint) and pointing the server at another instance's storage.

const (
	storageMarker = ".tossr-storage"
	probeInterval = 10 * time.Second
	probeTimeout  = 5 * time.Second
)

type storage struct {
	root      string
	id        string
	fs        string // filesystem type, e.g. "nfs"; empty if unknown
	available atomic.Bool
}

func (s *storage) filesDir() string { return filepath.Join(s.root, "files") }
func (s *storage) tmpDir() string   { return filepath.Join(s.root, "tmp") }
func (s *storage) marker() string   { return filepath.Join(s.root, storageMarker) }

// openStorage checks the storage root against the database and prepares it.
func (a *App) openStorage(root string) (*storage, error) {
	s := &storage{root: root}
	var known string
	err := a.db.QueryRow(`SELECT value FROM settings WHERE key='storage_id'`).Scan(&known)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	b, err := os.ReadFile(s.marker())
	switch {
	case err == nil:
		s.id = strings.TrimSpace(string(b))
		if known != "" && s.id != known {
			return nil, fmt.Errorf("storage %s belongs to another tossr instance (id %s, this database expects %s)", root, s.id, known)
		}
	case errors.Is(err, os.ErrNotExist):
		if known != "" {
			return nil, fmt.Errorf("storage %s has no %s file. If it is a network share, check that it is mounted. "+
				"If you moved the storage, copy the whole directory including %s", root, storageMarker, storageMarker)
		}
		// First start with this database. Refuse if it already has files
		// but the storage root has never seen them (wrong path, or files not copied over).
		var hasFiles bool
		if err := a.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM files)`).Scan(&hasFiles); err != nil {
			return nil, err
		}
		if _, statErr := os.Stat(s.filesDir()); hasFiles && statErr != nil {
			return nil, fmt.Errorf("the database has files but %s does not exist; copy the files directory there first", s.filesDir())
		}
		if err := os.MkdirAll(root, 0o750); err != nil {
			return nil, err
		}
		s.id = newID()
		if err := os.WriteFile(s.marker(), []byte(s.id+"\n"), 0o640); err != nil {
			return nil, fmt.Errorf("storage %s: %w", root, err)
		}
	default:
		return nil, fmt.Errorf("storage %s: %w", root, err)
	}
	if known == "" {
		if _, err := a.db.Exec(`INSERT INTO settings(key, value) VALUES('storage_id', ?)`, s.id); err != nil {
			return nil, err
		}
	}
	for _, d := range []string{s.filesDir(), s.tmpDir(), s.thumbsDir()} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, err
		}
	}
	s.fs = fsType(root)
	s.available.Store(true)
	return s, nil
}

// probe reports whether the storage root is reachable and still the same one.
func (s *storage) probe() bool {
	b, err := os.ReadFile(s.marker())
	return err == nil && strings.TrimSpace(string(b)) == s.id
}

func (s *storage) setAvailable(ok bool) {
	if s.available.Swap(ok) == ok {
		return
	}
	if ok {
		log.Printf("storage %s is available again", s.root)
	} else {
		log.Printf("storage %s is unavailable; uploads and downloads are paused", s.root)
	}
}

// monitor probes the storage root periodically. A read on a hung NFS mount
// can block indefinitely, so a probe that doesn't return in time counts as a
// failure, and no new probe starts until the stuck one returns.
func (s *storage) monitor(ctx context.Context) {
	for {
		done := make(chan bool, 1)
		go func() { done <- s.probe() }()
		select {
		case ok := <-done:
			s.setAvailable(ok)
		case <-time.After(probeTimeout):
			s.setAvailable(false)
			select {
			case ok := <-done:
				s.setAvailable(ok)
			case <-ctx.Done():
				return
			}
		case <-ctx.Done():
			return
		}
		select {
		case <-time.After(probeInterval):
		case <-ctx.Done():
			return
		}
	}
}

var errStorageDown = errf(503, "file storage is unavailable, try again later")

func (a *App) requireStorage() error {
	if !a.stor.available.Load() {
		return errStorageDown
	}
	return nil
}

func (a *App) storageInfo() map[string]any {
	info := map[string]any{
		"path":      a.stor.root,
		"fs":        a.stor.fs,
		"network":   isNetworkFS(a.stor.fs),
		"available": a.stor.available.Load(),
	}
	if info["available"] == true {
		for k, v := range diskStats(a.stor.root) {
			info[k] = v
		}
	}
	return info
}

func isNetworkFS(t string) bool {
	switch t {
	case "nfs", "smb", "cifs", "fuse":
		return true
	}
	return false
}
