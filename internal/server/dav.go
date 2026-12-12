package server

// WebDAV access at /dav/, so the library can be mounted as a network drive
// (Finder, Windows Explorer, davfs2, rclone, phone file managers).
//
// Clients sign in with HTTP Basic auth using the account's username and an
// app password created in Settings. App passwords are random tokens, so
// checking one is cheap (clients authenticate every request) and they work
// for accounts with two-factor sign-in.
//
// The file system is backed by the folders/files tables; contents are
// encrypted exactly like browser uploads. Overwriting a file keeps its id, so
// share links to it keep working and show the new contents.

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tossr/internal/encryption"

	"golang.org/x/net/webdav"
)

const davPrefix = "/dav"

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

// ---------- HTTP entry point ----------

// davLocks keeps one lock namespace per user ("/notes.txt" is a different
// file for every account).
type davLocks struct {
	mu sync.Mutex
	m  map[string]webdav.LockSystem
}

func (l *davLocks) get(userID string) webdav.LockSystem {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]webdav.LockSystem{}
	}
	ls := l.m[userID]
	if ls == nil {
		ls = webdav.NewMemLS()
		l.m[userID] = ls
	}
	return ls
}

// bodyTracker records whether the request body was read to a clean end, so a
// PUT cut off midway doesn't replace a file with half of it.
type bodyTracker struct {
	io.ReadCloser
	complete bool
}

func (b *bodyTracker) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.complete = true
	}
	return n, err
}

func davError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, msg+"\n")
}

func (a *App) handleDAV(w http.ResponseWriter, r *http.Request) {
	ip := a.clientIP(r)
	if a.loginRL.exceeded("dav:" + ip) {
		davError(w, http.StatusTooManyRequests, "too many failed sign-ins, try again later")
		return
	}
	u, err := a.davUser(r)
	if err != nil {
		log.Printf("webdav auth: %v", err)
		davError(w, 500, "internal server error")
		return
	}
	if u == nil {
		if login, _, ok := r.BasicAuth(); ok {
			a.loginRL.allow("dav:" + ip)
			var owner string // so the account holder sees it in their own log
			_ = a.db.QueryRow(`SELECT id FROM users WHERE username=? OR (email<>'' AND email=? COLLATE NOCASE) LIMIT 1`, login, login).Scan(&owner)
			a.logEvent(r, Event{Owner: owner, Kind: "webdav_login_failed", Target: login, Detail: map[string]any{"agent": describeAgent(r.UserAgent())}})
		}
		realm := strings.NewReplacer(`"`, "", `\`, "").Replace(a.settings().AppName)
		w.Header().Set("WWW-Authenticate", `Basic realm="`+realm+`", charset="UTF-8"`)
		davError(w, http.StatusUnauthorized, "sign in with your username and an app password from Settings")
		return
	}
	if !u.can("webdav") {
		davError(w, http.StatusForbidden, "your role doesn't allow WebDAV access")
		return
	}
	if !a.stor.available.Load() {
		davError(w, http.StatusServiceUnavailable, errStorageDown.Error())
		return
	}
	if r.URL.Path == davPrefix {
		r.URL.Path = davPrefix + "/"
	}

	body := &bodyTracker{ReadCloser: r.Body}
	r.Body = body
	expected := int64(-1)
	if r.Method == http.MethodPut {
		expected = r.ContentLength
		if expected < 0 { // chunked; macOS Finder announces the size here
			if v, err := strconv.ParseInt(r.Header.Get("X-Expected-Entity-Length"), 10, 64); err == nil && v >= 0 {
				expected = v
			}
		}
	}
	fsys := &davFS{a: a, u: u, r: r, body: body, expected: expected}
	if code, msg := fsys.precheck(r); code != 0 {
		davError(w, code, msg)
		return
	}
	h := &webdav.Handler{
		Prefix:     davPrefix,
		FileSystem: fsys,
		LockSystem: a.davLocks.get(u.ID),
		Logger: func(r *http.Request, err error) {
			if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrExist) &&
				!errors.Is(err, os.ErrPermission) && !errors.Is(err, errDavIncomplete) &&
				!errors.Is(err, io.ErrUnexpectedEOF) {
				log.Printf("webdav %s %s: %v", r.Method, r.URL.Path, err)
			}
		},
	}
	h.ServeHTTP(w, r)
}

// precheck answers requests the role doesn't allow (or that won't fit)
// before the WebDAV handler runs, so clients get a meaningful status code.
// The file system enforces the same rules again.
func (fsys *davFS) precheck(r *http.Request) (int, string) {
	deny := func(p string) (int, string) {
		return http.StatusForbidden, "your role doesn't allow you to " + permNames[p].verb
	}
	name, _ := strings.CutPrefix(r.URL.Path, davPrefix)
	existing := func(n string) *davNode {
		node, err := fsys.resolve(n)
		if err != nil {
			return nil
		}
		return node
	}
	overwrites := func() bool {
		dst := r.Header.Get("Destination")
		if dst == "" || r.Header.Get("Overwrite") == "F" {
			return false
		}
		u, err := url.Parse(dst)
		if err != nil {
			return false
		}
		p, ok := strings.CutPrefix(u.Path, davPrefix+"/")
		return ok && existing(p) != nil
	}
	if r.Method == http.MethodPut || r.Method == "MKCOL" {
		if base := path.Base(name); base != "/" && sanitizeName(base) != base {
			return http.StatusBadRequest, "that name isn't allowed"
		}
	}
	switch r.Method {
	case http.MethodPut:
		if !fsys.u.can("upload") {
			return deny("upload")
		}
		var old int64
		if n := existing(name); n != nil {
			if n.dir {
				return http.StatusMethodNotAllowed, "a folder has that name"
			}
			if !fsys.u.can("delete") {
				return deny("delete")
			}
			old = n.file.Size
		}
		if fsys.expected > 0 {
			if max := fsys.a.settings().MaxFileSize; max > 0 && fsys.expected > max {
				return http.StatusRequestEntityTooLarge, "file is larger than the server allows"
			}
			if err := checkQuota(fsys.a.db, fsys.u.ID, fsys.expected-old); err != nil {
				return http.StatusInsufficientStorage, "not enough storage space"
			}
		}
	case "MKCOL":
		if !fsys.u.can("upload") && !fsys.u.can("organize") {
			return deny("organize")
		}
	case "MOVE":
		if !fsys.u.can("organize") {
			return deny("organize")
		}
		if overwrites() && !fsys.u.can("delete") {
			return deny("delete")
		}
	case "COPY":
		if !fsys.u.can("upload") {
			return deny("upload")
		}
		if overwrites() && !fsys.u.can("delete") {
			return deny("delete")
		}
	case http.MethodDelete:
		if !fsys.u.can("delete") {
			return deny("delete")
		}
	}
	return 0, ""
}

// ---------- file system ----------

var errDavIncomplete = errors.New("upload ended early; the file was not saved")

type davFS struct {
	a        *App
	u        *User
	r        *http.Request
	body     *bodyTracker
	expected int64 // announced size of a PUT body, -1 if unknown
}

type davNode struct {
	dir    bool
	folder *Folder // nil for the root
	file   *File
}

func (n *davNode) id() string {
	if n.file != nil {
		return n.file.ID
	}
	if n.folder != nil {
		return n.folder.ID
	}
	return ""
}

func splitDav(name string) []string {
	name = strings.Trim(path.Clean("/"+name), "/")
	if name == "" {
		return nil
	}
	return strings.Split(name, "/")
}

// resolve walks a path from the user's root.
func (fsys *davFS) resolve(name string) (*davNode, error) {
	parts := splitDav(name)
	node := &davNode{dir: true}
	for i, part := range parts {
		parent := node.id()
		f := &Folder{}
		err := fsys.a.db.QueryRow(`SELECT `+folderCols+` FROM folders WHERE user_id=? AND parent_id IS ? AND name=?`,
			fsys.u.ID, nullable(parent), part).Scan(&f.ID, &f.ParentID, &f.Name, &f.CreatedAt)
		if err == nil {
			node = &davNode{dir: true, folder: f}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if i != len(parts)-1 {
			return nil, os.ErrNotExist
		}
		file, err := scanFile(fsys.a.db.QueryRow(`SELECT `+fileCols+` FROM files WHERE user_id=? AND folder_id IS ? AND name=?`,
			fsys.u.ID, nullable(parent), part))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, os.ErrNotExist
		} else if err != nil {
			return nil, err
		}
		return &davNode{file: file}, nil
	}
	return node, nil
}

// resolveParent returns the folder that would hold name, and the base name.
func (fsys *davFS) resolveParent(name string) (*davNode, string, error) {
	parts := splitDav(name)
	if len(parts) == 0 {
		return nil, "", os.ErrPermission // the root itself
	}
	base := parts[len(parts)-1]
	if sanitizeName(base) != base {
		return nil, "", os.ErrInvalid
	}
	parent, err := fsys.resolve(strings.Join(parts[:len(parts)-1], "/"))
	if err != nil {
		return nil, "", err
	}
	if !parent.dir {
		return nil, "", os.ErrNotExist
	}
	return parent, base, nil
}

func (fsys *davFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	n, err := fsys.resolve(name)
	if err != nil {
		return nil, err
	}
	return n.info(), nil
}

func (fsys *davFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	if !fsys.u.can("upload") && !fsys.u.can("organize") {
		return os.ErrPermission
	}
	tx, err := fsys.a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	parent, base, err := fsys.resolveParent(name)
	if err != nil {
		return err
	}
	if exists, err := nameTaken(tx, fsys.u.ID, parent.id(), base); err != nil {
		return err
	} else if exists {
		return os.ErrExist
	}
	if _, err := tx.Exec(`INSERT INTO folders(id, user_id, parent_id, name, created_at) VALUES(?,?,?,?,?)`,
		newID(), fsys.u.ID, nullable(parent.id()), base, now()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fsys.a.logEvent(fsys.r, Event{Actor: fsys.u.ID, Kind: "folder_created", Target: base, Detail: map[string]any{"via": "WebDAV"}})
	return nil
}

func nameTaken(q querier, userID, folderID, name string) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT (SELECT COUNT(*) FROM files WHERE user_id=? AND folder_id IS ? AND name=?) +
		(SELECT COUNT(*) FROM folders WHERE user_id=? AND parent_id IS ? AND name=?)`,
		userID, nullable(folderID), name, userID, nullable(folderID), name).Scan(&n)
	return n > 0, err
}

func (fsys *davFS) RemoveAll(ctx context.Context, name string) error {
	if !fsys.u.can("delete") {
		return os.ErrPermission
	}
	n, err := fsys.resolve(name)
	if err != nil {
		return err
	}
	via := map[string]any{"via": "WebDAV"}
	switch {
	case n.file != nil:
		if _, err := fsys.a.db.Exec(`DELETE FROM files WHERE id=?`, n.file.ID); err != nil {
			return err
		}
		fsys.a.removeBlobs([]string{n.file.ID})
		fsys.a.logEvent(fsys.r, Event{Actor: fsys.u.ID, Kind: "file_deleted", Target: n.file.Name, Detail: via})
	case n.folder != nil:
		files, err := subtreeFiles(fsys.a.db, fsys.u.ID, n.folder.ID)
		if err != nil {
			return err
		}
		if _, err := fsys.a.db.Exec(`DELETE FROM folders WHERE id=?`, n.folder.ID); err != nil {
			return err
		}
		ids := make([]string, len(files))
		for i, f := range files {
			ids[i] = f.ID
		}
		fsys.a.removeBlobs(ids)
		via["files"] = len(ids)
		fsys.a.logEvent(fsys.r, Event{Actor: fsys.u.ID, Kind: "folder_deleted", Target: n.folder.Name, Detail: via})
	default:
		return os.ErrPermission // the root
	}
	return nil
}

func (fsys *davFS) Rename(ctx context.Context, oldName, newName string) error {
	if !fsys.u.can("organize") {
		return os.ErrPermission
	}
	tx, err := fsys.a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	src, err := fsys.resolve(oldName)
	if err != nil {
		return err
	}
	if src.folder == nil && src.file == nil {
		return os.ErrPermission
	}
	parent, base, err := fsys.resolveParent(newName)
	if err != nil {
		return err
	}
	if exists, err := nameTaken(tx, fsys.u.ID, parent.id(), base); err != nil {
		return err
	} else if exists {
		return os.ErrExist
	}
	if src.file != nil {
		_, err = tx.Exec(`UPDATE files SET name=?, folder_id=? WHERE id=?`, base, nullable(parent.id()), src.file.ID)
	} else {
		if parent.folder != nil {
			chain, err := folderPath(tx, fsys.u.ID, parent.folder.ID)
			if err != nil {
				return err
			}
			for _, c := range chain {
				if c.ID == src.folder.ID {
					return os.ErrInvalid // into itself
				}
			}
		}
		_, err = tx.Exec(`UPDATE folders SET name=?, parent_id=? WHERE id=?`, base, nullable(parent.id()), src.folder.ID)
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	kind, oldName, oldParent := "folder", "", ""
	if src.file != nil {
		kind, oldName, oldParent = "file", src.file.Name, src.file.FolderID
	} else {
		oldName, oldParent = src.folder.Name, src.folder.ParentID
	}
	d := map[string]any{"via": "WebDAV"}
	if oldName != base {
		d["from_name"] = oldName
	}
	if oldParent != parent.id() {
		d["to"] = "Files"
		if parent.folder != nil {
			d["to"] = parent.folder.Name
		}
		fsys.a.logEvent(fsys.r, Event{Actor: fsys.u.ID, Kind: kind + "_moved", Target: base, Detail: d})
	} else if oldName != base {
		fsys.a.logEvent(fsys.r, Event{Actor: fsys.u.ID, Kind: kind + "_renamed", Target: base, Detail: d})
	}
	return nil
}

func (fsys *davFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC) == 0 {
		n, err := fsys.resolve(name)
		if err != nil {
			return nil, err
		}
		if n.dir {
			return &davDir{fsys: fsys, node: n}, nil
		}
		blob, err := fsys.a.masterKey.Open(fsys.a.filePath(n.file.ID), n.file.Size)
		if err != nil {
			return nil, err
		}
		if fsys.r.Method == http.MethodGet && freshDownload(fsys.r) {
			fsys.a.logEvent(fsys.r, Event{Actor: fsys.u.ID, Kind: "file_downloaded", Target: n.file.Name,
				Detail: map[string]any{"size": n.file.Size, "via": "WebDAV"}})
		}
		return &davReader{Reader: blob, node: n}, nil
	}
	return fsys.create(name)
}

// ---------- reading ----------

type davInfo struct {
	name  string
	size  int64
	dir   bool
	mtime time.Time
	mime  string
	etag  string
}

func (i *davInfo) Name() string       { return i.name }
func (i *davInfo) Size() int64        { return i.size }
func (i *davInfo) ModTime() time.Time { return i.mtime }
func (i *davInfo) IsDir() bool        { return i.dir }
func (i *davInfo) Sys() any           { return nil }
func (i *davInfo) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}

// ContentType and ETag save the WebDAV handler from opening (and decrypting)
// every file during a directory listing.
func (i *davInfo) ContentType(ctx context.Context) (string, error) {
	if i.mime == "" {
		return "application/octet-stream", nil
	}
	return i.mime, nil
}

func (i *davInfo) ETag(ctx context.Context) (string, error) {
	return `"` + i.etag + `"`, nil
}

func fileInfo(f *File) *davInfo {
	return &davInfo{name: f.Name, size: f.Size, mtime: time.Unix(f.CreatedAt, 0), mime: f.Mime,
		etag: f.ID + "-" + strconv.FormatInt(f.Size, 36) + "-" + strconv.FormatInt(f.CreatedAt, 36)}
}

func (n *davNode) info() *davInfo {
	switch {
	case n.file != nil:
		return fileInfo(n.file)
	case n.folder != nil:
		return &davInfo{name: n.folder.Name, dir: true, mtime: time.Unix(n.folder.CreatedAt, 0), etag: n.folder.ID}
	default:
		return &davInfo{name: "/", dir: true, mtime: time.Unix(0, 0), etag: "root"}
	}
}

type davReader struct {
	*encryption.Reader
	node *davNode
}

func (f *davReader) Readdir(int) ([]fs.FileInfo, error) { return nil, os.ErrInvalid }
func (f *davReader) Stat() (fs.FileInfo, error)         { return f.node.info(), nil }
func (f *davReader) Write([]byte) (int, error)          { return 0, os.ErrPermission }

type davDir struct {
	fsys *davFS
	node *davNode
	read bool
}

func (d *davDir) Close() error                   { return nil }
func (d *davDir) Read([]byte) (int, error)       { return 0, os.ErrInvalid }
func (d *davDir) Seek(int64, int) (int64, error) { return 0, nil }
func (d *davDir) Write([]byte) (int, error)      { return 0, os.ErrPermission }
func (d *davDir) Stat() (fs.FileInfo, error)     { return d.node.info(), nil }
func (d *davDir) Readdir(count int) ([]fs.FileInfo, error) {
	if d.read && count > 0 {
		return nil, io.EOF
	}
	d.read = true
	id := d.node.id()
	folders, err := queryFolders(d.fsys.a.db, `SELECT `+folderCols+` FROM folders WHERE user_id=? AND parent_id IS ? ORDER BY name`, d.fsys.u.ID, nullable(id))
	if err != nil {
		return nil, err
	}
	files, err := queryFiles(d.fsys.a.db, `SELECT `+fileCols+` FROM files WHERE user_id=? AND folder_id IS ? ORDER BY name`, d.fsys.u.ID, nullable(id))
	if err != nil {
		return nil, err
	}
	out := make([]fs.FileInfo, 0, len(folders)+len(files))
	for _, f := range folders {
		out = append(out, (&davNode{dir: true, folder: f}).info())
	}
	for _, f := range files {
		out = append(out, fileInfo(f))
	}
	return out, nil
}

// ---------- writing ----------

// davWriter encrypts a new version of a file into a temp file as it arrives
// and moves it into place on Close. The size is part of each segment's
// authenticated data, so it's taken from Content-Length; when that's missing
// or wrong, the temp file is re-encrypted once the real size is known.
type davWriter struct {
	fsys    *davFS
	folder  string // parent folder id
	name    string
	id      string // id of the file being replaced, or the new file's id
	old     *File
	tmp     *os.File
	aead    cipher.AEAD
	guess   int64
	buf     []byte
	off     int64 // plaintext bytes sealed so far
	max     int64
	mtime   int64
	err     error
	settled bool
}

func (fsys *davFS) create(name string) (webdav.File, error) {
	if !fsys.u.can("upload") {
		return nil, os.ErrPermission
	}
	parent, base, err := fsys.resolveParent(name)
	if err != nil {
		return nil, err
	}
	w := &davWriter{fsys: fsys, folder: parent.id(), name: base, id: newID(), guess: fsys.expected,
		buf: make([]byte, 0, encryption.SegSize), max: fsys.a.settings().MaxFileSize}
	if n, err := fsys.resolve(name); err == nil {
		if n.dir {
			return nil, os.ErrExist
		}
		if !fsys.u.can("delete") {
			return nil, os.ErrPermission
		}
		w.old, w.id = n.file, n.file.ID
	}
	if err := os.MkdirAll(fsys.a.stor.tmpDir(), 0o750); err != nil {
		return nil, err
	}
	if w.tmp, err = os.CreateTemp(fsys.a.stor.tmpDir(), "dav-"); err != nil {
		return nil, err
	}
	if w.aead, err = fsys.a.masterKey.Create(w.tmp); err != nil {
		w.discard()
		return nil, err
	}
	return w, nil
}

func (w *davWriter) size() int64 { return w.off + int64(len(w.buf)) }

func (w *davWriter) seal() error {
	ct := w.aead.Seal(nil, encryption.Nonce(w.off/encryption.SegSize), w.buf, encryption.AAD(w.guess))
	if _, err := w.tmp.WriteAt(ct, encryption.Offset(w.off)); err != nil {
		return err
	}
	w.off += int64(len(w.buf))
	w.buf = w.buf[:0]
	return nil
}

func (w *davWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if w.max > 0 && w.size()+int64(len(p)) > w.max {
		w.err = errf(413, "file is larger than the server allows")
		return 0, w.err
	}
	n := 0
	for len(p) > 0 {
		k := copy(w.buf[len(w.buf):encryption.SegSize], p)
		w.buf = w.buf[:len(w.buf)+k]
		p, n = p[k:], n+k
		if len(w.buf) == encryption.SegSize {
			if err := w.seal(); err != nil {
				w.err = err
				return n, err
			}
		}
	}
	return n, nil
}

func (w *davWriter) Read([]byte) (int, error) { return 0, os.ErrInvalid }
func (w *davWriter) Seek(off int64, whence int) (int64, error) {
	if off == 0 && (whence == io.SeekCurrent || whence == io.SeekEnd) {
		return w.size(), nil
	}
	return 0, os.ErrInvalid
}
func (w *davWriter) Readdir(int) ([]fs.FileInfo, error) { return nil, os.ErrInvalid }

func (w *davWriter) Stat() (fs.FileInfo, error) {
	if w.mtime == 0 {
		w.mtime = now()
	}
	return fileInfo(&File{ID: w.id, Name: w.name, Size: w.size(), CreatedAt: w.mtime}), nil
}

func (w *davWriter) discard() {
	if w.tmp != nil {
		w.tmp.Close()
		_ = os.Remove(w.tmp.Name())
		w.tmp = nil
	}
}

func (w *davWriter) Close() error {
	if w.settled {
		return nil
	}
	w.settled = true
	defer w.discard()
	if w.err != nil {
		return w.err
	}
	if w.fsys.r.Method == http.MethodPut && !w.fsys.body.complete {
		return errDavIncomplete
	}
	if len(w.buf) > 0 {
		if err := w.seal(); err != nil {
			return err
		}
	}
	size := w.off
	if size != w.guess {
		if err := w.reseal(size); err != nil {
			return err
		}
	}
	if err := w.tmp.Sync(); err != nil {
		return err
	}
	return w.commit(size)
}

// reseal re-encrypts the temp file for its real size, under a fresh salt.
func (w *davWriter) reseal(size int64) error {
	src := encryption.NewReader(w.tmp, w.aead, size, w.guess)
	dst, err := os.CreateTemp(w.fsys.a.stor.tmpDir(), "dav-")
	if err != nil {
		return err
	}
	aead, err := w.fsys.a.masterKey.Create(dst)
	if err == nil {
		_, err = encryption.EncryptStream(dst, aead, 0, size, size, src)
	}
	if err != nil {
		dst.Close()
		_ = os.Remove(dst.Name())
		return err
	}
	w.discard()
	w.tmp, w.aead, w.guess = dst, aead, size
	return nil
}

func (w *davWriter) commit(size int64) error {
	a, uid := w.fsys.a, w.fsys.u.ID
	var sniff io.Reader
	if blob, err := a.masterKey.Open(w.tmp.Name(), size); err == nil {
		defer blob.Close()
		sniff = blob
	}
	mt := detectMime(sniff, w.name)
	if w.mtime == 0 {
		w.mtime = now()
	}

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if w.folder != "" {
		if _, err := getFolder(tx, uid, w.folder); err != nil {
			return os.ErrNotExist // the folder was removed meanwhile
		}
	}
	// look again: another client may have created or removed the file meanwhile
	old, err := scanFile(tx.QueryRow(`SELECT `+fileCols+` FROM files WHERE user_id=? AND folder_id IS ? AND name=?`, uid, nullable(w.folder), w.name))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		old = nil
		if taken, err := nameTaken(tx, uid, w.folder, w.name); err != nil {
			return err
		} else if taken {
			return os.ErrExist // a folder took the name
		}
		if w.old != nil {
			w.id = newID()
		}
	case err != nil:
		return err
	default:
		if !w.fsys.u.can("delete") {
			return os.ErrPermission
		}
		w.id = old.ID
	}
	var oldSize int64
	if old != nil {
		oldSize = old.Size
	}
	if err := checkQuota(tx, uid, size-oldSize); err != nil {
		return err
	}
	if old != nil {
		_, err = tx.Exec(`UPDATE files SET size=?, mime=?, created_at=?, thumb=0 WHERE id=?`, size, mt, w.mtime, w.id)
	} else {
		_, err = tx.Exec(`INSERT INTO files(id, user_id, folder_id, name, size, mime, created_at) VALUES(?,?,?,?,?,?,?)`,
			w.id, uid, nullable(w.folder), w.name, size, mt, w.mtime)
	}
	if err != nil {
		return err
	}
	dst := a.filePath(w.id)
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	// set the old contents aside until the database agrees, so a failure
	// leaves the previous version intact
	bak := ""
	if old != nil {
		bak = filepath.Join(a.stor.tmpDir(), "dav-old-"+randString(12))
		if err := os.Rename(dst, bak); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	restore := func() {
		if bak != "" {
			_ = os.Rename(bak, dst)
		} else {
			_ = os.Remove(dst)
		}
	}
	if err := os.Rename(w.tmp.Name(), dst); err != nil {
		restore()
		return err
	}
	if err := tx.Commit(); err != nil {
		restore()
		return err
	}
	w.tmp.Close()
	w.tmp = nil
	if bak != "" {
		_ = os.Remove(bak)
		_ = os.Remove(a.thumbPath(w.id))
	}
	a.queueThumb(w.id)
	a.logEvent(w.fsys.r, Event{Actor: uid, Kind: "file_uploaded", Target: w.name, Detail: map[string]any{"size": size, "via": "WebDAV"}})
	return nil
}
