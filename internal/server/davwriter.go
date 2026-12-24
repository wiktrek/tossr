package server

import (
	"crypto/cipher"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"tossr/internal/encryption"

	"golang.org/x/net/webdav"
)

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
	old, err := scanFile(tx.QueryRow(`SELECT `+fileCols+` FROM files WHERE user_id=? AND folder_id IS ? AND name=? AND transfer IS NULL`, uid, nullable(w.folder), w.name))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		old = nil
		if taken, err := nameTaken(tx, uid, w.folder, w.name); err != nil {
			return err
		} else if taken {
			return os.ErrExist // a folder or temporary transfer owns the name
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
