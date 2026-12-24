package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"regexp"
	"strings"

	"tossr/internal/webhook"
)

type Drop struct {
	Brand  string   `json:"brand"`
	TagIDs []string `json:"tag_ids"`

	ID             string `json:"id"`
	UserID         string `json:"-"`
	Slug           string `json:"slug"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	FolderID       string `json:"folder_id"`
	PasswordHash   string `json:"-"`
	HasPassword    bool   `json:"has_password"`
	ExpiresAt      int64  `json:"expires_at"`
	MaxFileSize    int64  `json:"max_file_size"`
	MaxFiles       int64  `json:"max_files"`
	MaxSubmissions int64  `json:"max_submissions"`
	MaxTotalSize   int64  `json:"max_total_size"`
	AllowedTypes   string `json:"allowed_types"`
	RequireName    bool   `json:"require_name"`
	RequireEmail   bool   `json:"require_email"`
	AllowMessage   bool   `json:"allow_message"`
	Subfolders     bool   `json:"subfolders"`
	Active         bool   `json:"active"`
	WebhookURL     string `json:"webhook_url"`
	WebhookFormat  string `json:"webhook_format"`
	CreatedAt      int64  `json:"created_at"`
	privacy

	// computed
	ownerBlocked    bool
	SubmissionCount int64    `json:"submission_count"`
	BytesReceived   int64    `json:"bytes_received"`
	FolderPath      []string `json:"folder_path,omitempty"`
}

const dropCols = `d.id, d.user_id, d.slug, d.title, d.description, COALESCE(d.folder_id,''), d.password_hash, d.expires_at,
	d.max_file_size, d.max_files, d.max_submissions, d.max_total_size, d.allowed_types, d.require_name, d.require_email,
	d.allow_message, d.subfolders, d.active, d.webhook_url, d.webhook_format, d.created_at,
	d.strip_metadata, d.random_names, d.hide_ip,d.brand,(SELECT json_group_array(tag_id) FROM drop_tags WHERE drop_id=d.id),
	(SELECT COUNT(*) FROM submissions s WHERE s.drop_id=d.id),
	COALESCE((SELECT SUM(total_size) FROM submissions s WHERE s.drop_id=d.id),0) +
	COALESCE((SELECT SUM(size) FROM uploads u WHERE u.drop_id=d.id),0)`

func scanDrop(s interface{ Scan(...any) error }) (*Drop, error) {
	d := &Drop{}
	var tags string
	err := s.Scan(&d.ID, &d.UserID, &d.Slug, &d.Title, &d.Description, &d.FolderID, &d.PasswordHash, &d.ExpiresAt,
		&d.MaxFileSize, &d.MaxFiles, &d.MaxSubmissions, &d.MaxTotalSize, &d.AllowedTypes, &d.RequireName, &d.RequireEmail,
		&d.AllowMessage, &d.Subfolders, &d.Active, &d.WebhookURL, &d.WebhookFormat, &d.CreatedAt,
		&d.StripMetadata, &d.RandomNames, &d.HideIP, &d.Brand, &tags, &d.SubmissionCount, &d.BytesReceived)
	if err == nil {
		err = json.Unmarshal([]byte(tags), &d.TagIDs)
	}
	d.HasPassword = d.PasswordHash != ""
	return d, err
}

// getDrop loads a drop by id; when userID is set, that user must own it.
func getDrop(q querier, id, userID string) (*Drop, error) {
	return oneDrop(q.QueryRow(`SELECT `+dropCols+` FROM drops d WHERE d.id=? AND (?='' OR d.user_id=?)`, id, userID, userID))
}

func getDropBySlug(q querier, slug string) (*Drop, error) {
	return oneDrop(q.QueryRow(`SELECT `+dropCols+` FROM drops d WHERE d.slug=?`, strings.ToLower(slug)))
}

func oneDrop(row *sql.Row) (*Drop, error) {
	d, err := scanDrop(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(404, "drop not found")
	}
	return d, err
}

// ensureDropFolder returns the drop's destination folder, creating "Drops/<title>" if it's gone.
func (a *App) ensureDropFolder(q querier, dropID string) (string, error) {
	var userID, folderID, title string
	if err := q.QueryRow(`SELECT user_id, COALESCE(folder_id,''), title FROM drops WHERE id=?`, dropID).Scan(&userID, &folderID, &title); err != nil {
		return "", err
	}
	if folderID != "" {
		return folderID, nil
	}
	root, err := ensureFolder(q, userID, "", "Drops")
	if err != nil {
		return "", err
	}
	id, err := ensureFolder(q, userID, root, title)
	if err != nil {
		return "", err
	}
	_, err = q.Exec(`UPDATE drops SET folder_id=? WHERE id=?`, id, dropID)
	return id, err
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)

type dropForm struct {
	Brand  string   `json:"brand"`
	TagIDs []string `json:"tag_ids"`

	Slug           string  `json:"slug"`
	Title          string  `json:"title"`
	Description    string  `json:"description"`
	FolderID       *string `json:"folder_id"`
	Password       *string `json:"password"` // nil = keep, "" = remove
	ExpiresAt      int64   `json:"expires_at"`
	MaxFileSize    int64   `json:"max_file_size"`
	MaxFiles       int64   `json:"max_files"`
	MaxSubmissions int64   `json:"max_submissions"`
	MaxTotalSize   int64   `json:"max_total_size"`
	AllowedTypes   string  `json:"allowed_types"`
	RequireName    bool    `json:"require_name"`
	RequireEmail   bool    `json:"require_email"`
	AllowMessage   bool    `json:"allow_message"`
	Subfolders     bool    `json:"subfolders"`
	Active         bool    `json:"active"`
	WebhookURL     string  `json:"webhook_url"`
	WebhookFormat  string  `json:"webhook_format"`
	privacy
}

func normalizeTypes(s string) string {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if !strings.Contains(t, "/") && !strings.HasPrefix(t, ".") {
			t = "." + t
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return strings.Join(out, ",")
}

// typeAllowed checks a file name (and optional mime) against ".pdf,.jpg,image/*" style rules.
func typeAllowed(rules, name string) bool {
	if rules == "" {
		return true
	}
	ext := strings.ToLower(path.Ext(name))
	mt := strings.ToLower(detectMimeByName(name))
	for _, r := range strings.Split(rules, ",") {
		switch {
		case strings.HasPrefix(r, "."):
			if ext == r {
				return true
			}
		case strings.HasSuffix(r, "/*"):
			if strings.HasPrefix(mt, strings.TrimSuffix(r, "*")) {
				return true
			}
		default:
			if mt == r {
				return true
			}
		}
	}
	return false
}

func (f *dropForm) validate() error {
	f.Brand = strings.TrimSpace(f.Brand)
	if len(f.Brand) > 120 || len(f.TagIDs) > 50 {
		return errf(400, "use a shorter brand or fewer tags")
	}
	f.Title = strings.TrimSpace(f.Title)
	f.Description = strings.TrimSpace(f.Description)
	if f.Title == "" || len(f.Title) > 120 {
		return errf(400, "title is required (max 120 characters)")
	}
	if len(f.Description) > 4000 {
		return errf(400, "description is too long")
	}
	f.Slug = strings.ToLower(strings.TrimSpace(f.Slug))
	if f.Slug != "" && !slugRe.MatchString(f.Slug) {
		return errf(400, "link name must be 3–64 characters: a-z, 0-9 and dashes")
	}
	if f.MaxFileSize < 0 || f.MaxFiles < 0 || f.MaxSubmissions < 0 || f.MaxTotalSize < 0 || f.ExpiresAt < 0 {
		return errf(400, "limits can't be negative")
	}
	if f.Password != nil && *f.Password != "" && len(*f.Password) > 72 {
		return errf(400, "password is too long")
	}
	f.AllowedTypes = normalizeTypes(f.AllowedTypes)
	var err error
	if f.WebhookURL, f.WebhookFormat, err = webhook.Validate(f.WebhookURL, f.WebhookFormat); err != nil {
		return errf(400, "%v", err)
	}
	return nil
}

func (a *App) handleListDrops(w http.ResponseWriter, r *http.Request, u *User) error {
	rows, err := a.db.Query(`SELECT `+dropCols+` FROM drops d WHERE d.user_id=? ORDER BY d.created_at DESC`, u.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*Drop{}
	for rows.Next() {
		d, err := scanDrop(rows)
		if err != nil {
			return err
		}
		out = append(out, d)
	}
	return writeJSON(w, 200, out)
}

func (a *App) saveDrop(w http.ResponseWriter, r *http.Request, u *User, existing *Drop) error {
	var f dropForm
	if err := readJSON(w, r, &f); err != nil {
		return err
	}
	if err := f.validate(); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	d := existing
	if d == nil {
		d = &Drop{ID: newID(), UserID: u.ID, CreatedAt: now(), WebhookFormat: "auto"}
	}
	if (f.WebhookURL != d.WebhookURL || f.WebhookFormat != d.WebhookFormat) && f.WebhookURL != "" {
		if err := requirePerm(u, "webhooks"); err != nil {
			return err
		}
	}
	if f.Slug == "" {
		if d.Slug == "" {
			f.Slug = randString(8)
		} else {
			f.Slug = d.Slug
		}
	}
	if f.Slug != d.Slug {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM drops WHERE slug=? AND id<>?`, f.Slug, d.ID).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return errf(409, "that link name is already taken")
		}
	}
	folder := d.FolderID
	if f.FolderID != nil {
		folder = *f.FolderID
		if folder != "" {
			if _, err := getFolder(tx, u.ID, folder); err != nil {
				return err
			}
		}
	}
	pw := d.PasswordHash
	if f.Password != nil {
		pw = ""
		if *f.Password != "" {
			if pw, err = hashPassword(*f.Password); err != nil {
				return err
			}
		}
	}
	args := []any{f.Slug, f.Title, f.Description, nullable(folder), pw, f.ExpiresAt, f.MaxFileSize, f.MaxFiles,
		f.MaxSubmissions, f.MaxTotalSize, f.AllowedTypes, f.RequireName, f.RequireEmail, f.AllowMessage, f.Subfolders, f.Active,
		f.WebhookURL, f.WebhookFormat, f.StripMetadata, f.RandomNames, f.HideIP}
	if existing == nil {
		_, err = tx.Exec(`INSERT INTO drops(slug, title, description, folder_id, password_hash, expires_at, max_file_size, max_files,
			max_submissions, max_total_size, allowed_types, require_name, require_email, allow_message, subfolders, active,
			webhook_url, webhook_format, strip_metadata, random_names, hide_ip, id, user_id, created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, append(args, d.ID, u.ID, d.CreatedAt)...)
	} else {
		_, err = tx.Exec(`UPDATE drops SET slug=?, title=?, description=?, folder_id=?, password_hash=?, expires_at=?, max_file_size=?,
			max_files=?, max_submissions=?, max_total_size=?, allowed_types=?, require_name=?, require_email=?, allow_message=?,
			subfolders=?, active=?, webhook_url=?, webhook_format=?, strip_metadata=?, random_names=?, hide_ip=? WHERE id=?`, append(args, d.ID)...)
	}
	if err != nil {
		return err
	}
	if folder == "" {
		if _, err := a.ensureDropFolder(tx, d.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("UPDATE drops SET brand=? WHERE id=?", f.Brand, d.ID); err != nil {
		return err
	}
	if f.TagIDs != nil && u.can("organize") {
		if _, err := tx.Exec("DELETE FROM drop_tags WHERE drop_id=?", d.ID); err != nil {
			return err
		}
		for _, id := range f.TagIDs {
			if _, err := getTag(tx, u.ID, id); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT OR IGNORE INTO drop_tags VALUES(?,?)", d.ID, id); err != nil {
				return err
			}
		}
	}
	saved, err := getDrop(tx, d.ID, "")
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if existing == nil {
		a.logDropEvent(r, u, "drop_created", saved)
	}
	return writeJSON(w, 200, saved)
}

func (a *App) handleCreateDrop(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "drops"); err != nil {
		return err
	}
	return a.saveDrop(w, r, u, nil)
}

func (a *App) logDropEvent(r *http.Request, u *User, kind string, d *Drop) {
	a.logEvent(r, Event{Actor: u.ID, Kind: kind, Target: d.Title, Detail: map[string]any{"slug": d.Slug}})
}

func (a *App) handleUpdateDrop(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "drops"); err != nil {
		return err
	}
	d, err := getDrop(a.db, r.PathValue("id"), u.ID)
	if err != nil {
		return err
	}
	return a.saveDrop(w, r, u, d)
}

func (a *App) handleDeleteDrop(w http.ResponseWriter, r *http.Request, u *User) error {
	d, err := getDrop(a.db, r.PathValue("id"), u.ID)
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`DELETE FROM drops WHERE id=?`, d.ID); err != nil {
		return err
	}
	a.logDropEvent(r, u, "drop_deleted", d)
	return writeJSON(w, 200, map[string]any{"ok": true})
}

type Submission struct {
	Decision  string  `json:"decision"`
	ID        string  `json:"id"`
	FolderID  string  `json:"folder_id"`
	Name      string  `json:"name"`
	Email     string  `json:"email"`
	Message   string  `json:"message"`
	IP        string  `json:"ip"`
	Status    string  `json:"status"`
	FileCount int64   `json:"file_count"`
	TotalSize int64   `json:"total_size"`
	CreatedAt int64   `json:"created_at"`
	Files     []*File `json:"files"`
}

func (a *App) handleGetDrop(w http.ResponseWriter, r *http.Request, u *User) error {
	d, err := getDrop(a.db, r.PathValue("id"), u.ID)
	if err != nil {
		return err
	}
	if d.FolderID != "" {
		chain, err := folderPath(a.db, u.ID, d.FolderID)
		if err != nil {
			return err
		}
		for _, c := range chain {
			d.FolderPath = append(d.FolderPath, c.Name)
		}
	}
	rows, err := a.db.Query(`SELECT id, COALESCE(folder_id,''), name, email, message, ip, status, decision,file_count, total_size, created_at
		FROM submissions WHERE drop_id=? ORDER BY created_at DESC LIMIT 500`, d.ID)
	if err != nil {
		return err
	}
	subs := []*Submission{}
	byID := map[string]*Submission{}
	for rows.Next() {
		s := &Submission{Files: []*File{}}
		if err := rows.Scan(&s.ID, &s.FolderID, &s.Name, &s.Email, &s.Message, &s.IP, &s.Status, &s.Decision, &s.FileCount, &s.TotalSize, &s.CreatedAt); err != nil {
			rows.Close()
			return err
		}
		subs = append(subs, s)
		byID[s.ID] = s
	}
	rows.Close()
	files, err := queryFiles(a.db, `SELECT `+fileCols+` FROM files WHERE drop_id=? AND user_id=? ORDER BY name COLLATE NOCASE`, d.ID, u.ID)
	if err != nil {
		return err
	}
	for _, f := range files {
		if s := byID[f.SubmissionID]; s != nil {
			s.Files = append(s.Files, f)
		}
	}
	return writeJSON(w, 200, map[string]any{"drop": d, "submissions": subs})
}

func (a *App) handleDeleteSubmission(w http.ResponseWriter, r *http.Request, u *User) error {
	var dropID string
	err := a.db.QueryRow(`SELECT s.drop_id FROM submissions s JOIN drops d ON d.id=s.drop_id WHERE s.id=? AND d.user_id=?`,
		r.PathValue("id"), u.ID).Scan(&dropID)
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	} else if err != nil {
		return err
	}
	withFiles := r.URL.Query().Get("files") == "1"
	if withFiles {
		if err := requirePerm(u, "delete"); err != nil {
			return err
		}
	}
	var ids []string
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if withFiles {
		files, err := queryFiles(tx, `SELECT `+fileCols+` FROM files WHERE submission_id=? AND user_id=?`, r.PathValue("id"), u.ID)
		if err != nil {
			return err
		}
		for _, f := range files {
			ids = append(ids, f.ID)
		}
		if _, err := tx.Exec(`DELETE FROM files WHERE submission_id=? AND user_id=?`, r.PathValue("id"), u.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM submissions WHERE id=?`, r.PathValue("id")); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.removeBlobs(ids)
	return writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) reviewSubmission(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "drops"); err != nil {
		return err
	}
	var body struct{ Decision string }
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if body.Decision != "approved" && body.Decision != "rejected" {
		return errf(400, "invalid decision")
	}
	res, err := a.db.Exec(`UPDATE submissions SET decision=? WHERE id=? AND status='complete'
 AND drop_id IN (SELECT id FROM drops WHERE user_id=?)`, body.Decision, r.PathValue("id"), u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errNotFound
	}
	return writeJSON(w, 200, true)
}
