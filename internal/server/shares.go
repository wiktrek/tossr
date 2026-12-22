package server

import (
	"database/sql"
	"errors"
	"net/http"
	"path"
	"strings"
	"time"
)

type Share struct {
	ID           string `json:"id"`
	Token        string `json:"token"`
	UserID       string `json:"-"`
	FileID       string `json:"file_id"`
	FolderID     string `json:"folder_id"`
	PasswordHash string `json:"-"`
	HasPassword  bool   `json:"has_password"`
	ExpiresAt    int64  `json:"expires_at"`
	MaxDownloads int64  `json:"max_downloads"`
	Downloads    int64  `json:"downloads"`
	CreatedAt    int64  `json:"created_at"`
	TargetName   string `json:"target_name"`
	AllowUpload  bool   `json:"allow_upload"`
	LogDownloads bool   `json:"log_downloads"` // add each download to the owner's activity
	privacy             // for uploads through the link
}

const shareCols = `s.id, s.token, s.user_id, COALESCE(s.file_id,''), COALESCE(s.folder_id,''), s.password_hash, s.expires_at,
	s.max_downloads, s.downloads, s.created_at, COALESCE((SELECT name FROM files WHERE id=s.file_id),(SELECT name FROM folders WHERE id=s.folder_id),''),
	s.allow_upload, s.strip_metadata, s.random_names, s.hide_ip, s.log_downloads`

func scanShare(sc interface{ Scan(...any) error }) (*Share, error) {
	s := &Share{}
	err := sc.Scan(&s.ID, &s.Token, &s.UserID, &s.FileID, &s.FolderID, &s.PasswordHash, &s.ExpiresAt, &s.MaxDownloads, &s.Downloads, &s.CreatedAt, &s.TargetName,
		&s.AllowUpload, &s.StripMetadata, &s.RandomNames, &s.HideIP, &s.LogDownloads)
	s.HasPassword = s.PasswordHash != ""
	return s, err
}

func (a *App) handleListShares(w http.ResponseWriter, r *http.Request, u *User) error {
	q := `SELECT ` + shareCols + ` FROM shares s WHERE s.user_id=?`
	args := []any{u.ID}
	if f := r.URL.Query().Get("file_id"); f != "" {
		q += ` AND s.file_id=?`
		args = append(args, f)
	}
	if f := r.URL.Query().Get("folder_id"); f != "" {
		q += ` AND s.folder_id=?`
		args = append(args, f)
	}
	rows, err := a.db.Query(q+` ORDER BY s.created_at DESC`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*Share{}
	for rows.Next() {
		s, err := scanShare(rows)
		if err != nil {
			return err
		}
		out = append(out, s)
	}
	return writeJSON(w, 200, out)
}

func (a *App) handleCreateShare(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct {
		FileID       string `json:"file_id"`
		FolderID     string `json:"folder_id"`
		Password     string `json:"password"`
		ExpiresAt    int64  `json:"expires_at"`
		MaxDownloads int64  `json:"max_downloads"`
		AllowUpload  bool   `json:"allow_upload"`
		LogDownloads *bool  `json:"log_downloads"` // default on
		privacy
	}
	if err := requirePerm(u, "share"); err != nil {
		return err
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if (body.FileID == "") == (body.FolderID == "") {
		return errf(400, "share either a file or a folder")
	}
	if body.FileID != "" {
		if _, err := a.getFile(u.ID, body.FileID); err != nil {
			return err
		}
	} else if _, err := getFolder(a.db, u.ID, body.FolderID); err != nil {
		return err
	}
	if body.MaxDownloads < 0 || body.ExpiresAt < 0 || len(body.Password) > 72 {
		return errf(400, "invalid share settings")
	}
	if body.AllowUpload {
		if body.FolderID == "" {
			return errf(400, "only folder links can accept uploads")
		}
		if err := requirePerm(u, "share_upload"); err != nil {
			return err
		}
	} else {
		body.privacy = privacy{}
	}
	if d := u.MaxShareDays; d > 0 && !u.IsAdmin {
		limit := now() + int64(d)*24*3600
		if body.ExpiresAt == 0 || body.ExpiresAt > limit+60 {
			return errf(400, "your role allows share links for at most %d days; choose an expiry", d)
		}
	}
	logDownloads := body.LogDownloads == nil || *body.LogDownloads
	pw := ""
	if body.Password != "" {
		var err error
		if pw, err = hashPassword(body.Password); err != nil {
			return err
		}
	}
	id, token := newID(), randString(16)
	if _, err := a.db.Exec(`INSERT INTO shares(id, token, user_id, file_id, folder_id, password_hash, expires_at, max_downloads, allow_upload,
		strip_metadata, random_names, hide_ip, log_downloads, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, token, u.ID, nullable(body.FileID), nullable(body.FolderID), pw, body.ExpiresAt, body.MaxDownloads,
		body.AllowUpload, body.StripMetadata, body.RandomNames, body.HideIP, logDownloads, now()); err != nil {
		return err
	}
	s, err := scanShare(a.db.QueryRow(`SELECT `+shareCols+` FROM shares s WHERE s.id=?`, id))
	if err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "share_created", Target: s.TargetName, Detail: map[string]any{"log_downloads": s.LogDownloads}})
	return writeJSON(w, 200, s)
}

func (a *App) handleDeleteShare(w http.ResponseWriter, r *http.Request, u *User) error {
	s, err := scanShare(a.db.QueryRow(`SELECT `+shareCols+` FROM shares s WHERE s.id=? AND s.user_id=?`, r.PathValue("id"), u.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	} else if err != nil {
		return err
	}
	if _, err := a.db.Exec(`DELETE FROM shares WHERE id=?`, s.ID); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "share_deleted", Target: s.TargetName})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------- public ----------

// openShare loads a share and checks expiry, limits and password key.
func (a *App) openShare(r *http.Request) (*Share, error) {
	s, err := scanShare(a.db.QueryRow(`SELECT `+shareCols+` FROM shares s WHERE s.token=?`, r.PathValue("token")))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(404, "This link doesn't exist or was removed.")
	} else if err != nil {
		return nil, err
	}
	if !ownerActive(a.db, s.UserID, "share") {
		return nil, errf(410, "This link is no longer available.")
	}
	if s.ExpiresAt > 0 && now() > s.ExpiresAt {
		return nil, errf(410, "This link has expired.")
	}
	if s.MaxDownloads > 0 && s.Downloads >= s.MaxDownloads {
		return nil, errf(410, "This link has reached its download limit.")
	}
	if s.AllowUpload && !ownerActive(a.db, s.UserID, "share_upload") {
		s.AllowUpload = false // the owner's role no longer allows it
	}
	if s.HasPassword && !a.verifyKey("share:"+s.Token, r.URL.Query().Get("k")) {
		return s, &apiError{Code: 401, Msg: "password required", Data: map[string]any{"password_required": true, "name": s.TargetName}}
	}
	return s, nil
}

func (a *App) shareFiles(s *Share) ([]*File, error) {
	if s.FileID != "" {
		f, err := a.getFile(s.UserID, s.FileID)
		if err != nil {
			return nil, err
		}
		return []*File{f}, nil
	}
	return subtreeFiles(a.db, s.UserID, s.FolderID)
}

func (a *App) handlePublicShare(w http.ResponseWriter, r *http.Request) error {
	s, err := a.openShare(r)
	if err != nil {
		return err
	}
	files, err := a.shareFiles(s)
	if err != nil {
		return err
	}
	var total int64
	for _, f := range files {
		total += f.Size
	}
	var owner string
	_ = a.db.QueryRow(`SELECT username FROM users WHERE id=?`, s.UserID).Scan(&owner)
	kind := "file"
	if s.FolderID != "" {
		kind = "folder"
	}
	left := int64(-1)
	if s.MaxDownloads > 0 {
		left = s.MaxDownloads - s.Downloads
	}
	resp := map[string]any{
		"name": s.TargetName, "type": kind, "owner": owner, "files": files, "total_size": total,
		"expires_at": s.ExpiresAt, "downloads_left": left, "allow_upload": s.AllowUpload,
	}
	if s.AllowUpload {
		st := a.settings()
		resp["chunk_size"], resp["parallel_uploads"], resp["max_file_size"] = st.ChunkSize, st.ParallelUploads, st.MaxFileSize
		resp["privacy"] = s.privacy
	}
	return writeJSON(w, 200, resp)
}

// POST /api/p/shares/{token}/uploads — visitors of an upload-enabled folder
// link add files to it (folder uploads keep their structure).
func (a *App) handlePublicShareUpload(w http.ResponseWriter, r *http.Request) error {
	if !a.publicRL.allow("shareup:" + a.clientIP(r)) {
		return errf(429, "too many uploads from your address, try again later")
	}
	s, err := a.openShare(r)
	if err != nil {
		return err
	}
	if !s.AllowUpload || s.FolderID == "" {
		return errf(403, "this link doesn't accept uploads")
	}
	if err := a.requireStorage(); err != nil {
		return err
	}
	var body struct {
		Files []uploadReq `json:"files"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	total, err := a.validateSizes(body.Files)
	if err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := getFolder(tx, s.UserID, s.FolderID); err != nil {
		return err
	}
	if err := checkQuota(tx, s.UserID, total); err != nil {
		return errf(413, "the owner of this link is out of storage space")
	}
	slots := make([]*uploadSlot, 0, len(body.Files))
	dirCache := map[string]string{"": s.FolderID}
	for _, f := range body.Files {
		folder := s.FolderID
		if dir := path.Dir(strings.Trim(path.Clean("/"+strings.ReplaceAll(f.Path, "\\", "/")), "/")); f.Path != "" && dir != "." && dir != "" {
			if folder, err = a.mkdirAll(tx, s.UserID, dir, dirCache); err != nil {
				return err
			}
		}
		slot, err := a.createUploadSlot(tx, s.UserID, folder, "", "", sanitizeName(f.Name), f.Size, true, s.privacy)
		if err != nil {
			return err
		}
		slots = append(slots, slot)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	detail := map[string]any{"files": len(body.Files), "size": total}
	if !s.HideIP {
		detail["agent"] = describeAgent(r.UserAgent())
	}
	a.logEvent(r, Event{Owner: s.UserID, Kind: "share_upload", Target: s.TargetName, NoIP: s.HideIP, Detail: detail})
	return writeJSON(w, 200, map[string]any{"uploads": slots, "chunk_size": a.settings().ChunkSize})
}

func (a *App) handleUnlockShare(w http.ResponseWriter, r *http.Request) error {
	s, err := a.openShare(r)
	if s == nil {
		return err
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	key, linkKey := "share:"+a.clientIP(r), "share-link:"+s.ID
	if a.loginRL.exceeded(key) || a.accountRL.exceeded(linkKey) {
		return errf(429, "too many attempts, try again later")
	}
	if !checkPassword(s.PasswordHash, body.Password) {
		a.loginRL.allow(key)
		a.accountRL.allow(linkKey)
		return errf(401, "wrong password")
	}
	return writeJSON(w, 200, map[string]any{"key": a.signKey("share:"+s.Token, 12*time.Hour)})
}

// countDownload counts a download of what (a file name, or the zip) and, unless
// the link opted out, logs it. The count is kept either way: limits depend on it.
func (a *App) countDownload(r *http.Request, s *Share, what string) {
	if !freshDownload(r) {
		return
	}
	_, _ = a.db.Exec(`UPDATE shares SET downloads=downloads+1 WHERE id=?`, s.ID)
	if s.LogDownloads {
		a.logEvent(r, Event{Owner: s.UserID, Kind: "share_download", Target: what,
			Detail: map[string]any{"link": s.TargetName, "agent": describeAgent(r.UserAgent())}})
	}
}

func (a *App) handlePublicShareFile(w http.ResponseWriter, r *http.Request) error {
	s, err := a.openShare(r)
	if err != nil {
		return err
	}
	files, err := a.shareFiles(s)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.ID == r.PathValue("file") {
			inline := r.URL.Query().Get("inline") == "1"
			if _, previewable := inlineSafe(f.Mime); !inline || (!previewable && r.URL.Query().Get("archive") != "1") {
				// ?inline=1 on a type that can't be previewed is an ordinary
				// download and must not get around the link's download limit
				a.countDownload(r, s, f.Name)
			}
			return a.serveFile(w, r, f, inline)
		}
	}
	return errNotFound
}

func (a *App) handlePublicShareThumb(w http.ResponseWriter, r *http.Request) error {
	s, err := a.openShare(r)
	if err != nil {
		return err
	}
	files, err := a.shareFiles(s)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.ID == r.PathValue("file") {
			return a.serveThumb(w, r, f)
		}
	}
	return errNotFound
}

func (a *App) handlePublicShareZip(w http.ResponseWriter, r *http.Request) error {
	s, err := a.openShare(r)
	if err != nil {
		return err
	}
	files, err := a.shareFiles(s)
	if err != nil {
		return err
	}
	a.countDownload(r, s, s.TargetName+".zip")
	return a.serveZip(w, s.TargetName, files)
}
