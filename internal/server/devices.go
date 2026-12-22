package server

import "net/http"

type device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (a *App) registerDevice(w http.ResponseWriter, r *http.Request, u *User) error {
	id, secret := newID(), randToken(24)
	ttl := int64(86400)
	if r.URL.Query().Get("guest") == "1" {
		ttl = 600
	}
	_, err := a.db.Exec("INSERT INTO devices VALUES(?,?,?,?,?,?)", id, hashToken(secret), u.ID, "", 0, now()+ttl)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]string{"id": id, "secret": secret})
}

func (a *App) listDevices(w http.ResponseWriter, r *http.Request, u *User) error {
	rows, err := a.db.Query("SELECT id,name FROM devices WHERE user_id=? AND seen>? AND expires>?", u.ID, now()-20, now())
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []device{}
	for rows.Next() {
		var d device
		if err := rows.Scan(&d.ID, &d.Name); err != nil {
			return err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return writeJSON(w, 200, out)
}

func (a *App) sendDevice(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct{ Token string }
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	res, err := a.db.Exec(`UPDATE transfers SET device=?1 WHERE token=?2 AND user_id=?3 AND expires>?4 AND device IS NULL
 AND EXISTS(SELECT 1 FROM devices WHERE id=?1 AND user_id=?3 AND expires>?4 AND seen>?5)`, r.PathValue("id"), body.Token, u.ID, now(), now()-20)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errNotFound
	}
	return writeJSON(w, 200, true)
}

func (a *App) receiveDevice(w http.ResponseWriter, r *http.Request) error {
	var id string
	err := a.db.QueryRow("UPDATE devices SET seen=?,name=? WHERE secret=? AND expires>? RETURNING id", now(), describeAgent(r.UserAgent()), hashToken(r.Header.Get("X-Device-Key")), now()).Scan(&id)
	if err != nil {
		return errNotFound
	}
	rows, err := a.db.Query("SELECT token FROM transfers WHERE device=? AND used=0 AND expires>? ORDER BY rowid DESC LIMIT 50", id, now())
	if err != nil {
		return err
	}
	defer rows.Close()
	tokens := []string{}
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			return err
		}
		tokens = append(tokens, token)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return writeJSON(w, 200, tokens)
}
