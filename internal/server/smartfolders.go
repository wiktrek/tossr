package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

// A tag rule picks files and folders by their tags, from anywhere in the
// user's storage: every tag in All, at least one in Any, none in None, and a
// name containing Q. Searches use one built from the query string; smart
// folders keep one, so they fill themselves as items are tagged.

type TagRule struct {
	All  []string `json:"all"`
	Any  []string `json:"any"`
	None []string `json:"none"`
	Q    string   `json:"q"`
	// "" lists files and folders, "files" or "folders" only those
	Kind string `json:"kind"`
}

type SmartFolder struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Rule      TagRule `json:"rule"`
	CreatedAt int64   `json:"created_at"`
}

const (
	maxSmartFolders = 100
	maxRuleTags     = 50
	maxSmartName    = 80
)

// empty reports whether the rule asks for nothing: it would match everything.
func (r TagRule) empty() bool {
	return len(r.All)+len(r.Any)+len(r.None) == 0 && r.Q == ""
}

func (r TagRule) ids() []string {
	return append(append(append([]string{}, r.All...), r.Any...), r.None...)
}

// splitIDs reads a comma-separated list, dropping blanks and repeats.
func splitIDs(s string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, id := range strings.Split(s, ",") {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func dedupe(ids []string) []string {
	return splitIDs(strings.Join(ids, ","))
}

// clean tidies a rule and checks its size; it doesn't look the tags up.
func (r *TagRule) clean() error {
	r.All, r.Any, r.None = dedupe(r.All), dedupe(r.Any), dedupe(r.None)
	r.Q = strings.TrimSpace(r.Q)
	if utf8.RuneCountInString(r.Q) > 200 {
		return errf(400, "the search text is too long")
	}
	if len(r.ids()) > maxRuleTags {
		return errf(400, "a rule can name at most %d tags", maxRuleTags)
	}
	switch r.Kind {
	case "", "files", "folders":
	default:
		return errf(400, "kind is files, folders or empty")
	}
	return nil
}

// ruleFromQuery reads ?q=&all=&any=&none=&kind=; ?tag= is the older spelling of all=.
func ruleFromQuery(v url.Values) (TagRule, error) {
	r := TagRule{
		All:  splitIDs(v.Get("all") + "," + v.Get("tag")),
		Any:  splitIDs(v.Get("any")),
		None: splitIDs(v.Get("none")),
		Q:    v.Get("q"),
		Kind: v.Get("kind"),
	}
	return r, r.clean()
}

// userTagIDs returns which of ids are tags of the user.
func userTagIDs(q querier, userID string, ids []string) (map[string]bool, error) {
	ok := map[string]bool{}
	if len(ids) == 0 {
		return ok, nil
	}
	args := []any{userID}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := q.Query(`SELECT id FROM tags WHERE user_id=? AND id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ok[id] = true
	}
	return ok, rows.Err()
}

// checkRuleTags fails with 404 when the rule names a tag that isn't the user's.
func checkRuleTags(q querier, userID string, r TagRule) error {
	ids := r.ids()
	ok, err := userTagIDs(q, userID, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !ok[id] {
			return errf(404, "tag not found")
		}
	}
	return nil
}

// keep drops the tags of the rule that aren't in ok.
func (r *TagRule) keep(ok map[string]bool) {
	f := func(ids []string) []string {
		out := []string{}
		for _, id := range ids {
			if ok[id] {
				out = append(out, id)
			}
		}
		return out
	}
	r.All, r.Any, r.None = f(r.All), f(r.Any), f(r.None)
}

// dropGoneTags removes tags that were deleted since the rule was saved.
func dropGoneTags(q querier, userID string, r *TagRule) error {
	ok, err := userTagIDs(q, userID, r.ids())
	if err != nil {
		return err
	}
	r.keep(ok)
	return nil
}

// ruleWhere builds the conditions for one item table; link and col name the
// tag link table and its item column (fixed strings, never user input).
func ruleWhere(r TagRule, userID, link, col string) (string, []any) {
	where := ` WHERE user_id=?`
	args := []any{userID}
	if r.Q != "" {
		where += ` AND name LIKE ? ESCAPE '\'`
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(r.Q)+"%")
	}
	// one pass over the tag index: items carrying every tag in All
	if len(r.All) == 1 {
		where += ` AND id IN (SELECT ` + col + ` FROM ` + link + ` WHERE tag_id=?)`
		args = append(args, r.All[0])
	} else if len(r.All) > 1 {
		where += ` AND id IN (SELECT ` + col + ` FROM ` + link + ` WHERE tag_id IN (` + placeholders(len(r.All)) + `) GROUP BY ` + col + ` HAVING COUNT(*)=?)`
		for _, id := range r.All {
			args = append(args, id)
		}
		args = append(args, len(r.All))
	}
	in := func(ids []string) string {
		for _, id := range ids {
			args = append(args, id)
		}
		return `(SELECT ` + col + ` FROM ` + link + ` WHERE tag_id IN (` + placeholders(len(ids)) + `))`
	}
	if len(r.Any) > 0 {
		where += ` AND id IN ` + in(r.Any)
	}
	if len(r.None) > 0 {
		where += ` AND id NOT IN ` + in(r.None)
	}
	return where, args
}

// matchRule lists the user's folders and files the rule picks, with their tags.
func matchRule(q querier, userID string, r TagRule) ([]*Folder, []*File, error) {
	folders, files := []*Folder{}, []*File{}
	if r.empty() {
		return folders, files, nil
	}
	// a plain name search is capped lower than a tag listing
	folderLimit, fileLimit := 100, 200
	if len(r.ids()) > 0 {
		folderLimit, fileLimit = 500, 1000
	}
	var err error
	if r.Kind != "files" {
		where, args := ruleWhere(r, userID, "folder_tags", "folder_id")
		if folders, err = queryFolders(q, `SELECT `+folderCols+` FROM folders`+where+` ORDER BY name COLLATE NOCASE LIMIT ?`, append(args, folderLimit)...); err != nil {
			return nil, nil, err
		}
	}
	if r.Kind != "folders" {
		where, args := ruleWhere(r, userID, "file_tags", "file_id")
		if files, err = queryFiles(q, `SELECT `+fileCols+` FROM files`+where+` ORDER BY created_at DESC LIMIT ?`, append(args, fileLimit)...); err != nil {
			return nil, nil, err
		}
	}
	if folders == nil {
		folders = []*Folder{}
	}
	if files == nil {
		files = []*File{}
	}
	if err := attachTags(q, folders, files); err != nil {
		return nil, nil, err
	}
	return folders, files, nil
}

func cleanSmartName(s string) (string, error) {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if s == "" {
		return "", errf(400, "a smart folder needs a name")
	}
	if utf8.RuneCountInString(s) > maxSmartName {
		return "", errf(400, "names can be at most %d characters", maxSmartName)
	}
	return s, nil
}

func scanSmartFolder(sc interface{ Scan(...any) error }) (*SmartFolder, error) {
	s := &SmartFolder{}
	var rule string
	if err := sc.Scan(&s.ID, &s.Name, &rule, &s.CreatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(rule), &s.Rule); err != nil {
		return nil, err
	}
	s.Rule.All, s.Rule.Any, s.Rule.None = dedupe(s.Rule.All), dedupe(s.Rule.Any), dedupe(s.Rule.None)
	return s, nil
}

func getSmartFolder(q querier, userID, id string) (*SmartFolder, error) {
	s, err := scanSmartFolder(q.QueryRow(`SELECT id, name, rule, created_at FROM smart_folders WHERE id=? AND user_id=?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(404, "smart folder not found")
	}
	if err != nil {
		return nil, err
	}
	return s, dropGoneTags(q, userID, &s.Rule)
}

// validRule tidies a rule sent by the user and checks it names only their tags.
func validRule(q querier, userID string, r *TagRule) error {
	if err := r.clean(); err != nil {
		return err
	}
	if r.empty() {
		return errf(400, "pick at least one tag or some search text")
	}
	return checkRuleTags(q, userID, *r)
}

// ---------- handlers ----------

// GET /api/smart-folders
func (a *App) handleListSmartFolders(w http.ResponseWriter, r *http.Request, u *User) error {
	rows, err := a.db.Query(`SELECT id, name, rule, created_at FROM smart_folders WHERE user_id=? ORDER BY name COLLATE NOCASE`, u.ID)
	if err != nil {
		return err
	}
	out := []*SmartFolder{}
	for rows.Next() {
		s, err := scanSmartFolder(rows)
		if err != nil {
			rows.Close()
			return err
		}
		out = append(out, s)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	// one lookup of the user's tags instead of one per smart folder
	var ids []string
	for _, s := range out {
		ids = append(ids, s.Rule.ids()...)
	}
	ok, err := userTagIDs(a.db, u.ID, dedupe(ids))
	if err != nil {
		return err
	}
	for _, s := range out {
		s.Rule.keep(ok)
	}
	return writeJSON(w, 200, out)
}

// GET /api/smart-folders/{id} — the smart folder and what it currently holds.
func (a *App) handleGetSmartFolder(w http.ResponseWriter, r *http.Request, u *User) error {
	s, err := getSmartFolder(a.db, u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	folders, files, err := matchRule(a.db, u.ID, s.Rule)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"smart": s, "folders": folders, "files": files})
}

// POST /api/smart-folders {name, rule}
func (a *App) handleCreateSmartFolder(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	var body struct {
		Name string  `json:"name"`
		Rule TagRule `json:"rule"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	name, err := cleanSmartName(body.Name)
	if err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := validRule(tx, u.ID, &body.Rule); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM smart_folders WHERE user_id=?`, u.ID).Scan(&count); err != nil {
		return err
	}
	if count >= maxSmartFolders {
		return errf(400, "you can have at most %d smart folders", maxSmartFolders)
	}
	s := &SmartFolder{ID: newID(), Name: name, Rule: body.Rule, CreatedAt: now()}
	rule, _ := json.Marshal(s.Rule)
	if _, err := tx.Exec(`INSERT INTO smart_folders(id, user_id, name, rule, created_at) VALUES(?,?,?,?,?)`,
		s.ID, u.ID, s.Name, string(rule), s.CreatedAt); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return writeJSON(w, 200, s)
}

// PATCH /api/smart-folders/{id} {name?, rule?}
func (a *App) handleUpdateSmartFolder(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	var body struct {
		Name *string  `json:"name"`
		Rule *TagRule `json:"rule"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	s, err := getSmartFolder(tx, u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if body.Name != nil {
		if s.Name, err = cleanSmartName(*body.Name); err != nil {
			return err
		}
	}
	if body.Rule != nil {
		if err := validRule(tx, u.ID, body.Rule); err != nil {
			return err
		}
		s.Rule = *body.Rule
	}
	rule, _ := json.Marshal(s.Rule)
	if _, err := tx.Exec(`UPDATE smart_folders SET name=?, rule=? WHERE id=?`, s.Name, string(rule), s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return writeJSON(w, 200, s)
}

// DELETE /api/smart-folders/{id} — only the saved rule goes; the items stay.
func (a *App) handleDeleteSmartFolder(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "organize"); err != nil {
		return err
	}
	res, err := a.db.Exec(`DELETE FROM smart_folders WHERE id=? AND user_id=?`, r.PathValue("id"), u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errf(404, "smart folder not found")
	}
	return writeJSON(w, 200, map[string]any{"ok": true})
}
