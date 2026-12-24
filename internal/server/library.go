package server

import (
	"archive/zip"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

const binFiles = "INSERT INTO bin SELECT id,user_id,?1,folder_id,name,created_at,private,?2,size,mime,thumb FROM files WHERE user_id=?3 AND "

func (a *App) library(w http.ResponseWriter, r *http.Request, u *User) error {
	var b struct {
		Action, ID, Text string
		Days             int
	}
	if e := readJSON(w, r, &b); e != nil {
		return e
	}
	id := u.ID
	list := func(q string, args ...any) error {
		rows, e := a.db.Query(q, args...)
		if e != nil {
			return e
		}
		defer rows.Close()
		cols, e := rows.Columns()
		if e != nil {
			return e
		}
		result := []map[string]any{}
		for rows.Next() {
			v := make([]any, len(cols))
			for i := range v {
				v[i] = new(any)
			}
			if e = rows.Scan(v...); e != nil {
				return e
			}
			row := map[string]any{}
			for i, k := range cols {
				row[k] = *(v[i].(*any))
			}
			result = append(result, row)
		}
		if e = rows.Err(); e != nil {
			return e
		}
		return writeJSON(w, 200, result)
	}
	switch b.Action {
	case "trash":
		return list(`SELECT b.batch id,b.name,b.deleted at,(SELECT total(size) FROM bin WHERE user_id=b.user_id AND batch=b.id) size FROM bin b WHERE b.user_id=? AND b.batch=b.id ORDER BY deleted DESC`, id)
	case "settings":
		return list("SELECT trash_days days FROM users WHERE id=?", id)
	case "days", "restore", "purge":
		if e := requirePerm(u, "delete"); e != nil {
			return e
		}
		if b.Action == "days" {
			if b.Days < 0 || b.Days > 3650 {
				return errf(400, "invalid retention")
			}
			if _, e := a.db.Exec("UPDATE users SET trash_days=? WHERE id=?", b.Days, id); e != nil {
				return e
			}
			break
		}
		if b.Action == "restore" {
			if e := requirePerm(u, "organize"); e != nil {
				return e
			}
		}
		if e := a.emptyBatch(id, b.ID, b.Action == "restore"); e != nil {
			return e
		}
	case "favorite", "pin", "comment", "describe", "details":
		if b.Action == "pin" {
			if b.ID == "" {
				return errNotFound
			}
			if _, e := getFolder(a.db, id, b.ID); e != nil {
				return e
			}
		} else if _, e := a.getFile(id, b.ID); e != nil {
			return e
		}
		if b.Action == "details" {
			return list(`SELECT description name,0 at FROM notes WHERE owner=?1 AND item=?2 AND description<>'' UNION ALL SELECT body,at FROM comments WHERE owner=?1 AND item=?2 ORDER BY at`, id, b.ID)
		}
		if e := requirePerm(u, "organize"); e != nil {
			return e
		}
		if len(b.Text) > 4096 {
			return errf(400, "text too long")
		}
		q := "INSERT INTO notes(owner,item,star) VALUES(?,?,1) ON CONFLICT(owner,item) DO UPDATE SET star=1-star"
		args := []any{id, b.ID}
		if b.Action == "describe" {
			q = "INSERT INTO notes(owner,item,description) VALUES(?,?,?) ON CONFLICT(owner,item) DO UPDATE SET description=excluded.description"
			args = append(args, b.Text)
		}
		if b.Action == "comment" {
			q = "INSERT INTO comments VALUES(?,?,?,?)"
			args = append(args, b.Text, now())
		}
		if _, e := a.db.Exec(q, args...); e != nil {
			return e
		}
	case "recent", "favorites":
		filter := "star=1 ORDER BY folder DESC,name"
		if b.Action == "recent" {
			filter = "seen>0 ORDER BY seen DESC LIMIT 50"
		}
		return list(`SELECT id,name,size,folder,seen at FROM (SELECT id,name,size,0 folder FROM files WHERE user_id=?1 UNION ALL SELECT id,name,0,1 FROM folders WHERE user_id=?1) JOIN notes ON item=id WHERE owner=?1 AND `+filter, id)
	case "files":
		return list("SELECT id,name,size FROM files WHERE user_id=? ORDER BY size DESC LIMIT 50", id)
	case "folders":
		return list(`WITH RECURSIVE tree(root,id) AS (SELECT id,id FROM folders WHERE user_id=?1 UNION ALL SELECT root,f.id FROM folders f JOIN tree ON f.parent_id=tree.id) SELECT root id,d.name,1 folder,total(f.size) size FROM tree JOIN folders d ON d.id=root LEFT JOIN files f ON f.folder_id=tree.id GROUP BY root ORDER BY size DESC LIMIT 50`, id)
	case "users":
		if !u.IsAdmin {
			return errf(403, "admin only")
		}
		return list(`SELECT username name,(SELECT total(size) FROM files WHERE user_id=users.id)+(SELECT total(size) FROM bin WHERE user_id=users.id) size FROM users ORDER BY size DESC`)
	case "duplicates", "content":
		if e := a.requireStorage(); e != nil {
			return e
		}
		q := "SELECT " + fileCols + " FROM files WHERE user_id=?1"
		if b.Action == "duplicates" {
			q += " AND size IN (SELECT size FROM files WHERE user_id=?1 GROUP BY size HAVING count(*)>1)"
		} else if strings.TrimSpace(b.Text) == "" {
			return errf(400, "enter search text")
		}
		fs, e := queryFiles(a.db, q, id)
		if e != nil {
			return e
		}
		groups := map[string][]*File{}
		out := []any{}
		for _, f := range fs {
			if e = r.Context().Err(); e != nil {
				return e
			}
			if b.Action == "content" && !(strings.HasPrefix(f.Mime, "text/") || f.Mime == "application/json" || f.Mime == "application/xml" || strings.EqualFold(path.Ext(f.Name), ".md")) {
				continue
			}
			h, e := a.masterKey.Open(a.filePath(f.ID), f.Size)
			if e != nil {
				return e
			}
			if b.Action == "duplicates" {
				sum := sha256.New()
				_, e = io.Copy(sum, h)
				h.Close()
				if e != nil {
					return e
				}
				key := fmt.Sprintf("%x", sum.Sum(nil))
				groups[key] = append(groups[key], f)
			} else {
				match, e := containsText(h, b.Text)
				h.Close()
				if e != nil {
					return e
				}
				if match {
					out = append(out, f)
				}
			}
		}
		for key, g := range groups {
			if len(g) > 1 {
				for _, f := range g {
					parents, err := folderPath(a.db, id, f.FolderID)
					if err != nil {
						return err
					}
					full := "/"
					for _, dir := range parents {
						full += dir.Name + "/"
					}
					out = append(out, map[string]any{"id": f.ID, "name": full + f.Name, "size": f.Size, "group": key[:12], "parent": f.FolderID})
				}
			}
		}
		return writeJSON(w, 200, out)
	default:
		return errNotFound
	}
	return writeJSON(w, 200, true)
}

func containsText(h io.Reader, s string) (bool, error) {
	s = strings.ToLower(s)
	buf := make([]byte, 65536)
	tail := ""
	for {
		n, e := h.Read(buf)
		chunk := tail + string(buf[:n])
		if strings.Contains(strings.ToLower(chunk), s) {
			return true, nil
		}
		if e == io.EOF {
			return false, nil
		}
		if e != nil {
			return false, e
		}
		tail = chunk[max(0, len(chunk)-4*len(s)-4):]
	}
}

func (a *App) emptyBatch(owner, batch string, restore bool) error {
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	rows, e := tx.Query("SELECT id FROM bin WHERE user_id=? AND batch=? AND size IS NOT NULL", owner, batch)
	if e != nil {
		return e
	}
	var ids []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		ids = append(ids, id)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	if restore {
		var parent, name string
		if e = tx.QueryRow(`SELECT coalesce((SELECT id FROM folders WHERE id=bin.parent AND user_id=?1),''),name FROM bin WHERE user_id=?1 AND id=?2 AND batch=id`, owner, batch).Scan(&parent, &name); e != nil {
			return errNotFound
		}
		name, e = uniqueName(tx, owner, parent, name)
		if e != nil {
			return e
		}
		if _, e = tx.Exec("UPDATE bin SET parent=?,name=? WHERE id=?", nullable(parent), name, batch); e != nil {
			return e
		}
		for _, q := range []string{
			`INSERT INTO folders(id,user_id,parent_id,name,created_at,private) SELECT id,user_id,parent,name,created,private FROM bin WHERE user_id=?1 AND batch=?2 AND size IS NULL`,
			`INSERT INTO files(id,user_id,folder_id,name,created_at,private,size,mime,thumb,drop_id,submission_id,transfer) SELECT id,user_id,parent,name,created,private,size,mime,thumb,drop_id,submission_id,transfer FROM bin LEFT JOIN bin_sources ON item=id WHERE user_id=?1 AND batch=?2 AND size IS NOT NULL`,
			`INSERT INTO file_tags SELECT item,tag FROM bin_tags JOIN bin ON item=id WHERE user_id=?1 AND batch=?2 AND size IS NOT NULL`,
			`INSERT INTO folder_tags SELECT item,tag FROM bin_tags JOIN bin ON item=id WHERE user_id=?1 AND batch=?2 AND size IS NULL`,
		} {
			if _, e = tx.Exec(q, owner, batch); e != nil {
				return e
			}
		}
	}
	res, e := tx.Exec("DELETE FROM bin WHERE user_id=? AND batch=?", owner, batch)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	if e = tx.Commit(); e == nil && !restore {
		a.removeBlobs(ids)
	}
	return e
}

type zipSource struct{ io.ReadSeeker }

func (z zipSource) ReadAt(p []byte, off int64) (int, error) {
	if _, e := z.Seek(off, 0); e != nil {
		return 0, e
	}
	return io.ReadFull(z, p)
}
func (a *App) recordAccess(owner, item string) {
	a.db.Exec(`INSERT INTO notes(owner,item,seen) VALUES(?,?,?) ON CONFLICT(owner,item) DO UPDATE SET seen=excluded.seen`, owner, item, now())
}

func (a *App) archive(w http.ResponseWriter, r *http.Request, u *User) error {
	f, e := a.getFile(u.ID, r.PathValue("id"))
	if e != nil {
		return e
	}
	if e = a.requireStorage(); e != nil {
		return e
	}
	h, e := a.masterKey.Open(a.filePath(f.ID), f.Size)
	if e != nil {
		return e
	}
	defer h.Close()
	z, e := zip.NewReader(zipSource{h}, f.Size)
	if e != nil {
		return errf(400, "cannot read ZIP")
	}
	if r.Method == "GET" {
		a.recordAccess(u.ID, f.ID)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	out := []any{}
	for i, m := range z.File {
		if m.FileInfo().IsDir() {
			continue
		}
		if r.URL.Query().Get("entry") == strconv.Itoa(i) {
			src, e := m.Open()
			if e != nil {
				return errf(400, "unsupported ZIP entry")
			}
			defer src.Close()
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": sanitizeName(path.Base(m.Name))}))
			_, e = io.Copy(w, src)
			return e
		}
		out = append(out, map[string]any{"name": m.Name, "size": m.UncompressedSize64, "entry": i})
	}
	return writeJSON(w, 200, out)
}

func recycle(tx *sql.Tx, owner, id string, folder bool) (int64, error) {
	stamp := now()
	table, filter := "files", "id=?1"
	if folder {
		table, filter = "folders", "folder_id IN (SELECT id FROM bin WHERE batch=?1 AND user_id=?3)"
		if _, e := tx.Exec(`WITH RECURSIVE tree(id) AS (SELECT id FROM folders WHERE id=?1 AND user_id=?3 UNION ALL SELECT folders.id FROM folders JOIN tree ON parent_id=tree.id WHERE user_id=?3)
 INSERT INTO bin SELECT id,user_id,?1,parent_id,name,created_at,private,?2,NULL,NULL,NULL FROM folders WHERE id IN tree`, id, stamp, owner); e != nil {
			return 0, e
		}
	}
	copied, e := tx.Exec(binFiles+filter, id, stamp, owner)
	if e != nil {
		return 0, e
	}
	res, e := tx.Exec("DELETE FROM "+table+" WHERE id=? AND user_id=?", id, owner)
	if e != nil {
		return 0, e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return 0, errNotFound
	}
	return copied.RowsAffected()
}
