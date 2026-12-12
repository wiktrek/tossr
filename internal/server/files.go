package server

import (
	"archive/zip"
	"database/sql"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tossr/internal/encryption"
	"tossr/internal/imaging"
)

type Folder struct {
	ID        string `json:"id"`
	ParentID  string `json:"parent_id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
}

type File struct {
	ID           string `json:"id"`
	UserID       string `json:"-"`
	FolderID     string `json:"folder_id"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	Mime         string `json:"mime"`
	DropID       string `json:"drop_id,omitempty"`
	SubmissionID string `json:"submission_id,omitempty"`
	CreatedAt    int64  `json:"created_at"`
	Path         string `json:"path,omitempty"`
	Thumb        bool   `json:"thumb"`
	ThumbSize    int64  `json:"-"`
}

const fileCols = `id, user_id, COALESCE(folder_id,''), name, size, mime, COALESCE(drop_id,''), COALESCE(submission_id,''), created_at, thumb`

func scanFile(s interface{ Scan(...any) error }) (*File, error) {
	f := &File{}
	err := s.Scan(&f.ID, &f.UserID, &f.FolderID, &f.Name, &f.Size, &f.Mime, &f.DropID, &f.SubmissionID, &f.CreatedAt, &f.ThumbSize)
	f.Thumb = f.ThumbSize > 0
	return f, err
}

func queryFiles(q querier, query string, args ...any) ([]*File, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*File{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func queryFolders(q querier, query string, args ...any) ([]*Folder, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Folder{}
	for rows.Next() {
		f := &Folder{}
		if err := rows.Scan(&f.ID, &f.ParentID, &f.Name, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

const folderCols = `id, COALESCE(parent_id,''), name, created_at`

func (a *App) filePath(id string) string { return filepath.Join(a.stor.filesDir(), id[:2], id) }
func (a *App) tmpPath(id string) string  { return filepath.Join(a.stor.tmpDir(), id) }

func (a *App) getFile(userID, id string) (*File, error) {
	f, err := scanFile(a.db.QueryRow(`SELECT `+fileCols+` FROM files WHERE id=? AND user_id=?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	return f, err
}

func getFolder(q querier, userID, id string) (*Folder, error) {
	f := &Folder{}
	err := q.QueryRow(`SELECT `+folderCols+` FROM folders WHERE id=? AND user_id=?`, id, userID).
		Scan(&f.ID, &f.ParentID, &f.Name, &f.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(404, "folder not found")
	}
	return f, err
}

// folderPath returns the chain of folders from root down to id (inclusive).
func folderPath(q querier, userID, id string) ([]*Folder, error) {
	var chain []*Folder
	for id != "" && len(chain) < 128 {
		f, err := getFolder(q, userID, id)
		if err != nil {
			return nil, err
		}
		chain = append([]*Folder{f}, chain...)
		id = f.ParentID
	}
	return chain, nil
}

// ensureFolder finds or creates a child folder called name under parent.
func ensureFolder(q querier, userID, parentID, name string) (string, error) {
	name = sanitizeName(name)
	var id string
	err := q.QueryRow(`SELECT id FROM folders WHERE user_id=? AND parent_id IS ? AND name=?`, userID, nullable(parentID), name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	name, err = uniqueName(q, userID, parentID, name) // a file may have this name
	if err != nil {
		return "", err
	}
	id = newID()
	_, err = q.Exec(`INSERT INTO folders(id, user_id, parent_id, name, created_at) VALUES(?,?,?,?,?)`, id, userID, nullable(parentID), name, now())
	return id, err
}

// subtreeFiles returns all files below a folder (recursively), with relative paths.
func subtreeFiles(q querier, userID, folderID string) ([]*File, error) {
	folders, err := queryFolders(q, `WITH RECURSIVE sub(id) AS (
			SELECT id FROM folders WHERE id=? AND user_id=?
			UNION ALL SELECT f.id FROM folders f JOIN sub ON f.parent_id = sub.id)
		SELECT `+folderCols+` FROM folders WHERE id IN sub`, folderID, userID)
	if err != nil {
		return nil, err
	}
	byID := map[string]*Folder{}
	for _, f := range folders {
		byID[f.ID] = f
	}
	var rel func(id string) string
	rel = func(id string) string {
		if id == folderID || byID[id] == nil {
			return ""
		}
		return path.Join(rel(byID[id].ParentID), byID[id].Name)
	}
	files, err := queryFiles(q, `WITH RECURSIVE sub(id) AS (
			SELECT id FROM folders WHERE id=? AND user_id=?
			UNION ALL SELECT f.id FROM folders f JOIN sub ON f.parent_id = sub.id)
		SELECT `+fileCols+` FROM files WHERE folder_id IN sub ORDER BY name COLLATE NOCASE`, folderID, userID)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		f.Path = path.Join(rel(f.FolderID), f.Name)
	}
	return files, nil
}

func (a *App) removeBlobs(ids []string) {
	for _, id := range ids {
		if err := os.Remove(a.filePath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("remove %s: %v", id, err)
		}
		_ = os.Remove(a.thumbPath(id))
	}
}

// ---------- handlers ----------

func (a *App) handleListFolder(w http.ResponseWriter, r *http.Request, u *User) error {
	id := r.PathValue("id")
	if id == "root" {
		id = ""
	}
	var chain []*Folder
	if id != "" {
		var err error
		if chain, err = folderPath(a.db, u.ID, id); err != nil {
			return err
		}
	}
	folders, err := queryFolders(a.db, `SELECT `+folderCols+` FROM folders WHERE user_id=? AND parent_id IS ? ORDER BY name COLLATE NOCASE`, u.ID, nullable(id))
	if err != nil {
		return err
	}
	files, err := queryFiles(a.db, `SELECT `+fileCols+` FROM files WHERE user_id=? AND folder_id IS ? ORDER BY name COLLATE NOCASE`, u.ID, nullable(id))
	if err != nil {
		return err
	}
	if chain == nil {
		chain = []*Folder{}
	}
	return writeJSON(w, 200, map[string]any{"id": id, "path": chain, "folders": folders, "files": files})
}

func (a *App) handleTree(w http.ResponseWriter, r *http.Request, u *User) error {
	folders, err := queryFolders(a.db, `SELECT `+folderCols+` FROM folders WHERE user_id=? ORDER BY name COLLATE NOCASE`, u.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, folders)
}

func (a *App) handleSearch(w http.ResponseWriter, r *http.Request, u *User) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		return writeJSON(w, 200, map[string]any{"folders": []any{}, "files": []any{}})
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	folders, err := queryFolders(a.db, `SELECT `+folderCols+` FROM folders WHERE user_id=? AND name LIKE ? ESCAPE '\' ORDER BY name COLLATE NOCASE LIMIT 100`, u.ID, like)
	if err != nil {
		return err
	}
	files, err := queryFiles(a.db, `SELECT `+fileCols+` FROM files WHERE user_id=? AND name LIKE ? ESCAPE '\' ORDER BY created_at DESC LIMIT 200`, u.ID, like)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"folders": folders, "files": files})
}

func (a *App) handleCreateFolder(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct {
		ParentID string `json:"parent_id"`
		Name     string `json:"name"`
	}
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if body.ParentID != "" {
		if _, err := getFolder(a.db, u.ID, body.ParentID); err != nil {
			return err
		}
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	name, err := uniqueName(tx, u.ID, body.ParentID, sanitizeName(body.Name))
	if err != nil {
		return err
	}
	f := &Folder{ID: newID(), ParentID: body.ParentID, Name: name, CreatedAt: now()}
	if _, err := tx.Exec(`INSERT INTO folders(id, user_id, parent_id, name, created_at) VALUES(?,?,?,?,?)`,
		f.ID, u.ID, nullable(f.ParentID), f.Name, f.CreatedAt); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "folder_created", Target: f.Name})
	return writeJSON(w, 200, f)
}

// logMove records a rename and/or move of a file or folder.
func (a *App) logMove(r *http.Request, u *User, what, oldName, newName, oldParent, newParent string) {
	if oldParent != newParent {
		dest := "Files"
		if newParent != "" {
			if f, err := getFolder(a.db, u.ID, newParent); err == nil {
				dest = f.Name
			}
		}
		d := map[string]any{"to": dest}
		if oldName != newName {
			d["from_name"] = oldName
		}
		a.logEvent(r, Event{Actor: u.ID, Kind: what + "_moved", Target: newName, Detail: d})
	} else if oldName != newName {
		a.logEvent(r, Event{Actor: u.ID, Kind: what + "_renamed", Target: newName, Detail: map[string]any{"from_name": oldName}})
	}
}

type movePatch struct {
	Name     *string `json:"name"`
	FolderID *string `json:"folder_id"` // destination ("" = root)
}

func (a *App) handleUpdateFolder(w http.ResponseWriter, r *http.Request, u *User) error {
	var body movePatch
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	f, err := getFolder(tx, u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	parent, name := f.ParentID, f.Name
	if body.FolderID != nil && *body.FolderID != f.ParentID {
		parent = *body.FolderID
		if parent != "" {
			chain, err := folderPath(tx, u.ID, parent)
			if err != nil {
				return err
			}
			for _, c := range chain {
				if c.ID == f.ID {
					return errf(400, "can't move a folder into itself")
				}
			}
		}
	}
	if body.Name != nil {
		name = sanitizeName(*body.Name)
	}
	if parent != f.ParentID || name != f.Name {
		if name, err = uniqueName(tx, u.ID, parent, name); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE folders SET name=?, parent_id=? WHERE id=?`, name, nullable(parent), f.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.logMove(r, u, "folder", f.Name, name, f.ParentID, parent)
	f.Name, f.ParentID = name, parent
	return writeJSON(w, 200, f)
}

func (a *App) handleDeleteFolder(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "delete"); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	f, err := getFolder(tx, u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	files, err := subtreeFiles(tx, u.ID, f.ID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM folders WHERE id=?`, f.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = f.ID
	}
	a.removeBlobs(ids)
	a.logEvent(r, Event{Actor: u.ID, Kind: "folder_deleted", Target: f.Name, Detail: map[string]any{"files": len(ids)}})
	return writeJSON(w, 200, map[string]any{"ok": true, "deleted_files": len(ids)})
}

func (a *App) handleUpdateFile(w http.ResponseWriter, r *http.Request, u *User) error {
	var body movePatch
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	f, err := scanFile(tx.QueryRow(`SELECT `+fileCols+` FROM files WHERE id=? AND user_id=?`, r.PathValue("id"), u.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	} else if err != nil {
		return err
	}
	folder, name := f.FolderID, f.Name
	if body.FolderID != nil {
		folder = *body.FolderID
		if folder != "" {
			if _, err := getFolder(tx, u.ID, folder); err != nil {
				return err
			}
		}
	}
	if body.Name != nil {
		name = sanitizeName(*body.Name)
	}
	if folder != f.FolderID || name != f.Name {
		if name, err = uniqueName(tx, u.ID, folder, name); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE files SET name=?, folder_id=? WHERE id=?`, name, nullable(folder), f.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.logMove(r, u, "file", f.Name, name, f.FolderID, folder)
	f.Name, f.FolderID = name, folder
	return writeJSON(w, 200, f)
}

func (a *App) handleDeleteFile(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "delete"); err != nil {
		return err
	}
	f, err := a.getFile(u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`DELETE FROM files WHERE id=?`, f.ID); err != nil {
		return err
	}
	a.removeBlobs([]string{f.ID})
	a.logEvent(r, Event{Actor: u.ID, Kind: "file_deleted", Target: f.Name})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) handleDownload(w http.ResponseWriter, r *http.Request, u *User) error {
	f, err := a.getFile(u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	inline := r.URL.Query().Get("inline") == "1"
	if !inline && freshDownload(r) {
		a.logEvent(r, Event{Actor: u.ID, Kind: "file_downloaded", Target: f.Name, Detail: map[string]any{"size": f.Size}})
	}
	return a.serveFile(w, r, f, inline)
}

func (a *App) handleZip(w http.ResponseWriter, r *http.Request, u *User) error {
	f, err := getFolder(a.db, u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	files, err := subtreeFiles(a.db, u.ID, f.ID)
	if err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "folder_downloaded", Target: f.Name, Detail: map[string]any{"files": len(files)}})
	return a.serveZip(w, f.Name, files)
}

// ---------- serving ----------

// inlineSafe reports whether a mime type may be rendered by the browser.
func inlineSafe(m string) (string, bool) {
	base, _, _ := mime.ParseMediaType(m)
	switch {
	case base == "image/svg+xml":
		return "", false
	case strings.HasPrefix(base, "image/"), strings.HasPrefix(base, "video/"), strings.HasPrefix(base, "audio/"), base == "application/pdf":
		return base, true
	case strings.HasPrefix(base, "text/"), base == "application/json", base == "application/xml":
		return "text/plain; charset=utf-8", true
	}
	return "", false
}

func (a *App) serveFile(w http.ResponseWriter, r *http.Request, f *File, inline bool) error {
	if err := a.requireStorage(); err != nil {
		return err
	}
	fh, err := a.masterKey.Open(a.filePath(f.ID), f.Size)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errf(404, "file content is missing on disk")
		}
		if errors.Is(err, encryption.ErrCorrupt) {
			return errf(500, "file failed its integrity check (wrong encryption key or damaged data)")
		}
		return err
	}
	defer fh.Close()
	// authenticate the first segment before committing to a 200 response
	if _, err := fh.Read(make([]byte, 1)); err != nil && f.Size > 0 {
		return errf(500, "file failed its integrity check (wrong encryption key or damaged data)")
	}
	_, _ = fh.Seek(0, io.SeekStart)
	h := w.Header()
	disp := "attachment"
	ctype := "application/octet-stream"
	if inline {
		if ct, ok := inlineSafe(f.Mime); ok {
			disp, ctype = "inline", ct
		}
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": f.Name}))
	h.Set("X-Content-Type-Options", "nosniff")
	if ctype != "application/pdf" {
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	}
	h.Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", time.Unix(f.CreatedAt, 0), fh)
	return nil
}

func (a *App) serveZip(w http.ResponseWriter, name string, files []*File) error {
	if err := a.requireStorage(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".zip"}))
	zw := zip.NewWriter(w)
	for _, f := range files {
		fh, err := a.masterKey.Open(a.filePath(f.ID), f.Size)
		if err != nil {
			log.Printf("zip: open %s: %v", f.ID, err)
			continue
		}
		p := f.Path
		if p == "" {
			p = f.Name
		}
		hdr := &zip.FileHeader{Name: p, Method: zip.Store, Modified: time.Unix(f.CreatedAt, 0)}
		hdr.SetMode(0o644)
		zf, err := zw.CreateHeader(hdr)
		if err == nil {
			_, err = copyCtx(zf, fh)
		}
		fh.Close()
		if err != nil {
			return errClientGone
		}
	}
	if err := zw.Close(); err != nil {
		return errClientGone
	}
	return nil
}

// ---------- photo cleaning and multi-file downloads ----------

// cleanMu keeps two cleanings of the same stored file from racing.
var cleanMu sync.Mutex

// POST /api/files/{id}/clean — remove location and camera details from a photo already stored.
func (a *App) handleCleanFile(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "upload"); err != nil {
		return err
	}
	if err := a.requireStorage(); err != nil {
		return err
	}
	f, err := a.getFile(u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	cleanMu.Lock()
	defer cleanMu.Unlock()
	p := a.filePath(f.ID)
	// go by the content, not the name, as uploads do
	kind := a.sniffBlob(p, f.Size)
	if !imaging.CanStrip(kind) {
		return errf(400, "only JPEG, PNG and WebP photos can be cleaned")
	}
	size, err := a.scrubBlob(p, f.Size, kind)
	if err != nil {
		if errors.Is(err, imaging.ErrBadImage) {
			return errf(400, "this photo couldn't be read")
		}
		return err
	}
	if _, err := a.db.Exec(`UPDATE files SET size=? WHERE id=?`, size, f.ID); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "file_cleaned", Target: f.Name, Detail: map[string]any{"saved": f.Size - size}})
	f.Size = size
	return writeJSON(w, 200, f)
}

// GET /api/zip?files=a,b&folders=c — several files and folders in one zip.
func (a *App) handleZipSelection(w http.ResponseWriter, r *http.Request, u *User) error {
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, ",")
	}
	fileIDs, folderIDs := split(r.URL.Query().Get("files")), split(r.URL.Query().Get("folders"))
	if len(fileIDs)+len(folderIDs) == 0 {
		return errf(400, "nothing selected")
	}
	if len(fileIDs)+len(folderIDs) > 2000 {
		return errf(400, "too many items selected")
	}
	var out []*File
	used := map[string]bool{}
	// selected items can come from different folders (search): keep names apart
	unique := func(name string) string {
		n := name
		for i := 2; used[strings.ToLower(n)]; i++ {
			ext := path.Ext(name)
			n = strings.TrimSuffix(name, ext) + " (" + strconv.Itoa(i) + ")" + ext
		}
		used[strings.ToLower(n)] = true
		return n
	}
	for _, id := range folderIDs {
		f, err := getFolder(a.db, u.ID, id)
		if err != nil {
			return err
		}
		files, err := subtreeFiles(a.db, u.ID, f.ID)
		if err != nil {
			return err
		}
		dir := unique(f.Name)
		for _, x := range files {
			x.Path = path.Join(dir, x.Path)
		}
		out = append(out, files...)
	}
	for _, id := range fileIDs {
		f, err := a.getFile(u.ID, id)
		if err != nil {
			return err
		}
		f.Path = unique(f.Name)
		out = append(out, f)
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "selection_downloaded", Target: "Files",
		Detail: map[string]any{"files": len(out), "items": len(fileIDs) + len(folderIDs)}})
	return a.serveZip(w, "tossr-"+time.Now().Format("2006-01-02"), out)
}
