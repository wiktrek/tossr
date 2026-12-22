package server

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"tossr/internal/size"
)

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
	d, err := getDropBySlug(q, slug)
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
		"brand": d.Brand, "title": d.Title, "owner": owner, "closed": d.closedReason(),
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
		s, err := a.createUploadSlot(tx, d.UserID, dest, d.ID, subID, sanitizeName(f.Name), f.Size, true, d.privacy)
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

func (a *App) receipt(w http.ResponseWriter, r *http.Request) error {
	var hash, decision string
	var count int
	err := a.db.QueryRow("SELECT token_hash,decision,file_count FROM submissions WHERE id=? AND status='complete'", r.PathValue("id")).Scan(&hash, &decision, &count)
	if err != nil || !tokenMatches(r.Header.Get("X-Submission-Token"), hash) {
		return errNotFound
	}
	w.Header().Set("Cache-Control", "no-store")
	return writeJSON(w, 200, map[string]any{"decision": decision, "files": count})
}
