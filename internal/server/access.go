package server

import "net/http"

// Never return recipient lists to invitees or bearer tokens to the admin inventory.
type accessLink struct {
	ID       string   `json:"id"`
	Owner    string   `json:"owner"`
	Name     string   `json:"name"`
	Token    string   `json:"token,omitempty"`
	Password bool     `json:"password"`
	Upload   bool     `json:"upload"`
	Expires  int64    `json:"expires"`
	Folder   bool     `json:"folder"`
	Files    []string `json:"files,omitempty"`
}

func (a *App) accessLinks(w http.ResponseWriter, r *http.Request, recipient string) error {
	public := recipient == ""
	rows, err := a.db.Query(`SELECT s.id,u.username,coalesce(f.name,d.name),s.token,s.password_hash<>'',s.allow_upload,s.expires_at,u.id,coalesce(s.folder_id,''),coalesce(s.file_id,''),u.is_admin OR coalesce(json_extract(r.perms,'$.share_upload'),0)
 FROM shares s JOIN users u ON u.id=s.user_id LEFT JOIN roles r ON r.id=u.role_id
 LEFT JOIN files f ON f.id=s.file_id LEFT JOIN folders d ON d.id=s.folder_id
 WHERE u.disabled=0 AND (u.is_admin OR json_extract(r.perms,'$.share'))
 AND (s.expires_at=0 OR s.expires_at>=?) AND (s.max_downloads=0 OR s.downloads<s.max_downloads)
 AND ((? AND s.recipients='{}') OR (NOT ? AND u.id<>? AND EXISTS (SELECT 1 FROM json_each(s.recipients) WHERE key=? OR key IN (SELECT '@'||team FROM team_users WHERE user_id=?))))
 ORDER BY s.created_at DESC`, now(), public, public, recipient, recipient, recipient)
	if err != nil {
		return err
	}
	defer rows.Close()
	links := []accessLink{}
	var targets []Share
	for rows.Next() {
		var l accessLink
		var s Share
		var upload bool
		if err := rows.Scan(&l.ID, &l.Owner, &l.Name, &l.Token, &l.Password, &l.Upload, &l.Expires, &s.UserID, &s.FolderID, &s.FileID, &upload); err != nil {
			return err
		}
		l.Upload = l.Upload && upload
		l.Folder = s.FolderID != ""
		if public {
			l.Token = ""
			targets = append(targets, s)
		}
		links = append(links, l)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !public {
		return writeJSON(w, 200, links)
	}
	for i := range targets {
		if !links[i].Folder {
			continue
		}
		files, err := a.shareFiles(&targets[i])
		if err != nil {
			return err
		}
		for _, f := range files {
			links[i].Files = append(links[i].Files, f.Path)
		}
	}
	var drops int
	if err := a.db.QueryRow("SELECT count(*) FROM drops WHERE active=1").Scan(&drops); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"links": links, "drops": drops})
}

func (a *App) handleIncoming(w http.ResponseWriter, r *http.Request, u *User) error {
	return a.accessLinks(w, r, u.ID)
}
func (a *App) handlePublicInventory(w http.ResponseWriter, r *http.Request, _ *User) error {
	return a.accessLinks(w, r, "")
}

func (a *App) handleEmergency(w http.ResponseWriter, r *http.Request, u *User) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	shares, err := tx.Exec("DELETE FROM shares WHERE recipients='{}'")
	if err != nil {
		return err
	}
	drops, err := tx.Exec("UPDATE drops SET active=0 WHERE active=1")
	if err != nil {
		return err
	}
	n, _ := shares.RowsAffected()
	m, _ := drops.RowsAffected()
	if err := tx.Commit(); err != nil {
		return err
	}
	detail := map[string]any{"shares": n, "drops": m}
	a.logEvent(r, Event{Actor: u.ID, Kind: "public_links_revoked", Detail: detail})
	return writeJSON(w, 200, detail)
}

func (a *App) handleOtherSessions(w http.ResponseWriter, r *http.Request, u *User) error {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return err
	}
	res, err := a.db.Exec("DELETE FROM sessions WHERE user_id=? AND token_hash<>?", u.ID, hashToken(c.Value))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	a.logEvent(r, Event{Actor: u.ID, Kind: "sessions_revoked", Detail: map[string]any{"count": n}})
	return writeJSON(w, 200, map[string]int64{"revoked": n})
}

// Count recent failures for each affected account without disclosing addresses.
func (a *App) handleAlerts(w http.ResponseWriter, r *http.Request, u *User) error {
	rows, err := a.db.Query(`SELECT coalesce(u.username,'Unknown account'),e.kind,count(*)
 FROM events e LEFT JOIN users u ON u.id=e.owner_id
 WHERE e.at>=? AND (? OR e.owner_id=?) AND e.kind IN ('login_failed','webdav_login_failed','share_denied','share_password_failed')
 GROUP BY e.owner_id,e.kind HAVING count(*)>=3 ORDER BY max(e.id) DESC LIMIT 20`, now()-600, u.IsAdmin, u.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	alerts := []map[string]any{}
	for rows.Next() {
		var name, kind string
		var n int
		if err := rows.Scan(&name, &kind, &n); err != nil {
			return err
		}
		alerts = append(alerts, map[string]any{"name": name, "kind": kind, "count": n})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return writeJSON(w, 200, alerts)
}
