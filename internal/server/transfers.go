package server

import (
	"log"
	"net/http"
)

func (a *App) downloadTransfer(w http.ResponseWriter, r *http.Request) error {
	token := r.PathValue("token")
	var owner string
	var once bool
	if err := a.db.QueryRow("SELECT user_id,once_only FROM transfers WHERE token=? AND expires>? AND used=0", token, now()).Scan(&owner, &once); err != nil || !ownerActive(a.db, owner, "share") {
		return errNotFound
	}
	files, err := queryFiles(a.db, "SELECT "+fileCols+" FROM files WHERE transfer=? AND user_id=?", token, owner)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errNotFound
	}
	if err := a.requireStorage(); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	if once {
		if r.Method == http.MethodHead {
			return nil
		}
		res, err := a.db.Exec("UPDATE transfers SET used=1 WHERE token=? AND used=0 AND expires>?", token, now())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errNotFound
		}
		r.Header.Del("Range")
	}
	if len(files) == 1 {
		return a.serveFile(w, r, files[0], false)
	}
	return a.serveZip(w, "Transfer", files)
}

func (a *App) expireTransfers() {
	if a.requireStorage() != nil {
		return
	}
	cutoff := now()
	tx, err := a.db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	rows, err := tx.Query(`WITH expired AS (SELECT token FROM transfers WHERE expires<=?)
        SELECT id FROM files WHERE transfer IN expired
        UNION ALL SELECT item FROM bin_sources WHERE transfer IN expired`, cutoff)
	if err != nil {
		log.Print(err)
		return
	}
	var ids []string
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return
		}
		ids = append(ids, id)
	}
	if rows.Err() != nil {
		return
	}
	if _, err := tx.Exec(`DELETE FROM bin WHERE id IN (SELECT item FROM bin_sources WHERE transfer IN
        (SELECT token FROM transfers WHERE expires<=?))`, cutoff); err != nil {
		log.Print(err)
		return
	}
	if _, err := tx.Exec("DELETE FROM transfers WHERE expires<=?", cutoff); err != nil {
		log.Print(err)
		return
	}
	if err := tx.Commit(); err != nil {
		log.Print(err)
		return
	}
	a.removeBlobs(ids)
}
