package server

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Tags are labels people put on their own files and folders. Each user has
// their own set; a tag is stored once and linked to items in file_tags and
// folder_tags, so renaming or recolouring it changes it everywhere.

type Tag struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Files     int    `json:"files"`
	Folders   int    `json:"folders"`
	CreatedAt int64  `json:"created_at"`
}

var tagColors = map[string]bool{
	"gray": true, "red": true, "orange": true, "yellow": true, "green": true,
	"teal": true, "blue": true, "purple": true, "pink": true,
}

const (
	maxTags      = 500
	maxTagName   = 40
	maxTagItems  = 2000
	tagChunkSize = 500 // stays well below SQLite's limit on query parameters
)

// cleanTagName trims a tag name, folds runs of spaces into one and drops control characters.
func cleanTagName(s string) (string, error) {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", errf(400, "a tag needs a name")
	}
	if utf8.RuneCountInString(s) > maxTagName {
		return "", errf(400, "tag names can be at most %d characters", maxTagName)
	}
	return s, nil
}

// cleanTagColor accepts one of the named colours, or any colour as #rrggbb
// (#rgb is widened); hex colours are stored in lower case.
func cleanTagColor(c string) (string, error) {
	c = strings.ToLower(strings.TrimSpace(c))
	if tagColors[c] {
		return c, nil
	}
	if len(c) == 4 && c[0] == '#' {
		c = "#" + strings.Repeat(c[1:2], 2) + strings.Repeat(c[2:3], 2) + strings.Repeat(c[3:4], 2)
	}
	if len(c) == 7 && c[0] == '#' && strings.Trim(c[1:], "0123456789abcdef") == "" {
		return c, nil
	}
	return "", errf(400, "a tag colour is a colour name or #rrggbb")
}

func getTag(q querier, userID, id string) (*Tag, error) {
	t := &Tag{}
	err := q.QueryRow(`SELECT id, name, color, created_at FROM tags WHERE id=? AND user_id=?`, id, userID).
		Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(404, "tag not found")
	}
	return t, err
}

// tagNameTaken reports whether the user has another tag with this name (ignoring case).
func tagNameTaken(q querier, userID, name, exceptID string) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM tags WHERE user_id=? AND name=? AND id<>?`, userID, name, exceptID).Scan(&n)
	return n > 0, err
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// itemTags maps each item id to its tag ids, sorted by tag name.
// table and col are fixed strings from attachTags, never user input.
func itemTags(q querier, table, col string, ids []string) (map[string][]string, error) {
	out := map[string][]string{}
	for start := 0; start < len(ids); start += tagChunkSize {
		chunk := ids[start:min(start+tagChunkSize, len(ids))]
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := q.Query(`SELECT x.`+col+`, x.tag_id FROM `+table+` x JOIN tags t ON t.id = x.tag_id
			WHERE x.`+col+` IN (`+placeholders(len(chunk))+`) ORDER BY t.name COLLATE NOCASE`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var item, tag string
			if err := rows.Scan(&item, &tag); err != nil {
				rows.Close()
				return nil, err
			}
			out[item] = append(out[item], tag)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// attachTags fills in the Tags of folders and files listed to their owner.
func attachTags(q querier, folders []*Folder, files []*File) error {
	if len(folders) > 0 {
		ids := make([]string, len(folders))
		for i, f := range folders {
			ids[i] = f.ID
		}
		m, err := itemTags(q, "folder_tags", "folder_id", ids)
		if err != nil {
			return err
		}
		for _, f := range folders {
			f.Tags = m[f.ID]
		}
	}
	if len(files) > 0 {
		ids := make([]string, len(files))
		for i, f := range files {
			ids[i] = f.ID
		}
		m, err := itemTags(q, "file_tags", "file_id", ids)
		if err != nil {
			return err
		}
		for _, f := range files {
			f.Tags = m[f.ID]
		}
	}
	return nil
}

// ---------- handlers ----------

// GET /api/tags — the user's tags, with how many files and folders carry each.
func (a *App) handleListTags(w http.ResponseWriter, r *http.Request, u *User) error {
	rows, err := a.db.Query(`SELECT t.id, t.name, t.color, t.created_at,
			(SELECT COUNT(*) FROM file_tags WHERE tag_id=t.id),
			(SELECT COUNT(*) FROM folder_tags WHERE tag_id=t.id)
		FROM tags t WHERE t.user_id=? ORDER BY t.name COLLATE NOCASE`, u.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*Tag{}
	for rows.Next() {
		t := &Tag{}
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt, &t.Files, &t.Folders); err != nil {
			return err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return writeJSON(w, 200, out)
}

// POST /api/tags {name, color}
func (a *App) handleCreateTag(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	var body struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	name, err := cleanTagName(body.Name)
	if err != nil {
		return err
	}
	if body.Color == "" {
		body.Color = "gray"
	}
	if body.Color, err = cleanTagColor(body.Color); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM tags WHERE user_id=?`, u.ID).Scan(&count); err != nil {
		return err
	}
	if count >= maxTags {
		return errf(400, "you can have at most %d tags", maxTags)
	}
	if taken, err := tagNameTaken(tx, u.ID, name, ""); err != nil {
		return err
	} else if taken {
		return errf(409, "you already have a tag called “%s”", name)
	}
	t := &Tag{ID: newID(), Name: name, Color: body.Color, CreatedAt: now()}
	if _, err := tx.Exec(`INSERT INTO tags(id, user_id, name, color, created_at) VALUES(?,?,?,?,?)`,
		t.ID, u.ID, t.Name, t.Color, t.CreatedAt); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return writeJSON(w, 200, t)
}

// PATCH /api/tags/{id} {name?, color?}
func (a *App) handleUpdateTag(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	var body struct {
		Name  *string `json:"name"`
		Color *string `json:"color"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t, err := getTag(tx, u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if body.Name != nil {
		name, err := cleanTagName(*body.Name)
		if err != nil {
			return err
		}
		if taken, err := tagNameTaken(tx, u.ID, name, t.ID); err != nil {
			return err
		} else if taken {
			return errf(409, "you already have a tag called “%s”", name)
		}
		t.Name = name
	}
	if body.Color != nil {
		c, err := cleanTagColor(*body.Color)
		if err != nil {
			return err
		}
		t.Color = c
	}
	if _, err := tx.Exec(`UPDATE tags SET name=?, color=? WHERE id=?`, t.Name, t.Color, t.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return writeJSON(w, 200, t)
}

// DELETE /api/tags/{id} — removes the tag from everything; the items stay.
func (a *App) handleDeleteTag(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	res, err := a.db.Exec(`DELETE FROM tags WHERE id=? AND user_id=?`, r.PathValue("id"), u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errf(404, "tag not found")
	}
	return writeJSON(w, 200, map[string]any{"ok": true})
}

// POST /api/tags/apply {add, remove, files, folders} — puts tags on, or takes
// them off, a set of files and folders. Items that aren't the user's are skipped.
func (a *App) handleApplyTags(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	var body struct {
		Add     []string `json:"add"`
		Remove  []string `json:"remove"`
		Files   []string `json:"files"`
		Folders []string `json:"folders"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	if len(body.Files)+len(body.Folders) == 0 {
		return errf(400, "nothing selected")
	}
	if len(body.Files)+len(body.Folders) > maxTagItems {
		return errf(400, "too many items selected")
	}
	if len(body.Add)+len(body.Remove) > maxTags {
		return errf(400, "too many tags")
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range append(append([]string{}, body.Add...), body.Remove...) {
		if _, err := getTag(tx, u.ID, id); err != nil {
			return err
		}
	}
	for _, tag := range body.Add {
		for _, id := range body.Files {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO file_tags(file_id, tag_id) SELECT id, ? FROM files WHERE id=? AND user_id=?`, tag, id, u.ID); err != nil {
				return err
			}
		}
		for _, id := range body.Folders {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO folder_tags(folder_id, tag_id) SELECT id, ? FROM folders WHERE id=? AND user_id=?`, tag, id, u.ID); err != nil {
				return err
			}
		}
	}
	// the tags were checked to be the user's, so their links are too
	for _, tag := range body.Remove {
		for _, id := range body.Files {
			if _, err := tx.Exec(`DELETE FROM file_tags WHERE file_id=? AND tag_id=?`, id, tag); err != nil {
				return err
			}
		}
		for _, id := range body.Folders {
			if _, err := tx.Exec(`DELETE FROM folder_tags WHERE folder_id=? AND tag_id=?`, id, tag); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"ok": true})
}
