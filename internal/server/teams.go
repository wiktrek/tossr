package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

type grant struct {
	View     bool `json:"view"`
	Download bool `json:"download"`
	Upload   bool `json:"upload"`
	Edit     bool `json:"edit"`
	Delete   bool `json:"delete"`
	Reshare  bool `json:"reshare"`
}
type team struct {
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

func (a *App) teamRoutes(m *http.ServeMux) {
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		m.HandleFunc(method+" /api/admin/teams", a.admin(a.teams))
	}
	m.HandleFunc("POST /api/me/privacy", a.authed(a.itemPrivacy))
	m.HandleFunc("POST /api/p/shares/{token}/manage", a.authed(a.manageShared))
}
func (a *App) teams(w http.ResponseWriter, r *http.Request, u *User) error {
	if r.Method == "GET" {
		rows, err := a.db.Query("SELECT name,coalesce(username,'') FROM teams t LEFT JOIN team_users m ON m.team=t.id LEFT JOIN users u ON u.id=m.user_id ORDER BY name,username")
		if err != nil {
			return err
		}
		defer rows.Close()
		list := []team{}
		for rows.Next() {
			var name, user string
			if err := rows.Scan(&name, &user); err != nil {
				return err
			}
			if len(list) == 0 || list[len(list)-1].Name != name {
				list = append(list, team{name, []string{}})
			}
			if user != "" {
				p := &list[len(list)-1]
				p.Members = append(p.Members, user)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return writeJSON(w, 200, list)
	}
	var b team
	if err := readJSON(w, r, &b); err != nil {
		return err
	}
	if !regexp.MustCompile("^[A-Za-z0-9_-]{1,40}$").MatchString(b.Name) {
		return errf(400, "use letters, digits, hyphens or underscores")
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if r.Method == "DELETE" {
		if _, err = tx.Exec("DELETE FROM teams WHERE name=?", b.Name); err != nil {
			return err
		}
	} else {
		if _, err = tx.Exec("INSERT OR IGNORE INTO teams VALUES(?,?)", newID(), b.Name); err != nil {
			return err
		}
		var id string
		if err = tx.QueryRow("SELECT id FROM teams WHERE name=?", b.Name).Scan(&id); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM team_users WHERE team=?", id); err != nil {
			return err
		}
		for _, name := range b.Members {
			res, err := tx.Exec("INSERT OR IGNORE INTO team_users SELECT ?,id FROM users WHERE username=?", id, name)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return errf(400, "unknown or duplicate member")
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "team_changed", Target: b.Name, Detail: map[string]any{"method": r.Method, "members": b.Members}})
	return writeJSON(w, 200, true)
}
func (a *App) itemPrivacy(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "share"); err != nil {
		return err
	}
	var b struct {
		ID, Kind string
		Private  *bool
	}
	if err := readJSON(w, r, &b); err != nil {
		return err
	}
	if b.Kind != "files" && b.Kind != "folders" {
		return errNotFound
	}
	var flag bool
	if err := a.db.QueryRow("SELECT private FROM "+b.Kind+" WHERE user_id=? AND id=?", u.ID, b.ID).Scan(&flag); err != nil {
		return errNotFound
	}
	if b.Private != nil {
		flag = *b.Private
		if _, err := a.db.Exec("UPDATE "+b.Kind+" SET private=? WHERE user_id=? AND id=?", flag, u.ID, b.ID); err != nil {
			return err
		}
		a.logEvent(r, Event{Actor: u.ID, Kind: "inheritance_changed", Target: b.ID, Detail: map[string]any{"private": flag}})
	}
	return writeJSON(w, 200, flag)
}
func (a *App) applyGrant(s *Share, v *User) bool {
	if v.ID == s.UserID {
		return true
	}
	lookup := func(name string) grant {
		g, ok := s.Rights[name]
		if !ok {
			return grant{View: true, Download: true, Upload: true}
		}
		return g
	}
	var g grant
	if name, ok := s.accounts[v.ID]; ok {
		g = lookup(name)
	} else {
		for key, name := range s.accounts {
			if !strings.HasPrefix(key, "@") {
				continue
			}
			var n int
			if a.db.QueryRow("SELECT 1 FROM team_users WHERE team=? AND user_id=?", key[1:], v.ID).Scan(&n) != nil {
				continue
			}
			t := lookup(name)
			g = grant{g.View || t.View, g.Download || t.Download, g.Upload || t.Upload, g.Edit || t.Edit, g.Delete || t.Delete, g.Reshare || t.Reshare}
		}
	}
	g.Reshare = g.Reshare && v.can("share")
	g.Edit = g.Edit && v.can("organize") && ownerActive(a.db, s.UserID, "organize")
	g.Delete = g.Delete && v.can("delete") && ownerActive(a.db, s.UserID, "delete")
	s.effective = g
	s.AllowUpload = s.AllowUpload && g.Upload
	return g.View || g.Upload && s.AllowUpload
}
func (a *App) manageShared(w http.ResponseWriter, r *http.Request, u *User) error {
	s, err := a.openShare(r)
	if err != nil {
		return err
	}
	if s.viewer != u.ID || !s.effective.View {
		return errNotFound
	}
	var b struct{ Action, ID, Name string }
	if err = readJSON(w, r, &b); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw, rights string
	if err = tx.QueryRow("SELECT recipients,rights FROM shares WHERE id=?", s.ID).Scan(&raw, &rights); err != nil {
		return errNotFound
	}
	var current map[string]string
	if json.Unmarshal([]byte(raw), &current) != nil || len(current) != len(s.accounts) {
		return errf(409, "reload this link")
	}
	for id, name := range current {
		if name != s.accounts[id] {
			return errf(409, "reload this link")
		}
	}
	if rights != s.rawRights {
		return errf(409, "reload this link")
	}
	target := s.TargetName
	switch {
	case b.Action == "reshare" && s.effective.Reshare:
		var id, name string
		if tx.QueryRow("SELECT id,username FROM users WHERE username=? AND disabled=0", b.Name).Scan(&id, &name) != nil || len(current) >= 50 || current[id] != "" || id == s.UserID {
			return errf(400, "cannot add this account")
		}
		current[id] = name
		s.Rights[name] = grant{View: true}
		names, _ := json.Marshal(current)
		grants, _ := json.Marshal(s.Rights)
		_, err = tx.Exec("UPDATE shares SET recipients=?,rights=? WHERE id=?", string(names), string(grants), s.ID)
		target = name
	case b.Action == "edit" && s.effective.Edit, b.Action == "delete" && s.effective.Delete:
		var folder string
		if tx.QueryRow(`WITH RECURSIVE visible(id) AS (SELECT id FROM folders WHERE id=? AND user_id=? UNION SELECT f.id FROM folders f JOIN visible v ON f.parent_id=v.id WHERE f.private=0)
 SELECT name,coalesce(folder_id,'') FROM files WHERE id=? AND user_id=? AND (id=? OR (private=0 AND folder_id IN visible))`, s.FolderID, s.UserID, b.ID, s.UserID, s.FileID).Scan(&target, &folder) != nil {
			return errNotFound
		}
		if b.Action == "edit" {
			name, ex := uniqueName(tx, s.UserID, folder, sanitizeName(b.Name))
			if ex != nil {
				return ex
			}
			_, err = tx.Exec("UPDATE files SET name=? WHERE id=?", name, b.ID)
		} else {
			if _, err = tx.Exec(binFiles+"id=?1", b.ID, now(), s.UserID); err == nil {
				_, err = tx.Exec("DELETE FROM files WHERE id=?", b.ID)
			}
		}
	default:
		return errf(403, "operation not permitted")
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Owner: s.UserID, Kind: "share_" + b.Action, Target: target, Detail: map[string]any{"share_id": s.ID}})
	return writeJSON(w, 200, true)
}
