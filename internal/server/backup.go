package server

// Backups made by the server itself: on a schedule, or on demand from
// Administration → Backups. They go to TOSSR_BACKUP_DIR and the oldest are
// removed once there are more than the configured number.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"tossr/internal/encryption"
	"tossr/internal/size"
	"tossr/internal/sysinfo"
)

type BackupSettings struct {
	Schedule string `json:"schedule"` // off, daily or weekly
	Hour     int    `json:"hour"`     // local hour the backup runs at
	Keep     int    `json:"keep"`     // how many backups to keep
	Full     bool   `json:"full"`     // database and files; otherwise the database only
}

func (b *BackupSettings) normalize() error {
	switch b.Schedule {
	case "off", "daily", "weekly":
	case "":
		b.Schedule = "off"
	default:
		return errf(400, "schedule must be off, daily or weekly")
	}
	if b.Hour < 0 || b.Hour > 23 {
		return errf(400, "the hour must be between 0 and 23")
	}
	if b.Keep == 0 {
		b.Keep = 7
	}
	if b.Keep < 1 || b.Keep > 100 {
		return errf(400, "keep between 1 and 100 backups")
	}
	return nil
}

// slot is the most recent scheduled time at or before t.
func (b BackupSettings) slot(t time.Time) time.Time {
	s := time.Date(t.Year(), t.Month(), t.Day(), b.Hour, 0, 0, 0, t.Location())
	if t.Before(s) {
		s = s.AddDate(0, 0, -1)
	}
	return s
}

// due reports whether a scheduled backup should run at t, given when the last
// one succeeded.
func (b BackupSettings) due(t, lastOK time.Time) bool {
	if b.Schedule == "off" {
		return false
	}
	s := b.slot(t)
	if !lastOK.Before(s) {
		return false
	}
	return b.Schedule == "daily" || s.Sub(lastOK) > 6*24*time.Hour
}

// next is when the next scheduled backup runs (zero when off).
func (b BackupSettings) next(t, lastOK time.Time) time.Time {
	if b.Schedule == "off" {
		return time.Time{}
	}
	if b.due(t, lastOK) {
		return t
	}
	n := b.slot(t).AddDate(0, 0, 1)
	for b.Schedule == "weekly" && n.Sub(lastOK) <= 6*24*time.Hour {
		n = n.AddDate(0, 0, 1)
	}
	return n
}

type backupResult struct {
	At      int64  `json:"at"`
	Name    string `json:"name,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Files   int    `json:"files"`
	Missing int    `json:"missing,omitempty"`
	Full    bool   `json:"full"`
	Auto    bool   `json:"auto"`
	Error   string `json:"error,omitempty"`
}

type backupStatus struct {
	Last     *backupResult `json:"last,omitempty"`
	LastOK   int64         `json:"last_ok"`
	attempt  time.Time     // last scheduled attempt, to wait before retrying a failure
	running  bool
	done     int
	total    int
	fullRun  bool
	settings BackupSettings
}

type backupState struct {
	mu sync.Mutex
	st backupStatus
}

var backupName = regexp.MustCompile(`^tossr-\d{8}-\d{6}\.(tar|db)$`)

type backupFile struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"created_at"`
	Full      bool   `json:"full"`
}

func (a *App) backupDir() string { return a.cfg.BackupDir }

func (a *App) loadBackupState() error {
	var bs BackupSettings
	var raw string
	err := a.db.QueryRow(`SELECT value FROM settings WHERE key='backup'`).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &bs); err != nil {
			return err
		}
	}
	if err := bs.normalize(); err != nil {
		return err
	}
	var st backupStatus
	raw = ""
	if err := a.db.QueryRow(`SELECT value FROM settings WHERE key='backup_status'`).Scan(&raw); err == nil {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	st.settings = bs
	a.backups.mu.Lock()
	a.backups.st = st
	a.backups.mu.Unlock()
	return nil
}

func (a *App) saveSetting(key string, v any) error {
	b, _ := json.Marshal(v)
	_, err := a.db.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, string(b))
	return err
}

func (a *App) listBackups() ([]backupFile, error) {
	ents, err := os.ReadDir(a.backupDir())
	if errors.Is(err, os.ErrNotExist) {
		return []backupFile{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []backupFile{}
	for _, e := range ents {
		if e.IsDir() || !backupName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, backupFile{e.Name(), info.Size(), info.ModTime().Unix(), strings.HasSuffix(e.Name(), ".tar")})
	}
	// names carry the time, so newest first is reverse name order
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// backupEstimate is roughly how many bytes a full backup and a database-only backup take.
func (a *App) backupEstimate() (full, dbOnly int64) {
	var files, n int64
	_ = a.db.QueryRow(`SELECT COALESCE(SUM(size),0), COUNT(*) FROM (SELECT size FROM files UNION ALL SELECT size FROM bin WHERE size IS NOT NULL)`).Scan(&files, &n)
	for _, f := range []string{"tossr.db", "tossr.db-wal"} {
		if fi, err := os.Stat(filepath.Join(a.cfg.DataDir, f)); err == nil {
			dbOnly += fi.Size()
		}
	}
	// encryption overhead per file, plus a tar header and padding
	full = dbOnly + files + n*(encryption.HeaderSize+1536) + files/encryption.SegSize*encryption.TagSize
	return full, dbOnly
}

// startBackup begins a backup in the background. It fails if one is running.
// actor is the admin who asked for it, empty for scheduled backups.
func (a *App) startBackup(full bool, actor string) error {
	a.backups.mu.Lock()
	if a.backups.st.running {
		a.backups.mu.Unlock()
		return errf(409, "a backup is already running")
	}
	a.backups.st.running, a.backups.st.done, a.backups.st.total, a.backups.st.fullRun = true, 0, 0, full
	a.backups.mu.Unlock()
	go a.runServerBackup(full, actor)
	return nil
}

func (a *App) runServerBackup(full bool, actor string) {
	auto := actor == ""
	res := backupResult{At: now(), Full: full, Auto: auto}
	name, stored, missing, err := a.writeServerBackup(full)
	if err == nil {
		res.Name, res.Files, res.Missing = name, stored, missing
		if fi, err := os.Stat(filepath.Join(a.backupDir(), name)); err == nil {
			res.Size = fi.Size()
		}
	} else {
		res.Error = err.Error()
		log.Printf("backup failed: %v", err)
	}

	a.backups.mu.Lock()
	a.backups.st.running = false
	a.backups.st.Last = &res
	if err == nil {
		a.backups.st.LastOK = res.At
	}
	keep := a.backups.st.settings.Keep
	persist := a.backups.st
	a.backups.mu.Unlock()
	if err := a.saveSetting("backup_status", persist); err != nil {
		log.Printf("backup: %v", err)
	}

	kind := "backup_created"
	detail := map[string]any{"full": full, "auto": auto}
	if err != nil {
		kind = "backup_failed"
		detail["error"] = res.Error
	} else {
		detail["files"], detail["size"] = stored, res.Size
		a.pruneBackups(keep)
	}
	a.logEvent(nil, Event{Actor: actor, Kind: kind, Target: res.Name, Detail: detail})
}

// writeServerBackup writes a new backup file into the backup folder and returns its name.
func (a *App) writeServerBackup(full bool) (name string, stored, missing int, err error) {
	dir := a.backupDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, 0, err
	}
	ext := ".db"
	if full {
		ext = ".tar"
		if !a.stor.available.Load() {
			return "", 0, 0, errors.New("the storage folder isn't available")
		}
	}
	est, estDB := a.backupEstimate()
	if !full {
		est = estDB
	}
	if ds := sysinfo.DiskStats(dir); ds != nil && ds["free"] < est+est/20+64<<20 {
		return "", 0, 0, fmt.Errorf("not enough free space in %s: needs about %s, %s free", dir, size.Format(est), size.Format(ds["free"]))
	}
	t := time.Now()
	name = "tossr-" + t.Format("20060102-150405") + ext
	dst := filepath.Join(dir, name)
	if !full {
		return name, 0, 0, a.snapshotDB(dst)
	}
	tmp := dst + ".partial"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", 0, 0, err
	}
	stored, missing, err = a.writeFullBackup(f, func(done, total int) {
		a.backups.mu.Lock()
		a.backups.st.done, a.backups.st.total = done, total
		a.backups.mu.Unlock()
	})
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", 0, 0, err
	}
	return name, stored, missing, nil
}

// pruneBackups removes the oldest backups beyond keep.
func (a *App) pruneBackups(keep int) {
	list, err := a.listBackups()
	if err != nil {
		return
	}
	for i := keep; i < len(list); i++ {
		if err := os.Remove(filepath.Join(a.backupDir(), list[i].Name)); err != nil {
			log.Printf("backup cleanup: %v", err)
		}
	}
}

// backupScheduler runs scheduled backups. A failed one is retried after an hour.
func (a *App) backupScheduler(ctx context.Context) {
	// leftovers from a backup interrupted by a restart
	if m, _ := filepath.Glob(filepath.Join(a.backupDir(), "tossr-*.partial")); len(m) > 0 {
		for _, p := range m {
			_ = os.Remove(p)
		}
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		a.backups.mu.Lock()
		st := a.backups.st
		due := !st.running && st.settings.due(now, time.Unix(st.LastOK, 0)) && now.Sub(st.attempt) > time.Hour
		if due {
			a.backups.st.attempt = now
		}
		a.backups.mu.Unlock()
		if due {
			_ = a.startBackup(st.settings.Full, "")
		}
	}
}

// ---------- HTTP ----------

func (a *App) handleBackups(w http.ResponseWriter, r *http.Request, _ *User) error {
	list, err := a.listBackups()
	if err != nil {
		return err
	}
	a.backups.mu.Lock()
	st := a.backups.st
	a.backups.mu.Unlock()
	full, dbOnly := a.backupEstimate()
	var nextAt int64
	if n := st.settings.next(time.Now(), time.Unix(st.LastOK, 0)); !n.IsZero() {
		nextAt = n.Unix()
	}
	resp := map[string]any{
		"settings":      st.settings,
		"dir":           a.backupDir(),
		"backups":       list,
		"running":       st.running,
		"running_full":  st.fullRun,
		"progress":      map[string]int{"done": st.done, "total": st.total},
		"last":          st.Last,
		"last_ok":       st.LastOK,
		"next_at":       nextAt,
		"estimate_full": full,
		"estimate_db":   dbOnly,
		"key_in_data":   a.keyInDataDir,
		"key_path":      filepath.Join(a.cfg.DataDir, "master.key"),
		"same_disk":     sysinfo.SameDisk(a.backupDir(), a.stor.root),
	}
	if ds := sysinfo.DiskStats(a.backupDir()); ds != nil {
		resp["free"] = ds["free"]
	} else if ds := sysinfo.DiskStats(filepath.Dir(a.backupDir())); ds != nil {
		resp["free"] = ds["free"]
	}
	return writeJSON(w, 200, resp)
}

func (a *App) handlePutBackupSettings(w http.ResponseWriter, r *http.Request, me *User) error {
	var bs BackupSettings
	if err := readJSON(w, r, &bs); err != nil {
		return err
	}
	if err := bs.normalize(); err != nil {
		return err
	}
	if err := a.saveSetting("backup", bs); err != nil {
		return err
	}
	a.backups.mu.Lock()
	a.backups.st.settings = bs
	a.backups.st.attempt = time.Time{}
	a.backups.mu.Unlock()
	a.logEvent(r, Event{Actor: me.ID, Kind: "backup_settings_updated", Detail: map[string]any{"schedule": bs.Schedule, "full": bs.Full, "keep": bs.Keep}})
	return writeJSON(w, 200, bs)
}

func (a *App) handleCreateBackup(w http.ResponseWriter, r *http.Request, me *User) error {
	var req struct {
		Full bool `json:"full"`
	}
	if err := readJSON(w, r, &req); err != nil {
		return err
	}
	if err := a.startBackup(req.Full, me.ID); err != nil {
		return err
	}
	return writeJSON(w, 202, map[string]any{"ok": true})
}

func (a *App) backupPath(r *http.Request) (string, error) {
	name := r.PathValue("name")
	if !backupName.MatchString(name) {
		return "", errNotFound
	}
	return filepath.Join(a.backupDir(), name), nil
}

func (a *App) handleDownloadBackup(w http.ResponseWriter, r *http.Request, me *User) error {
	p, err := a.backupPath(r)
	if err != nil {
		return err
	}
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if freshDownload(r) {
		a.logEvent(r, Event{Actor: me.ID, Kind: "backup_downloaded", Target: fi.Name()})
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fi.Name()}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", fi.ModTime(), f)
	return nil
}

func (a *App) handleDeleteBackup(w http.ResponseWriter, r *http.Request, me *User) error {
	p, err := a.backupPath(r)
	if err != nil {
		return err
	}
	if err := os.Remove(p); errors.Is(err, os.ErrNotExist) {
		return errNotFound
	} else if err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: me.ID, Kind: "backup_deleted", Target: filepath.Base(p)})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

// handleStreamBackup sends a fresh backup straight to the browser without
// keeping a copy on the server.
func (a *App) handleStreamBackup(w http.ResponseWriter, r *http.Request, me *User) error {
	full := r.URL.Query().Get("full") == "1"
	stamp := time.Now().Format("20060102-150405")
	if !full {
		tmpDir, err := os.MkdirTemp(a.cfg.DataDir, "backup-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmpDir)
		snap := filepath.Join(tmpDir, "tossr.db")
		if err := a.snapshotDB(snap); err != nil {
			return err
		}
		f, err := os.Open(snap)
		if err != nil {
			return err
		}
		defer f.Close()
		a.logEvent(r, Event{Actor: me.ID, Kind: "backup_downloaded", Target: "tossr-" + stamp + ".db"})
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "tossr-" + stamp + ".db"}))
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, "", time.Now(), f)
		return nil
	}
	if !a.stor.available.Load() {
		return errf(503, "the storage folder isn't available")
	}
	name := "tossr-" + stamp + ".tar"
	a.logEvent(r, Event{Actor: me.ID, Kind: "backup_downloaded", Target: name, Detail: map[string]any{"full": true}})
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "no-store")
	if _, _, err := a.writeFullBackup(w, nil); err != nil {
		// headers are gone; cut the connection so the browser shows a failed download
		log.Printf("backup download: %v", err)
		panic(http.ErrAbortHandler)
	}
	return nil
}
