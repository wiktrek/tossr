package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type Share struct {
	Rights       map[string]grant `json:"rights"`
	effective    grant
	rawRights    string
	Viewers      []string       `json:"viewers,omitempty"`
	Bandwidth    int64          `json:"bandwidth"`
	Watermark    string         `json:"watermark"`
	Daily        map[string]int `json:"daily,omitempty"`
	Recipients   []string       `json:"recipients"`
	accounts     map[string]string
	viewer       string
	ID           string `json:"id"`
	Token        string `json:"token"`
	UserID       string `json:"-"`
	Title        string `json:"title"`
	Message      string `json:"message"`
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

const shareCols = `s.bandwidth,s.watermark,s.id, s.token, s.user_id, COALESCE(s.file_id,''), COALESCE(s.folder_id,''), s.password_hash, s.expires_at,
	s.max_downloads, s.downloads, s.created_at, COALESCE((SELECT name FROM files WHERE id=s.file_id),(SELECT name FROM folders WHERE id=s.folder_id),''),
	s.allow_upload, s.strip_metadata, s.random_names, s.hide_ip, s.log_downloads, s.title, s.message, s.recipients,s.rights`

func scanShare(sc interface{ Scan(...any) error }) (*Share, error) {
	s := &Share{Recipients: []string{}}
	var raw string
	err := sc.Scan(&s.Bandwidth, &s.Watermark, &s.ID, &s.Token, &s.UserID, &s.FileID, &s.FolderID, &s.PasswordHash, &s.ExpiresAt, &s.MaxDownloads, &s.Downloads, &s.CreatedAt, &s.TargetName,
		&s.AllowUpload, &s.StripMetadata, &s.RandomNames, &s.HideIP, &s.LogDownloads, &s.Title, &s.Message, &raw, &s.rawRights)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal([]byte(raw), &s.accounts); err != nil || s.accounts == nil {
		return nil, errors.New("invalid share recipients")
	}
	if json.Unmarshal([]byte(s.rawRights), &s.Rights) != nil || s.Rights == nil {
		return nil, errors.New("invalid grants")
	}
	for _, name := range s.accounts {
		s.Recipients = append(s.Recipients, name)
	}
	sort.Strings(s.Recipients)
	s.HasPassword = s.PasswordHash != ""
	return s, err
}

func (a *App) handleListShares(w http.ResponseWriter, r *http.Request, u *User) error {
	q := `SELECT ` + shareCols + ` FROM shares s WHERE s.user_id=?`
	args := []any{u.ID}
	if f := r.URL.Query().Get("file_id"); f != "" {
		if r.URL.Query().Get("parents") == "1" {
			q += ` AND (s.file_id=? OR s.folder_id IN (WITH RECURSIVE ancestors(id) AS (
 SELECT folder_id FROM files WHERE id=? AND user_id=? AND private=0 UNION SELECT parent_id FROM folders JOIN ancestors ON folders.id=ancestors.id WHERE folders.private=0
 ) SELECT id FROM ancestors))`
			args = append(args, f, f, u.ID)
		} else {
			q += ` AND s.file_id=?`
			args = append(args, f)
		}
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
	if err := rows.Err(); err != nil {
		return err
	}
	if r.URL.Query().Get("parents") == "1" && r.URL.Query().Get("file_id") != "" {
		for _, s := range out {
			if err := a.shareViewers(s); err != nil {
				return err
			}
		}
	}
	if r.URL.Query().Get("history") == "1" {
		byID := map[string]*Share{}
		for _, s := range out {
			s.Daily = map[string]int{}
			byID[s.ID] = s
		}
		days, err := a.db.Query(`SELECT share_id,day,d.downloads FROM share_daily d JOIN shares s ON s.id=d.share_id WHERE user_id=? AND day>=date('now','-29 days')`, u.ID)
		if err != nil {
			return err
		}
		defer days.Close()
		for days.Next() {
			var id, day string
			var n int
			if err := days.Scan(&id, &day, &n); err != nil {
				return err
			}
			if s := byID[id]; s != nil {
				s.Daily[day] = n
			}
		}
		if err := days.Err(); err != nil {
			return err
		}
	}
	return writeJSON(w, 200, out)
}

func (a *App) handleSaveShare(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct {
		Rights       map[string]grant `json:"rights"`
		Bandwidth    int64            `json:"bandwidth"`
		Watermark    string           `json:"watermark"`
		Replacement  string           `json:"replacement_id"`
		Recipients   *[]string        `json:"recipients"`
		Title        string           `json:"title"`
		Message      string           `json:"message"`
		FileID       string           `json:"file_id"`
		FolderID     string           `json:"folder_id"`
		Password     *string          `json:"password"`
		ExpiresAt    int64            `json:"expires_at"`
		MaxDownloads int64            `json:"max_downloads"`
		AllowUpload  bool             `json:"allow_upload"`
		LogDownloads *bool            `json:"log_downloads"` // default on
		privacy
	}
	if err := requirePerm(u, "share"); err != nil {
		return err
	}
	var current *Share
	if r.Method == http.MethodPatch {
		var err error
		current, err = scanShare(a.db.QueryRow(`SELECT `+shareCols+` FROM shares s WHERE s.id=? AND s.user_id=?`, r.PathValue("id"), u.ID))
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		body.FileID, body.FolderID = current.FileID, current.FolderID
		body.Bandwidth, body.Watermark = current.Bandwidth, current.Watermark
		body.Title, body.Message = current.Title, current.Message
		body.ExpiresAt, body.MaxDownloads = current.ExpiresAt, current.MaxDownloads
		body.AllowUpload, body.privacy = current.AllowUpload, current.privacy
		body.LogDownloads = &current.LogDownloads
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if current != nil && (current.FileID != body.FileID || current.FolderID != body.FolderID) {
		return errf(400, "cannot change the share target")
	}
	if body.Replacement != "" {
		if current == nil || current.FileID == "" {
			return errf(400, "only file links can be replaced")
		}
		body.FileID = body.Replacement
	}
	if body.Bandwidth < 0 || body.Bandwidth > 1000000000 || utf8.RuneCountInString(body.Watermark) > 80 {
		return errf(400, "invalid bandwidth or watermark")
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
	body.Title = strings.TrimSpace(body.Title)
	body.Message = strings.TrimSpace(body.Message)
	if utf8.RuneCountInString(body.Title) > 120 || utf8.RuneCountInString(body.Message) > 1000 {
		return errf(400, "share title or message is too long")
	}
	if body.ExpiresAt != 0 && body.ExpiresAt <= now() && (current == nil || current.ExpiresAt != body.ExpiresAt) {
		return errf(400, "choose a future expiry")
	}
	if body.MaxDownloads < 0 || body.ExpiresAt < 0 || (body.Password != nil && len(*body.Password) > 72) {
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
	if body.Password != nil && *body.Password != "" {
		var err error
		if pw, err = hashPassword(*body.Password); err != nil {
			return err
		}
	}
	// Resolve names once. Reusing a deleted username must never restore access.
	accounts := map[string]string{}
	if body.Recipients != nil {
		if len(*body.Recipients) > 50 {
			return errf(400, "choose up to 50 accounts")
		}
		for _, name := range *body.Recipients {
			var uid, canonical string
			query := "SELECT id,username FROM users WHERE username=? AND disabled=0"
			if strings.HasPrefix(name, "@") {
				query = "SELECT '@'||id,'@'||name FROM teams WHERE name=?"
				name = name[1:]
			}
			err := a.db.QueryRow(query, strings.TrimSpace(name)).Scan(&uid, &canonical)
			if errors.Is(err, sql.ErrNoRows) {
				return errf(400, "check the recipient usernames")
			}
			if err != nil {
				return err
			}
			accounts[uid] = canonical
		}
	}
	if body.Recipients == nil && current != nil {
		accounts = current.accounts
	}
	rights := map[string]grant{}
	for id, name := range accounts {
		if current != nil && current.accounts[id] == name {
			if g, ok := current.Rights[name]; ok {
				rights[name] = g
			}
		}
		if body.Rights != nil {
			found := false
			for input, g := range body.Rights {
				if strings.EqualFold(input, name) {
					if found || (!g.View && (!g.Upload || !body.AllowUpload || g.Download || g.Edit || g.Delete || g.Reshare)) {
						return errf(400, "choose view or upload-only access")
					}
					rights[name] = g
					found = true
				}
			}
			if !found {
				return errf(400, "missing recipient permissions")
			}
		}
	}
	grants, _ := json.Marshal(rights)
	raw, _ := json.Marshal(accounts)
	id, event := "", "share_created"
	if current != nil {
		id, event = current.ID, "share_updated"
		// Omitted passwords stay untouched, including concurrent password changes.
		result, err := a.db.Exec(`UPDATE shares SET rights=CASE WHEN ? THEN ? ELSE rights END, bandwidth=?,watermark=?,file_id=COALESCE(NULLIF(?,''),file_id),recipients=CASE WHEN ? THEN ? ELSE recipients END, title=?, message=?, expires_at=?, max_downloads=?, allow_upload=?, strip_metadata=?, random_names=?, hide_ip=?, log_downloads=?,
 password_hash=CASE WHEN ? THEN ? ELSE password_hash END WHERE id=? AND user_id=?`,
			body.Recipients != nil || body.Rights != nil, string(grants), body.Bandwidth, body.Watermark, body.Replacement, body.Recipients != nil, string(raw), body.Title, body.Message, body.ExpiresAt, body.MaxDownloads, body.AllowUpload, body.StripMetadata, body.RandomNames, body.HideIP, logDownloads, body.Password != nil, pw, id, u.ID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return errNotFound
		}
	} else {
		id = newID()
		token := randString(16)
		if _, err := a.db.Exec(`INSERT INTO shares(rights,bandwidth,watermark,id, token, user_id, file_id, folder_id, password_hash, expires_at, max_downloads, allow_upload,
		strip_metadata, random_names, hide_ip, log_downloads, created_at, title, message, recipients)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, string(grants), body.Bandwidth, body.Watermark, id, token, u.ID, nullable(body.FileID), nullable(body.FolderID), pw, body.ExpiresAt, body.MaxDownloads,
			body.AllowUpload, body.StripMetadata, body.RandomNames, body.HideIP, logDownloads, now(), body.Title, body.Message, string(raw)); err != nil {
			return err
		}
	}
	s, err := scanShare(a.db.QueryRow(`SELECT `+shareCols+` FROM shares s WHERE s.id=? AND s.user_id=?`, id, u.ID))
	if err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: event, Target: s.TargetName, Detail: map[string]any{"log_downloads": s.LogDownloads, "share_id": s.ID, "recipients": s.Recipients, "rights": s.Rights, "allow_upload": s.AllowUpload, "password_protected": s.HasPassword, "expires_at": s.ExpiresAt}})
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

// Changing a link password invalidates previously issued unlock keys.
func (s *Share) unlockSubject() string { return "share:" + s.Token + ":" + s.PasswordHash }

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
	s.effective = grant{View: true, Download: true, Upload: s.AllowUpload}
	if len(s.accounts) > 0 {
		viewer, err := a.sessionUser(r)
		if err != nil {
			return nil, err
		}
		if viewer == nil || viewer.MustChangePassword || viewer.MFA != "" {
			return nil, errf(403, "Sign in with an invited account, then reopen this link.")
		}
		if !a.applyGrant(s, viewer) {
			if a.publicRL.allow("denied:" + viewer.ID) {
				a.logEvent(r, Event{Owner: s.UserID, Kind: "share_denied", NoIP: s.HideIP, Detail: map[string]any{"share_id": s.ID, "account_id": viewer.ID}})
			}
			return nil, errf(403, "This account does not have access to this link.")
		}
		s.viewer = viewer.ID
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
	if s.HasPassword && !a.verifyKey(s.unlockSubject(), r.URL.Query().Get("k")) {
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
	return scopedFiles(a.db, s.UserID, s.FolderID, true)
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
	if !s.effective.View {
		files = []*File{}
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
		"rights": s.effective, "name": s.TargetName, "title": s.Title, "message": s.Message, "type": kind, "owner": owner, "files": files, "total_size": total,
		"expires_at": s.ExpiresAt, "watermark": s.Watermark, "limited": s.MaxDownloads > 0, "downloads_left": left, "allow_upload": s.AllowUpload,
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
		if folder != s.FolderID {
			var n int
			if err := tx.QueryRow(`WITH RECURSIVE visible(id) AS (SELECT ? UNION SELECT f.id FROM folders f JOIN visible v ON f.parent_id=v.id WHERE f.private=0) SELECT count(*) FROM visible WHERE id=?`, s.FolderID, folder).Scan(&n); err != nil || n == 0 {
				return errf(403, "folder is private")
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
		a.logEvent(r, Event{Actor: s.viewer, Owner: s.UserID, Kind: "share_password_failed", NoIP: s.HideIP, Detail: map[string]any{"share_id": s.ID}})
		return errf(401, "wrong password")
	}
	return writeJSON(w, 200, map[string]any{"key": a.signKey(s.unlockSubject(), 12*time.Hour)})
}

// countDownload counts a download of what (a file name, or the zip) and, unless
// the link opted out, logs it. The count is kept either way: limits depend on it.
func (a *App) countDownload(r *http.Request, s *Share, what string) error {
	if r.Method == "HEAD" || (s.MaxDownloads == 0 && !freshDownload(r)) {
		return nil
	}
	result, err := a.db.Exec(`UPDATE shares SET downloads=downloads+1 WHERE id=? AND (max_downloads=0 OR downloads<max_downloads)`, s.ID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errf(410, "Download limit reached.")
	}
	if s.LogDownloads {
		a.logEvent(r, Event{Actor: s.viewer, NoIP: s.HideIP, Owner: s.UserID, Kind: "share_download", Target: what,
			Detail: map[string]any{"link": s.TargetName, "agent": describeAgent(r.UserAgent())}})
	}
	return nil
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
			inline := s.MaxDownloads == 0 && r.URL.Query().Get("inline") == "1"
			var beforeSend func() error
			if !s.effective.View {
				return errNotFound
			}
			if _, previewable := inlineSafe(f.Mime); !inline || (!previewable && r.URL.Query().Get("archive") != "1") {
				if !s.effective.Download {
					return errf(403, "download not permitted")
				}
				beforeSend = func() error { return a.countDownload(r, s, f.Name) }
			}
			if s.MaxDownloads > 0 {
				// A limited transfer must deliver the entire file in its one request.
				r = r.Clone(r.Context())
				for _, key := range []string{"Range", "If-Range", "If-Modified-Since", "If-None-Match", "If-Match", "If-Unmodified-Since"} {
					r.Header.Del(key)
				}
			}
			writer, release := a.limitShare(w, r, s)
			defer release()
			return a.serveCheckedFile(writer, r, f, inline, beforeSend)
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
			writer, release := a.limitShare(w, r, s)
			defer release()
			if !s.effective.View {
				return errNotFound
			}
			return a.serveThumb(writer, r, f)
		}
	}
	return errNotFound
}

func (a *App) handlePublicShareZip(w http.ResponseWriter, r *http.Request) error {
	s, err := a.openShare(r)
	if err != nil {
		return err
	}
	if !s.effective.Download || !s.effective.View {
		return errf(403, "download not permitted")
	}
	files, err := a.shareFiles(s)
	if err != nil {
		return err
	}
	if err := a.requireStorage(); err != nil {
		return err
	}
	if err := a.countDownload(r, s, s.TargetName+".zip"); err != nil {
		return err
	}
	writer, release := a.limitShare(w, r, s)
	defer release()
	return a.serveZip(writer, s.TargetName, files)
}
