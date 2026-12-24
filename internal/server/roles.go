package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Perms are feature permissions granted through a role. Admins have all of them.
type Perms struct {
	Upload      bool `json:"upload"`       // upload files into their own storage
	Organize    bool `json:"organize"`     // create folders, rename and move
	Delete      bool `json:"delete"`       // delete files and folders
	Drops       bool `json:"drops"`        // create and run drop links
	Webhooks    bool `json:"webhooks"`     // let the server call URLs when a drop receives files
	Share       bool `json:"share"`        // create public share links
	ShareUpload bool `json:"share_upload"` // share links that accept uploads
	WebDAV      bool `json:"webdav"`       // mount storage over WebDAV
}

var allPerms = Perms{true, true, true, true, true, true, true, true}

// permNames maps a permission key to the field and a phrase for error messages.
var permNames = map[string]struct {
	get  func(*Perms) bool
	verb string
}{
	"upload":       {func(p *Perms) bool { return p.Upload }, "upload files"},
	"organize":     {func(p *Perms) bool { return p.Organize }, "create, rename or move folders and files"},
	"delete":       {func(p *Perms) bool { return p.Delete }, "delete files"},
	"drops":        {func(p *Perms) bool { return p.Drops }, "create drops"},
	"webhooks":     {func(p *Perms) bool { return p.Webhooks }, "set up webhooks"},
	"share":        {func(p *Perms) bool { return p.Share }, "create share links"},
	"share_upload": {func(p *Perms) bool { return p.ShareUpload }, "create share links that accept uploads"},
	"webdav":       {func(p *Perms) bool { return p.WebDAV }, "use WebDAV"},
}

type Role struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Perms        Perms  `json:"perms"`
	MaxShareDays int    `json:"max_share_days"` // longest allowed share link lifetime, 0 = no limit
	Users        int    `json:"users"`
	CreatedAt    int64  `json:"created_at"`
}

func scanRole(s interface{ Scan(...any) error }) (*Role, error) {
	r := &Role{}
	var perms string
	if err := s.Scan(&r.ID, &r.Name, &perms, &r.MaxShareDays, &r.CreatedAt, &r.Users); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(perms), &r.Perms)
	return r, nil
}

const roleSelect = `SELECT id, name, perms, max_share_days, created_at,
	(SELECT COUNT(*) FROM users WHERE role_id=roles.id AND is_admin=0) FROM roles`

func listRoles(q querier) ([]*Role, error) {
	rows, err := q.Query(roleSelect + ` ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Role{}
	for rows.Next() {
		r, err := scanRole(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func getRole(q querier, id string) (*Role, error) {
	r, err := scanRole(q.QueryRow(roleSelect+` WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(404, "role not found")
	}
	return r, err
}

func insertRole(q querier, name string, p Perms, maxShareDays int) (string, error) {
	b, _ := json.Marshal(p)
	id := newID()
	_, err := q.Exec(`INSERT INTO roles(id, name, perms, max_share_days, created_at) VALUES(?,?,?,?,?)`, id, name, string(b), maxShareDays, now())
	return id, err
}

// ensureRoles creates the initial roles once, converting the per-user
// switches of older versions: everyone gets "Member" unless they had some
// permissions turned off, in which case they get a role matching what they had.
func (a *App) ensureRoles() error {
	var n int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM roles`).Scan(&n); err != nil || n > 0 {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	member, err := insertRole(tx, "Member", allPerms, 0)
	if err != nil {
		return err
	}
	if _, err := insertRole(tx, "Guest", Perms{}, 0); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT DISTINCT can_upload, can_drops, can_share FROM users WHERE NOT (can_upload AND can_drops AND can_share)`)
	if err != nil {
		return err
	}
	type combo struct{ up, drops, share bool }
	var combos []combo
	for rows.Next() {
		var c combo
		if err := rows.Scan(&c.up, &c.drops, &c.share); err != nil {
			rows.Close()
			return err
		}
		combos = append(combos, c)
	}
	rows.Close()
	if _, err := tx.Exec(`UPDATE users SET role_id=? WHERE role_id IS NULL`, member); err != nil {
		return err
	}
	for _, c := range combos {
		p := Perms{Upload: c.up, Organize: c.up, Delete: c.up, Drops: c.drops, Webhooks: c.drops, Share: c.share, ShareUpload: c.share && c.up}
		var parts []string
		for _, s := range []struct {
			on   bool
			name string
		}{{c.up, "upload"}, {c.drops, "drops"}, {c.share, "share"}} {
			if s.on {
				parts = append(parts, s.name)
			}
		}
		name := "Read only"
		if len(parts) > 0 {
			name = "Limited (" + strings.Join(parts, ", ") + ")"
		}
		id, err := insertRole(tx, name, p, 0)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE users SET role_id=? WHERE can_upload=? AND can_drops=? AND can_share=?`, id, c.up, c.drops, c.share); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// defaultRoleID is the role new accounts get: the one chosen in server
// settings, else "Member", else the oldest role.
func (a *App) defaultRoleID(q querier) (string, error) {
	if id := a.settings().DefaultRole; id != "" {
		if _, err := getRole(q, id); err == nil {
			return id, nil
		}
	}
	var id string
	err := q.QueryRow(`SELECT id FROM roles ORDER BY name='Member' DESC, created_at LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("no roles defined")
	}
	return id, err
}

type roleForm struct {
	Name         string `json:"name"`
	Perms        Perms  `json:"perms"`
	MaxShareDays int    `json:"max_share_days"`
}

func (f *roleForm) validate() error {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" || len(f.Name) > 40 {
		return errf(400, "role name is required (max 40 characters)")
	}
	if strings.EqualFold(f.Name, "admin") || strings.EqualFold(f.Name, "administrator") {
		return errf(400, "administrator is a built-in role")
	}
	if f.MaxShareDays < 0 || f.MaxShareDays > 3650 {
		return errf(400, "maximum link lifetime must be between 0 and 3650 days")
	}
	return nil
}

func roleUniqueErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return errf(409, "a role with that name already exists")
	}
	return err
}

func (a *App) handleListRoles(w http.ResponseWriter, r *http.Request, _ *User) error {
	roles, err := listRoles(a.db)
	if err != nil {
		return err
	}
	def, _ := a.defaultRoleID(a.db)
	return writeJSON(w, 200, map[string]any{"roles": roles, "default_role": def})
}

func (a *App) handleCreateRole(w http.ResponseWriter, r *http.Request, me *User) error {
	var f roleForm
	if err := readJSON(w, r, &f); err != nil {
		return err
	}
	if err := f.validate(); err != nil {
		return err
	}
	id, err := insertRole(a.db, f.Name, f.Perms, f.MaxShareDays)
	if err != nil {
		return roleUniqueErr(err)
	}
	a.logEvent(r, Event{Actor: me.ID, Kind: "role_created", Target: f.Name})
	role, err := getRole(a.db, id)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, role)
}

func (a *App) handleUpdateRole(w http.ResponseWriter, r *http.Request, me *User) error {
	var f roleForm
	if err := readJSON(w, r, &f); err != nil {
		return err
	}
	if err := f.validate(); err != nil {
		return err
	}
	role, err := getRole(a.db, r.PathValue("id"))
	if err != nil {
		return err
	}
	b, _ := json.Marshal(f.Perms)
	if _, err := a.db.Exec(`UPDATE roles SET name=?, perms=?, max_share_days=? WHERE id=?`, f.Name, string(b), f.MaxShareDays, role.ID); err != nil {
		return roleUniqueErr(err)
	}
	a.logEvent(r, Event{Actor: me.ID, Kind: "role_updated", Target: f.Name, Detail: map[string]any{"role_id": role.ID, "before": role.Perms, "after": f.Perms, "previous_days": role.MaxShareDays, "max_days": f.MaxShareDays}})
	if role, err = getRole(a.db, role.ID); err != nil {
		return err
	}
	return writeJSON(w, 200, role)
}

// DELETE /api/admin/roles/{id}?move_to=<role> — users of the role move to another one.
func (a *App) handleDeleteRole(w http.ResponseWriter, r *http.Request, me *User) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	role, err := getRole(tx, r.PathValue("id"))
	if err != nil {
		return err
	}
	def, err := a.defaultRoleID(tx)
	if err != nil {
		return err
	}
	if role.ID == def {
		return errf(400, "this is the default role for new users; choose another default first")
	}
	moveTo := r.URL.Query().Get("move_to")
	if moveTo == "" {
		moveTo = def
	}
	if moveTo == role.ID {
		return errf(400, "choose a different role for its users")
	}
	if _, err := getRole(tx, moveTo); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE users SET role_id=? WHERE role_id=?`, moveTo, role.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM roles WHERE id=?`, role.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: me.ID, Kind: "role_deleted", Target: role.Name, Detail: map[string]any{"users_moved": role.Users}})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

// roleByName finds a role for the CLI.
func roleByName(q querier, name string) (*Role, error) {
	var id string
	if err := q.QueryRow(`SELECT id FROM roles WHERE name=? COLLATE NOCASE`, name).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("no role named %q", name)
		}
		return nil, err
	}
	return getRole(q, id)
}
