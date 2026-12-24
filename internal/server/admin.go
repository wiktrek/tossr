package server

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type adminUser struct {
	*User
	Used     int64 `json:"used"`
	Files    int64 `json:"files"`
	Drops    int64 `json:"drops"`
	Shares   int64 `json:"shares"`
	Sessions int64 `json:"sessions"`
}

func (a *App) handleAdminUsers(w http.ResponseWriter, r *http.Request, _ *User) error {
	rows, err := a.db.Query(`SELECT `+userCols+`,
		COALESCE((SELECT SUM(size) FROM files WHERE user_id=u.id),0) + COALESCE((SELECT SUM(size) FROM bin WHERE user_id=u.id),0),
		(SELECT COUNT(*) FROM files WHERE user_id=u.id),
		(SELECT COUNT(*) FROM drops WHERE user_id=u.id),
		(SELECT COUNT(*) FROM shares WHERE user_id=u.id),
		(SELECT COUNT(*) FROM sessions WHERE user_id=u.id AND expires_at > ?)
		FROM `+userJoin+` ORDER BY u.created_at`, now())
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*adminUser{}
	var total int64
	for rows.Next() {
		au := &adminUser{}
		if au.User, err = scanUser(rows, &au.Used, &au.Files, &au.Drops, &au.Shares, &au.Sessions); err != nil {
			return err
		}
		out = append(out, au)
		total += au.Used
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"users": out, "settings": a.settings(), "storage": a.storageInfo(), "total_used": total})
}

func (a *App) handleAdminCreateUser(w http.ResponseWriter, r *http.Request, me *User) error {
	var body NewUser
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	u, err := a.createUser(body)
	if err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: me.ID, Owner: u.ID, Kind: "user_created", Target: u.Username})
	return writeJSON(w, 200, u)
}

func getUser(q querier, id string) (*User, error) {
	u, err := scanUser(q.QueryRow(`SELECT `+userCols+` FROM `+userJoin+` WHERE u.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(404, "user not found")
	}
	return u, err
}

// otherActiveAdmins counts enabled admins other than id.
func otherActiveAdmins(q querier, id string) (int, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM users WHERE is_admin=1 AND disabled=0 AND id<>?`, id).Scan(&n)
	return n, err
}

func (a *App) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request, me *User) error {
	var body struct {
		Username           *string `json:"username"`
		DisplayName        *string `json:"display_name"`
		Email              *string `json:"email"`
		Password           *string `json:"password"`
		MustChangePassword *bool   `json:"must_change_password"`
		IsAdmin            *bool   `json:"is_admin"`
		Disabled           *bool   `json:"disabled"`
		Quota              *int64  `json:"quota"`
		RoleID             *string `json:"role_id"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	u, err := getUser(tx, r.PathValue("id"))
	if err != nil {
		return err
	}
	self := u.ID == me.ID
	losesAdmin := (body.IsAdmin != nil && !*body.IsAdmin && u.IsAdmin) || (body.Disabled != nil && *body.Disabled && u.IsAdmin)
	if self && body.Disabled != nil && *body.Disabled {
		return errf(400, "you can't disable your own account")
	}
	if self && body.IsAdmin != nil && !*body.IsAdmin {
		return errf(400, "you can't remove your own admin role")
	}
	if losesAdmin {
		if n, err := otherActiveAdmins(tx, u.ID); err != nil {
			return err
		} else if n == 0 {
			return errf(400, "this is the last active admin — promote someone else first")
		}
	}
	if body.Username != nil && *body.Username != u.Username {
		if err := validateUsername(*body.Username); err != nil {
			return err
		}
		u.Username = *body.Username
	}
	if err := patchProfile(u, body.DisplayName, body.Email); err != nil {
		return err
	}
	if body.MustChangePassword != nil {
		u.MustChangePassword = *body.MustChangePassword
	}
	if body.IsAdmin != nil {
		u.IsAdmin = *body.IsAdmin
	}
	if body.Disabled != nil {
		u.Disabled = *body.Disabled
	}
	if body.Quota != nil {
		u.Quota = max(0, *body.Quota)
	}
	if body.RoleID != nil && *body.RoleID != u.RoleID {
		if _, err := getRole(tx, *body.RoleID); err != nil {
			return err
		}
		u.RoleID = *body.RoleID
	}
	if _, err := tx.Exec(`UPDATE users SET username=?, display_name=?, email=?, must_change_password=?, is_admin=?, disabled=?,
		quota_bytes=?, role_id=? WHERE id=?`,
		u.Username, u.DisplayName, u.Email, u.MustChangePassword, u.IsAdmin, u.Disabled, u.Quota, nullable(u.RoleID), u.ID); err != nil {
		return uniqueErr(err)
	}
	if body.Password != nil {
		if err := validatePassword(*body.Password); err != nil {
			return err
		}
		h, err := hashPassword(*body.Password)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE users SET password_hash=? WHERE id=?`, h, u.ID); err != nil {
			return err
		}
	}
	// a new password or disabling signs the user out everywhere (except the admin's own session)
	if !self && (body.Password != nil || u.Disabled) {
		if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id=?`, u.ID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if u, err = getUser(a.db, u.ID); err != nil { // reload the role's permissions
		return err
	}
	var changed []string
	for k, set := range map[string]bool{"username": body.Username != nil, "profile": body.DisplayName != nil || body.Email != nil,
		"password": body.Password != nil, "role": body.IsAdmin != nil || body.RoleID != nil, "disabled": body.Disabled != nil,
		"quota": body.Quota != nil, "must_change_password": body.MustChangePassword != nil} {
		if set {
			changed = append(changed, k)
		}
	}
	sort.Strings(changed)
	a.logEvent(r, Event{Actor: me.ID, Owner: u.ID, Kind: "user_updated", Target: u.Username, Detail: map[string]any{"changed": changed}})
	return writeJSON(w, 200, u)
}

// POST /api/admin/users/{id}/reset-password — generates a temporary password
// the user must change on next login.
func (a *App) handleAdminResetPassword(w http.ResponseWriter, r *http.Request, me *User) error {
	u, err := getUser(a.db, r.PathValue("id"))
	if err != nil {
		return err
	}
	if u.ID == me.ID {
		return errf(400, "change your own password in Settings")
	}
	pw := randString(4) + "-" + randString(4) + "-" + randString(4)
	h, err := hashPassword(pw)
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`UPDATE users SET password_hash=?, must_change_password=1 WHERE id=?`, h, u.ID); err != nil {
		return err
	}
	_, _ = a.db.Exec(`DELETE FROM sessions WHERE user_id=?`, u.ID)
	a.logEvent(r, Event{Actor: me.ID, Owner: u.ID, Kind: "password_reset", Target: u.Username})
	return writeJSON(w, 200, map[string]any{"password": pw})
}

func (a *App) handleAdminUserSessions(w http.ResponseWriter, r *http.Request, _ *User) error {
	s, err := a.listSessions(r, r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, 200, s)
}

func (a *App) handleAdminRevokeSessions(w http.ResponseWriter, r *http.Request, me *User) error {
	q := `DELETE FROM sessions WHERE user_id=?`
	args := []any{r.PathValue("id")}
	if c, err := r.Cookie(sessionCookie); err == nil && r.PathValue("id") == me.ID {
		q += ` AND token_hash<>?` // keep the admin's current session
		args = append(args, hashToken(c.Value))
	}
	res, err := a.db.Exec(q, args...)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	a.logEvent(r, Event{Actor: me.ID, Owner: r.PathValue("id"), Kind: "sessions_revoked", Detail: map[string]any{"count": n}})
	return writeJSON(w, 200, map[string]any{"ok": true, "revoked": n})
}

func (a *App) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request, me *User) error {
	id := r.PathValue("id")
	if id == me.ID {
		return errf(400, "you can't delete yourself")
	}
	u, err := getUser(a.db, id)
	if err != nil {
		return err
	}
	if u.IsAdmin {
		if n, err := otherActiveAdmins(a.db, id); err != nil {
			return err
		} else if n == 0 {
			return errf(400, "you can't delete the last active admin")
		}
	}
	rows, err := a.db.Query(`SELECT id FROM files WHERE user_id=?1 UNION ALL SELECT id FROM bin WHERE user_id=?1 AND size IS NOT NULL`, id)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var fid string
		_ = rows.Scan(&fid)
		ids = append(ids, fid)
	}
	rows.Close()
	if _, err := a.db.Exec(`DELETE FROM users WHERE id=?`, id); err != nil {
		return err
	}
	a.removeBlobs(ids)
	a.logEvent(r, Event{Actor: me.ID, Owner: me.ID, Kind: "user_deleted", Target: u.Username, Detail: map[string]any{"files": len(ids)}})
	return writeJSON(w, 200, map[string]any{"ok": true, "deleted_files": len(ids)})
}

// ---------- background cleanup ----------

func (a *App) janitor(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	a.cleanup()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.cleanup()
		}
	}
}

func (a *App) cleanup() {
	a.expireTransfers()
	defer a.db.Exec(`PRAGMA optimize`) // refresh query planner statistics
	day := now() - 24*3600
	exec := func(q string, args ...any) {
		if _, err := a.db.Exec(q, args...); err != nil {
			log.Printf("cleanup: %v", err)
		}
	}
	exec(`DELETE FROM bin WHERE EXISTS(SELECT 1 FROM users WHERE id=bin.user_id AND trash_days>0 AND deleted<=?-86400*trash_days)`, now())
	for _, table := range []string{"notes", "comments"} {
		exec("DELETE FROM " + table + " WHERE item NOT IN (SELECT id FROM files UNION SELECT id FROM folders UNION SELECT id FROM bin)")
	}
	exec("DELETE FROM devices WHERE expires<=?", now())
	exec(`DELETE FROM sessions WHERE expires_at < ?`, now())
	exec(`DELETE FROM login_codes WHERE expires_at < ?`, now())
	exec(`DELETE FROM events WHERE at < ?`, a.settings().activityCutoff(time.Now()))
	exec(`DELETE FROM uploads WHERE max(touched,created_at) < ?`, now()-int64(a.settings().UploadHours)*3600)
	exec("DELETE FROM trusted_devices WHERE expires<=?", now())
	exec("DELETE FROM ceremonies WHERE expires<=?", now())
	// empty, abandoned drop submissions free up their slot (and their empty folder)
	rows, err := a.db.Query(`SELECT id, COALESCE(folder_id,'') FROM submissions WHERE file_count=0 AND created_at < ?
		AND NOT EXISTS (SELECT 1 FROM uploads WHERE submission_id=submissions.id)`, day)
	if err == nil {
		type pair struct{ id, folder string }
		var stale []pair
		for rows.Next() {
			var p pair
			_ = rows.Scan(&p.id, &p.folder)
			stale = append(stale, p)
		}
		rows.Close()
		for _, p := range stale {
			exec(`DELETE FROM submissions WHERE id=?`, p.id)
			if p.folder != "" {
				exec(`DELETE FROM folders WHERE id=?1 AND NOT EXISTS (SELECT 1 FROM files WHERE folder_id=?1)
					AND NOT EXISTS (SELECT 1 FROM folders WHERE parent_id=?1)
					AND NOT EXISTS (SELECT 1 FROM drops WHERE folder_id=?1)`, p.folder)
			}
		}
	}
	// uploads whose sender closed the page before finishing still get announced
	if rows, err := a.db.Query(`SELECT id FROM submissions WHERE notified=0 AND file_count>0 AND created_at < ?
		AND NOT EXISTS (SELECT 1 FROM uploads WHERE submission_id=submissions.id AND max(touched,created_at) >= ?)`, now()-3600, now()-3600); err == nil {
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			exec(`UPDATE submissions SET status='complete' WHERE id=?`, id)
			a.submissionReceived(nil, id)
		}
	}
	// orphaned blobs (e.g. crash between rename and commit) and temp files
	cutoff := time.Now().Add(-2 * time.Hour)
	sweep := func(dir, known string) {
		stmt, err := a.db.Prepare(known)
		if err != nil {
			log.Printf("cleanup: %v", err)
			return
		}
		defer stmt.Close()
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil || info.ModTime().After(cutoff) {
				return nil
			}
			var ok bool
			if err := stmt.QueryRow(d.Name()).Scan(&ok); err == nil && !ok {
				_ = os.Remove(p)
			}
			return nil
		})
	}
	// an unmounted share looks empty, a half-mounted one may look partial
	if a.stor.available.Load() {
		const knownFile = `SELECT EXISTS(SELECT 1 FROM files WHERE id=?1 UNION ALL SELECT 1 FROM bin WHERE id=?1)`
		sweep(a.stor.filesDir(), knownFile)
		sweep(a.stor.thumbsDir(), knownFile)
		sweep(a.stor.tmpDir(), `SELECT EXISTS(SELECT 1 FROM uploads WHERE id=?)`)
		a.backfillThumbs()
	}
}
