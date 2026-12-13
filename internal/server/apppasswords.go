package server

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

// ---------- app passwords ----------

type AppPassword struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt int64  `json:"last_used_at"`
	LastIP     string `json:"last_ip"`
}

func (a *App) handleListAppPasswords(w http.ResponseWriter, r *http.Request, u *User) error {
	rows, err := a.db.Query(`SELECT id, name, created_at, last_used_at, last_ip FROM app_passwords WHERE user_id=? ORDER BY created_at DESC`, u.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*AppPassword{}
	for rows.Next() {
		p := &AppPassword{}
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt, &p.LastUsedAt, &p.LastIP); err != nil {
			return err
		}
		out = append(out, p)
	}
	return writeJSON(w, 200, out)
}

func (a *App) handleCreateAppPassword(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "webdav"); err != nil {
		return err
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		return errf(400, "give it a name, such as the device it's for")
	}
	if len(name) > 80 {
		return errf(400, "name is too long")
	}
	var n int
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM app_passwords WHERE user_id=?`, u.ID).Scan(&n)
	if n >= 50 {
		return errf(400, "too many app passwords; remove some you no longer use")
	}
	// 4 groups of 5 from an unambiguous alphabet: easy to type on a TV or phone
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	var sb strings.Builder
	for i, b := range raw {
		if i > 0 && i%5 == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(alphabet[int(b)%len(alphabet)])
	}
	pw := sb.String()
	p := &AppPassword{ID: newID(), Name: name, CreatedAt: now()}
	if _, err := a.db.Exec(`INSERT INTO app_passwords(id, user_id, name, token_hash, created_at) VALUES(?,?,?,?,?)`,
		p.ID, u.ID, p.Name, hashToken(pw), p.CreatedAt); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "app_password_created", Target: name})
	return writeJSON(w, 200, map[string]any{"app_password": p, "password": pw})
}

func (a *App) handleDeleteAppPassword(w http.ResponseWriter, r *http.Request, u *User) error {
	var name string
	err := a.db.QueryRow(`DELETE FROM app_passwords WHERE id=? AND user_id=? RETURNING name`, r.PathValue("id"), u.ID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	} else if err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "app_password_deleted", Target: name})
	return writeJSON(w, 200, map[string]any{"ok": true})
}

// davUser checks Basic credentials: username (or email) + app password.
func (a *App) davUser(r *http.Request) (*User, error) {
	login, pw, ok := r.BasicAuth()
	if !ok || login == "" || pw == "" {
		return nil, nil
	}
	pw = strings.ToLower(strings.TrimSpace(pw))
	var pid string
	u, err := scanUser(a.db.QueryRow(`SELECT `+userCols+`, p.id FROM app_passwords p JOIN users u ON u.id = p.user_id LEFT JOIN roles r ON r.id = u.role_id
		WHERE p.token_hash=? AND (u.username=? OR (u.email<>'' AND u.email=? COLLATE NOCASE)) AND u.disabled=0`,
		hashToken(pw), login, login), &pid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	_, _ = a.db.Exec(`UPDATE app_passwords SET last_used_at=?, last_ip=? WHERE id=? AND last_used_at < ?`, now(), a.clientIP(r), pid, now()-60)
	return u, nil
}
