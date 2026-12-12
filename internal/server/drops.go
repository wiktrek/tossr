package server

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"path"
	"regexp"
	"strings"
	"time"

	"tossr/internal/size"
	"tossr/internal/webhook"
)

type Drop struct {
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
	d.strip_metadata, d.random_names, d.hide_ip,
	(SELECT COUNT(*) FROM submissions s WHERE s.drop_id=d.id),
	COALESCE((SELECT SUM(total_size) FROM submissions s WHERE s.drop_id=d.id),0) +
	COALESCE((SELECT SUM(size) FROM uploads u WHERE u.drop_id=d.id),0)`

func scanDrop(s interface{ Scan(...any) error }) (*Drop, error) {
	d := &Drop{}
	err := s.Scan(&d.ID, &d.UserID, &d.Slug, &d.Title, &d.Description, &d.FolderID, &d.PasswordHash, &d.ExpiresAt,
		&d.MaxFileSize, &d.MaxFiles, &d.MaxSubmissions, &d.MaxTotalSize, &d.AllowedTypes, &d.RequireName, &d.RequireEmail,
		&d.AllowMessage, &d.Subfolders, &d.Active, &d.WebhookURL, &d.WebhookFormat, &d.CreatedAt,
		&d.StripMetadata, &d.RandomNames, &d.HideIP, &d.SubmissionCount, &d.BytesReceived)
	d.HasPassword = d.PasswordHash != ""
	return d, err
}

func getDrop(q querier, where string, args ...any) (*Drop, error) {
	d, err := scanDrop(q.QueryRow(`SELECT `+dropCols+` FROM drops d WHERE `+where, args...))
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
	saved, err := getDrop(tx, `d.id=?`, d.ID)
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
	d, err := getDrop(a.db, `d.id=? AND d.user_id=?`, r.PathValue("id"), u.ID)
	if err != nil {
		return err
	}
	return a.saveDrop(w, r, u, d)
}

func (a *App) handleDeleteDrop(w http.ResponseWriter, r *http.Request, u *User) error {
	d, err := getDrop(a.db, `d.id=? AND d.user_id=?`, r.PathValue("id"), u.ID)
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
	d, err := getDrop(a.db, `d.id=? AND d.user_id=?`, r.PathValue("id"), u.ID)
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
	rows, err := a.db.Query(`SELECT id, COALESCE(folder_id,''), name, email, message, ip, status, file_count, total_size, created_at
		FROM submissions WHERE drop_id=? ORDER BY created_at DESC LIMIT 500`, d.ID)
	if err != nil {
		return err
	}
	subs := []*Submission{}
	byID := map[string]*Submission{}
	for rows.Next() {
		s := &Submission{Files: []*File{}}
		if err := rows.Scan(&s.ID, &s.FolderID, &s.Name, &s.Email, &s.Message, &s.IP, &s.Status, &s.FileCount, &s.TotalSize, &s.CreatedAt); err != nil {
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

// ---------- public side ----------

func (d *Drop) closedReason() string {
	switch {
	case !d.Active || d.ownerBlocked:
		return "This drop is not accepting files right now."
	case d.ExpiresAt > 0 && now() > d.ExpiresAt:
		return "This drop has expired."
	case d.MaxSubmissions > 0 && d.SubmissionCount >= d.MaxSubmissions:
		return "This drop has reached its upload limit."
	case d.MaxTotalSize > 0 && d.BytesReceived >= d.MaxTotalSize:
		return "This drop is full."
	}
	return ""
}

func (a *App) publicDrop(q querier, slug string) (*Drop, error) {
	d, err := getDrop(q, `d.slug=?`, strings.ToLower(slug))
	if err != nil {
		return nil, errf(404, "This drop doesn't exist.")
	}
	d.ownerBlocked = !ownerActive(q, d.UserID, "drops")
	return d, nil
}

func (a *App) handlePublicDrop(w http.ResponseWriter, r *http.Request) error {
	d, err := a.publicDrop(a.db, r.PathValue("slug"))
	if err != nil {
		return err
	}
	var owner string
	_ = a.db.QueryRow(`SELECT username FROM users WHERE id=?`, d.UserID).Scan(&owner)
	resp := map[string]any{
		"title": d.Title, "owner": owner, "closed": d.closedReason(),
		"password_required": d.HasPassword, "chunk_size": a.settings().ChunkSize, "parallel_uploads": a.settings().ParallelUploads,
	}
	if d.closedReason() == "" {
		var remainingBytes, remainingSubs int64 = -1, -1
		if d.MaxTotalSize > 0 {
			remainingBytes = d.MaxTotalSize - d.BytesReceived
		}
		if d.MaxSubmissions > 0 {
			remainingSubs = d.MaxSubmissions - d.SubmissionCount
		}
		maxFile := d.MaxFileSize
		if a.settings().MaxFileSize > 0 && (maxFile == 0 || a.settings().MaxFileSize < maxFile) {
			maxFile = a.settings().MaxFileSize
		}
		for k, v := range map[string]any{
			"description": d.Description, "expires_at": d.ExpiresAt, "max_file_size": maxFile,
			"max_files": d.MaxFiles, "remaining_bytes": remainingBytes, "remaining_submissions": remainingSubs,
			"allowed_types": d.AllowedTypes, "require_name": d.RequireName, "require_email": d.RequireEmail,
			"allow_message": d.AllowMessage, "privacy": d.privacy,
		} {
			resp[k] = v
		}
	}
	return writeJSON(w, 200, resp)
}

func (a *App) checkDropPassword(r *http.Request, d *Drop) error {
	if !d.HasPassword {
		return nil
	}
	key, dropKey := "drop:"+a.clientIP(r), "drop-link:"+d.ID
	if a.loginRL.exceeded(key) || a.accountRL.exceeded(dropKey) {
		return errf(429, "too many attempts, try again later")
	}
	if !checkPassword(d.PasswordHash, r.Header.Get("X-Drop-Password")) {
		a.loginRL.allow(key)
		a.accountRL.allow(dropKey)
		return &apiError{Code: 401, Msg: "wrong password", Data: map[string]any{"password_required": true}}
	}
	return nil
}

func (a *App) handleUnlockDrop(w http.ResponseWriter, r *http.Request) error {
	d, err := a.publicDrop(a.db, r.PathValue("slug"))
	if err != nil {
		return err
	}
	if err := a.checkDropPassword(r, d); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"ok": true, "description": d.Description})
}

func (a *App) handleCreateSubmission(w http.ResponseWriter, r *http.Request) error {
	ip := a.clientIP(r)
	if !a.publicRL.allow("sub:" + ip) {
		return errf(429, "too many uploads from your address, try again later")
	}
	if err := a.requireStorage(); err != nil {
		return err
	}
	var body struct {
		Name    string      `json:"name"`
		Email   string      `json:"email"`
		Message string      `json:"message"`
		Files   []uploadReq `json:"files"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Email = strings.TrimSpace(body.Email)
	body.Message = strings.TrimSpace(body.Message)
	total, err := a.validateSizes(body.Files)
	if err != nil {
		return err
	}

	tx, err := a.db.Begin() // BEGIN IMMEDIATE: limit checks below are race-free
	if err != nil {
		return err
	}
	defer tx.Rollback()
	d, err := a.publicDrop(tx, r.PathValue("slug"))
	if err != nil {
		return err
	}
	if reason := d.closedReason(); reason != "" {
		return errf(410, "%s", reason)
	}
	if err := a.checkDropPassword(r, d); err != nil {
		return err
	}
	if len(body.Name) > 100 || len(body.Email) > 200 || len(body.Message) > 2000 {
		return errf(400, "name, email or message is too long")
	}
	if d.RequireName && body.Name == "" {
		return errf(400, "please enter your name")
	}
	if body.Email != "" || d.RequireEmail {
		if _, err := mail.ParseAddress(body.Email); err != nil {
			return errf(400, "please enter a valid email address")
		}
	}
	if !d.AllowMessage {
		body.Message = ""
	}
	if d.MaxFiles > 0 && int64(len(body.Files)) > d.MaxFiles {
		return errf(400, "you can send at most %d files at once", d.MaxFiles)
	}
	for _, f := range body.Files {
		if d.MaxFileSize > 0 && f.Size > d.MaxFileSize {
			return errf(413, "%s is too large (max %s per file)", sanitizeName(f.Name), size.Format(d.MaxFileSize))
		}
		if !typeAllowed(d.AllowedTypes, f.Name) {
			return errf(415, "%s: this file type isn't accepted", sanitizeName(f.Name))
		}
	}
	if d.MaxTotalSize > 0 && d.BytesReceived+total > d.MaxTotalSize {
		return errf(413, "these files are too large: only %s of space left in this drop", size.Format(max(0, d.MaxTotalSize-d.BytesReceived)))
	}
	if err := checkQuota(tx, d.UserID, total); err != nil {
		return errf(413, "the owner of this drop is out of storage space")
	}

	dest, err := a.ensureDropFolder(tx, d.ID)
	if err != nil {
		return err
	}
	if d.Subfolders {
		label := time.Now().Format("2006-01-02 15.04")
		if body.Name != "" {
			label += " — " + body.Name
		} else if body.Email != "" {
			label += " — " + body.Email
		}
		name, err := uniqueName(tx, d.UserID, dest, sanitizeName(label))
		if err != nil {
			return err
		}
		sub := newID()
		if _, err := tx.Exec(`INSERT INTO folders(id, user_id, parent_id, name, created_at) VALUES(?,?,?,?,?)`, sub, d.UserID, dest, name, now()); err != nil {
			return err
		}
		dest = sub
	}
	if d.HideIP {
		ip = ""
	}
	subID, subToken := newID(), randToken(24)
	if _, err := tx.Exec(`INSERT INTO submissions(id, drop_id, token_hash, folder_id, name, email, message, ip, created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		subID, d.ID, hashToken(subToken), dest, body.Name, body.Email, body.Message, ip, now()); err != nil {
		return err
	}
	slots := make([]*uploadSlot, 0, len(body.Files))
	for _, f := range body.Files {
		s, err := a.createUploadSlot(tx, d.UserID, dest, d.ID, subID, sanitizeName(f.Name), f.Size, d.privacy)
		if err != nil {
			return err
		}
		slots = append(slots, s)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"submission_id": subID, "token": subToken, "uploads": slots, "chunk_size": a.settings().ChunkSize})
}

func (a *App) handleFinishSubmission(w http.ResponseWriter, r *http.Request) error {
	var hash, status string
	var count int64
	err := a.db.QueryRow(`SELECT token_hash, file_count, status FROM submissions WHERE id=?`, r.PathValue("id")).Scan(&hash, &count, &status)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !tokenMatches(r.Header.Get("X-Submission-Token"), hash)) {
		return errNotFound
	} else if err != nil {
		return err
	}
	if _, err := a.db.Exec(`UPDATE submissions SET status='complete' WHERE id=?`, r.PathValue("id")); err != nil {
		return err
	}
	// release reservations for anything that wasn't uploaded
	if _, err := a.db.Exec(`DELETE FROM uploads WHERE submission_id=?`, r.PathValue("id")); err != nil {
		return err
	}
	if status != "complete" && count > 0 {
		a.submissionReceived(r, r.PathValue("id"))
	}
	return writeJSON(w, 200, map[string]any{"ok": true, "files": count})
}

// submissionReceived runs once per finished drop upload that delivered files.
// r is nil when the cleanup job finishes an upload whose page was closed.
func (a *App) submissionReceived(r *http.Request, subID string) {
	res, err := a.db.Exec(`UPDATE submissions SET notified=1 WHERE id=? AND notified=0`, subID)
	if err != nil {
		log.Printf("submission %s: %v", subID, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return
	}
	var owner, title, name, email string
	var files, size int64
	var hideIP bool
	err = a.db.QueryRow(`SELECT d.user_id, d.title, s.name, s.email, s.file_count, s.total_size, d.hide_ip
		FROM submissions s JOIN drops d ON d.id = s.drop_id WHERE s.id=?`, subID).Scan(&owner, &title, &name, &email, &files, &size, &hideIP)
	if err != nil {
		log.Printf("submission %s: %v", subID, err)
		return
	}
	from := name
	if from == "" {
		from = email
	}
	a.logEvent(r, Event{Owner: owner, Kind: "drop_upload", Target: title, NoIP: hideIP, Detail: map[string]any{"files": files, "size": size, "from": from}})
	a.notifyDrop(r, subID)
}

func detectMimeByName(name string) string {
	return detectMime(nil, name)
}
