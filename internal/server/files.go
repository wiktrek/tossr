package server

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
)

type Folder struct {
	ID        string   `json:"id"`
	ParentID  string   `json:"parent_id"`
	Name      string   `json:"name"`
	CreatedAt int64    `json:"created_at"`
	Tags      []string `json:"tags,omitempty"` // tag ids, filled in by attachTags
}

type File struct {
	ID           string   `json:"id"`
	UserID       string   `json:"-"`
	FolderID     string   `json:"folder_id"`
	Name         string   `json:"name"`
	Size         int64    `json:"size"`
	Mime         string   `json:"mime"`
	DropID       string   `json:"drop_id,omitempty"`
	SubmissionID string   `json:"submission_id,omitempty"`
	CreatedAt    int64    `json:"created_at"`
	Path         string   `json:"path,omitempty"`
	Thumb        bool     `json:"thumb"`
	ThumbSize    int64    `json:"-"`
	Tags         []string `json:"tags,omitempty"` // tag ids, filled in by attachTags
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
	return scopedFiles(q, userID, folderID, false)
}
func scopedFiles(q querier, userID, folderID string, shared bool) ([]*File, error) {
	folders, err := queryFolders(q, `WITH RECURSIVE sub(id) AS (
			SELECT id FROM folders WHERE id=? AND user_id=?
			UNION ALL SELECT f.id FROM folders f JOIN sub ON f.parent_id = sub.id WHERE NOT ? OR f.private=0)
		SELECT `+folderCols+` FROM folders WHERE id IN sub`, folderID, userID, shared)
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
			UNION ALL SELECT f.id FROM folders f JOIN sub ON f.parent_id = sub.id WHERE NOT ? OR f.private=0)
		SELECT `+fileCols+` FROM files WHERE folder_id IN sub AND (NOT ? OR private=0) ORDER BY name COLLATE NOCASE`, folderID, userID, shared, shared)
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
	if err := attachTags(a.db, folders, files); err != nil {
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

// GET /api/search?q=name&tag=id — by name, by tag, or both.
func (a *App) handleSearch(w http.ResponseWriter, r *http.Request, u *User) error {
	rule, err := ruleFromQuery(r.URL.Query())
	if err != nil {
		return err
	}
	if rule.empty() {
		return writeJSON(w, 200, map[string]any{"folders": []any{}, "files": []any{}})
	}
	// tags named in a search must be the user's
	if err := checkRuleTags(a.db, u.ID, rule); err != nil {
		return err
	}
	folders, files, err := matchRule(a.db, u.ID, rule)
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
	f, err := a.updateFolder(r, u, r.PathValue("id"), body)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, f)
}

func (a *App) updateFolder(r *http.Request, u *User, id string, body movePatch) (*Folder, error) {
	tx, err := a.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	f, err := getFolder(tx, u.ID, id)
	if err != nil {
		return nil, err
	}
	parent, name := f.ParentID, f.Name
	if body.FolderID != nil && *body.FolderID != f.ParentID {
		parent = *body.FolderID
		if parent != "" {
			chain, err := folderPath(tx, u.ID, parent)
			if err != nil {
				return nil, err
			}
			for _, c := range chain {
				if c.ID == f.ID {
					return nil, errf(400, "can't move a folder into itself")
				}
			}
		}
	}
	if body.Name != nil {
		name = sanitizeName(*body.Name)
	}
	if parent != f.ParentID || name != f.Name {
		if name, err = uniqueName(tx, u.ID, parent, name); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(`UPDATE folders SET name=?, parent_id=? WHERE id=?`, name, nullable(parent), f.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	a.logMove(r, u, "folder", f.Name, name, f.ParentID, parent)
	f.Name, f.ParentID = name, parent
	return f, nil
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
	count, err := recycle(tx, u.ID, f.ID, true)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "folder_deleted", Target: f.Name, Detail: map[string]any{"files": count}})
	return writeJSON(w, 200, map[string]any{"ok": true, "deleted_files": count})
}

func (a *App) handleUpdateFile(w http.ResponseWriter, r *http.Request, u *User) error {
	var body movePatch
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	f, err := a.updateFile(r, u, r.PathValue("id"), body)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, f)
}

func (a *App) updateFile(r *http.Request, u *User, id string, body movePatch) (*File, error) {
	tx, err := a.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	f, err := scanFile(tx.QueryRow(`SELECT `+fileCols+` FROM files WHERE id=? AND user_id=?`, id, u.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	} else if err != nil {
		return nil, err
	}
	folder, name := f.FolderID, f.Name
	if body.FolderID != nil {
		folder = *body.FolderID
		if folder != "" {
			if _, err := getFolder(tx, u.ID, folder); err != nil {
				return nil, err
			}
		}
	}
	if body.Name != nil {
		name = sanitizeName(*body.Name)
	}
	if folder != f.FolderID || name != f.Name {
		if name, err = uniqueName(tx, u.ID, folder, name); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(`UPDATE files SET name=?, folder_id=? WHERE id=?`, name, nullable(folder), f.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	a.logMove(r, u, "file", f.Name, name, f.FolderID, folder)
	f.Name, f.FolderID = name, folder
	return f, nil
}

func (a *App) handleDeleteFile(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "delete"); err != nil {
		return err
	}
	f, err := a.getFile(u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = recycle(tx, u.ID, f.ID, false); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "file_deleted", Target: f.Name})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) handleDownload(w http.ResponseWriter, r *http.Request, u *User) error {
	f, err := a.getFile(u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	inline := r.URL.Query().Get("inline") == "1"
	return a.serveCheckedFile(w, r, f, inline, func() error {
		if r.Method == "GET" {
			a.recordAccess(u.ID, f.ID)
		}
		if !inline && freshDownload(r) {
			a.logEvent(r, Event{Actor: u.ID, Kind: "file_downloaded", Target: f.Name, Detail: map[string]any{"size": f.Size}})
		}
		return nil
	})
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

// Keep per-item transactions and ordering so collisions and partial failures
// behave like successive single moves, without one network round trip per item.
func (a *App) handleMoveItems(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	var body struct {
		FolderID *string  `json:"folder_id"`
		Folders  []string `json:"folders"`
		Files    []string `json:"files"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	n := len(body.Folders) + len(body.Files)
	if body.FolderID == nil || n < 1 || n > 100 {
		return errf(400, "expected a destination and 1 to 100 items")
	}
	patch := movePatch{FolderID: body.FolderID}
	failures := []string{}
	for i := 0; i < n; i++ {
		if err := r.Context().Err(); err != nil {
			return err
		}
		var err error
		if i < len(body.Folders) {
			_, err = a.updateFolder(r, u, body.Folders[i], patch)
		} else {
			_, err = a.updateFile(r, u, body.Files[i-len(body.Folders)], patch)
		}
		if err != nil {
			var e *apiError
			if errors.As(err, &e) {
				failures = append(failures, e.Msg)
			} else {
				log.Printf("move item: %v", err)
				failures = append(failures, "Could not move item")
			}
		}
	}
	return writeJSON(w, 200, map[string]any{"moved": n - len(failures), "errors": failures})
}
