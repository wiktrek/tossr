package server

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"tossr/internal/encryption"

	"golang.org/x/net/webdav"
)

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
