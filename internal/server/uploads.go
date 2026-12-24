package server

import (
	"crypto/cipher"
	"database/sql"
	"errors"
	"hash/fnv"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"tossr/internal/encryption"
	"tossr/internal/size"
)

type uploadReq struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Path string `json:"path"` // optional relative path for folder uploads ("a/b/file.txt")
}

type uploadSlot struct {
	ID    string `json:"id"`
	Token string `json:"token"`
	Name  string `json:"name"`
}

type uploadRow struct {
	ID, TokenHash, UserID, FolderID, DropID, SubmissionID, Name string
	Size, Received                                              int64
	StripMetadata, Public                                       bool
}

// privacy options for uploads, set by the owner of a drop or link
type privacy struct {
	StripMetadata bool `json:"strip_metadata"` // remove location etc. from photos
	RandomNames   bool `json:"random_names"`   // replace file names
	HideIP        bool `json:"hide_ip"`        // don't record the sender's address or device
}

func (a *App) createUploadSlot(q querier, userID, folderID, dropID, submissionID, name string, size int64, public bool, p privacy) (*uploadSlot, error) {
	s := &uploadSlot{ID: newID(), Token: randToken(24), Name: name}
	if p.RandomNames {
		name = randomFileName(name)
	}
	_, err := q.Exec(`INSERT INTO uploads(id, token_hash, user_id, folder_id, drop_id, submission_id, name, size, received, created_at, strip_metadata, public_upload)
		VALUES(?,?,?,?,?,?,?,?,0,?,?,?)`, s.ID, hashToken(s.Token), userID, nullable(folderID), nullable(dropID), nullable(submissionID), name, size, now(), p.StripMetadata, public)
	return s, err
}

func (a *App) validateSizes(files []uploadReq) (int64, error) {
	if len(files) == 0 {
		return 0, errf(400, "no files")
	}
	if len(files) > 5000 {
		return 0, errf(400, "too many files in one batch")
	}
	var total int64
	for _, f := range files {
		if f.Size < 0 {
			return 0, errf(400, "invalid size")
		}
		if a.settings().MaxFileSize > 0 && f.Size > a.settings().MaxFileSize {
			return 0, errf(413, "%s is larger than the server limit of %s", sanitizeName(f.Name), size.Format(a.settings().MaxFileSize))
		}
		total += f.Size
	}
	return total, nil
}

// POST /api/uploads — owner uploads into their own storage.
func (a *App) handleInitUpload(w http.ResponseWriter, r *http.Request, u *User) error {
	var body struct {
		Duration int64       `json:"duration"`
		Once     bool        `json:"once"`
		FolderID string      `json:"folder_id"`
		Files    []uploadReq `json:"files"`
	}
	if err := requirePerm(u, "upload"); err != nil {
		return err
	}
	if err := a.requireStorage(); err != nil {
		return err
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	total, err := a.validateSizes(body.Files)
	if err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if body.FolderID != "" {
		if _, err := getFolder(tx, u.ID, body.FolderID); err != nil {
			return err
		}
	}
	if err := checkQuota(tx, u.ID, total); err != nil {
		return err
	}
	token := ""
	if body.Duration != 0 {
		if err := requirePerm(u, "share"); err != nil {
			return err
		}
		if err := requirePerm(u, "delete"); err != nil {
			return err
		}
		if body.Duration != 3600 && body.Duration != 86400 {
			return errf(400, "invalid duration")
		}
		token = randToken(24)
		if _, err := tx.Exec("INSERT INTO transfers(token,user_id,expires,once_only) VALUES(?,?,?,?)", token, u.ID, now()+body.Duration, body.Once); err != nil {
			return err
		}
	}
	slots := make([]*uploadSlot, 0, len(body.Files))
	dirCache := map[string]string{"": body.FolderID}
	for _, f := range body.Files {
		folder := body.FolderID
		if dir := path.Dir(strings.Trim(path.Clean("/"+strings.ReplaceAll(f.Path, "\\", "/")), "/")); f.Path != "" && dir != "." && dir != "" {
			if folder, err = a.mkdirAll(tx, u.ID, dir, dirCache); err != nil {
				return err
			}
		}
		s, err := a.createUploadSlot(tx, u.ID, folder, "", "", sanitizeName(f.Name), f.Size, false, privacy{StripMetadata: u.StripMetadata})
		if err != nil {
			return err
		}
		if token != "" {
			if _, err := tx.Exec("UPDATE uploads SET transfer=? WHERE id=?", token, s.ID); err != nil {
				return err
			}
		}
		slots = append(slots, s)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	dest := "Files"
	if body.FolderID != "" {
		if f, err := getFolder(a.db, u.ID, body.FolderID); err == nil {
			dest = f.Name
		}
	}
	detail := map[string]any{"files": len(body.Files), "size": total, "to": dest}
	if len(body.Files) == 1 {
		detail["name"] = sanitizeName(body.Files[0].Name)
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "upload", Target: dest, Detail: detail})
	return writeJSON(w, 200, map[string]any{"transfer": token, "uploads": slots, "chunk_size": a.settings().ChunkSize})
}

func (a *App) mkdirAll(q querier, userID, dir string, cache map[string]string) (string, error) {
	if id, ok := cache[dir]; ok {
		return id, nil
	}
	parent := cache[""]
	if p := path.Dir(dir); p != "." {
		var err error
		if parent, err = a.mkdirAll(q, userID, p, cache); err != nil {
			return "", err
		}
	}
	id, err := ensureFolder(q, userID, parent, path.Base(dir))
	if err != nil {
		return "", err
	}
	cache[dir] = id
	return id, nil
}

var uploadLocks [256]sync.Mutex

func (a *App) lockUpload(id string) func() {
	h := fnv.New32a()
	h.Write([]byte(id))
	mu := &uploadLocks[h.Sum32()%uint32(len(uploadLocks))]
	mu.Lock()
	return mu.Unlock
}

func (a *App) loadUpload(id, token string) (*uploadRow, error) {
	u := &uploadRow{}
	err := a.db.QueryRow(`SELECT id, token_hash, user_id, COALESCE(folder_id,''), COALESCE(drop_id,''), COALESCE(submission_id,''), name, size, received, strip_metadata, public_upload
		FROM uploads WHERE id=?`, id).Scan(&u.ID, &u.TokenHash, &u.UserID, &u.FolderID, &u.DropID, &u.SubmissionID, &u.Name, &u.Size, &u.Received, &u.StripMetadata, &u.Public)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !tokenMatches(token, u.TokenHash)) {
		return nil, errf(404, "upload not found or expired")
	}
	return u, err
}

// PUT /api/uploads/{id}?offset=N — append a chunk. Authenticated by X-Upload-Token,
// so it works for both owners and anonymous drop uploaders.
func (a *App) handleChunk(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	unlock := a.lockUpload(id)
	defer unlock()
	up, err := a.loadUpload(id, r.Header.Get("X-Upload-Token"))
	if err != nil {
		return err
	}
	if err := a.requireStorage(); err != nil {
		return err // the browser retries 5xx with backoff
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset != up.Received {
		return &apiError{Code: 409, Msg: "offset mismatch", Data: map[string]any{"received": up.Received}}
	}
	// Retrying a failed scan must preserve the final partial segment.
	if offset > 0 && offset == up.Size {
		if n, _ := r.Body.Read(make([]byte, 1)); n != 0 {
			return errf(413, "chunk too large")
		}
		return a.finishUpload(w, up)
	}
	remaining := up.Size - up.Received
	limit := min(remaining, a.settings().ChunkSize)

	// chunks are encrypted on arrival; plaintext never touches the disk
	fh, err := os.OpenFile(a.tmpPath(up.ID), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer fh.Close()
	var aead cipher.AEAD
	if offset == 0 {
		aead, err = a.masterKey.Create(fh)
	} else {
		aead, err = a.masterKey.Resume(fh)
	}
	if err != nil {
		return err
	}
	if err := fh.Truncate(encryption.Offset(offset)); err != nil { // drop anything not acknowledged earlier
		return err
	}
	body := io.LimitReader(r.Body, limit)
	end, copyErr := encryption.EncryptStream(fh, aead, offset, offset+limit, up.Size, body)
	if copyErr != nil {
		_ = fh.Truncate(encryption.Offset(offset))
		return errClientGone
	}
	if extra, _ := r.Body.Read(make([]byte, 1)); extra > 0 {
		_ = fh.Truncate(encryption.Offset(offset))
		return errf(413, "chunk too large")
	}
	if end > offset {
		if _, err := a.db.Exec(`UPDATE uploads SET received=?,touched=? WHERE id=?`, end, now(), up.ID); err != nil {
			return err
		}
		up.Received = end
	}
	if up.Received < up.Size {
		return writeJSON(w, 200, map[string]any{"received": up.Received, "done": false})
	}
	if err := fh.Sync(); err != nil {
		return err
	}
	fh.Close()
	return a.finishUpload(w, up)
}

func (a *App) finishUpload(w http.ResponseWriter, up *uploadRow) error {
	if addr := os.Getenv("TOSSR_CLAMAV"); up.Public && addr != "" {
		if err := a.scanPublic(addr, up); err != nil {
			return err
		}
	}
	f, err := a.finalizeUpload(up)
	if err != nil {
		return err
	}
	a.queueThumb(f.ID)
	return writeJSON(w, 200, map[string]any{"received": up.Received, "done": true, "file": f})
}

// detectMime guesses a type from the extension, falling back to sniffing the
// first bytes of the (decrypted) content when r is given.
func detectMime(r io.Reader, name string) string {
	if m := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); m != "" {
		return m
	}
	if r == nil {
		return "application/octet-stream"
	}
	buf := make([]byte, 512)
	n, _ := io.ReadFull(r, buf)
	return http.DetectContentType(buf[:n])
}

// sniffBlob detects a stored file's type from its first bytes.
func (a *App) sniffBlob(p string, size int64) string {
	blob, err := a.masterKey.Open(p, size)
	if err != nil {
		return ""
	}
	defer blob.Close()
	buf := make([]byte, 512)
	n, _ := io.ReadFull(blob, buf)
	return http.DetectContentType(buf[:n])
}

func (a *App) finalizeUpload(up *uploadRow) (*File, error) {
	var sniff io.Reader
	if blob, err := a.masterKey.Open(a.tmpPath(up.ID), up.Size); err == nil {
		defer blob.Close()
		sniff = blob
	}
	mt := detectMime(sniff, up.Name)
	if up.StripMetadata {
		// go by the content, not the name: a photo renamed to .txt still has its location
		if size, err := a.scrubBlob(a.tmpPath(up.ID), up.Size, a.sniffBlob(a.tmpPath(up.ID), up.Size)); err != nil {
			log.Printf("upload %s: couldn't remove metadata: %v", up.ID, err)
		} else {
			up.Size = size
		}
	}
	tx, err := a.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var valid bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM uploads WHERE id=? AND (transfer IS NULL OR transfer IN (SELECT token FROM transfers WHERE expires>?)))", up.ID, now()).Scan(&valid); err != nil {
		return nil, err
	}
	if !valid {
		return nil, errf(410, "upload expired")
	}
	folder := up.FolderID
	if folder == "" && up.DropID != "" {
		// destination folder was removed while uploading; recreate it
		var sf string
		_ = tx.QueryRow(`SELECT COALESCE(folder_id,'') FROM submissions WHERE id=?`, up.SubmissionID).Scan(&sf)
		folder = sf
		if folder == "" {
			if folder, err = a.ensureDropFolder(tx, up.DropID); err != nil {
				return nil, err
			}
		}
	}
	name, err := uniqueName(tx, up.UserID, folder, up.Name)
	if err != nil {
		return nil, err
	}
	f := &File{ID: newID(), UserID: up.UserID, FolderID: folder, Name: name, Size: up.Size, Mime: mt,
		DropID: up.DropID, SubmissionID: up.SubmissionID, CreatedAt: now()}
	if _, err := tx.Exec(`INSERT INTO files(id, user_id, folder_id, name, size, mime, drop_id, submission_id, created_at,transfer) VALUES(?,?,?,?,?,?,?,?,?,(SELECT transfer FROM uploads WHERE id=?))`,
		f.ID, f.UserID, nullable(f.FolderID), f.Name, f.Size, f.Mime, nullable(f.DropID), nullable(f.SubmissionID), f.CreatedAt, up.ID); err != nil {
		return nil, err
	}
	if up.DropID != "" && ownerActive(tx, up.UserID, "organize") {
		if _, err := tx.Exec("INSERT INTO file_tags(file_id,tag_id) SELECT ?,tag_id FROM drop_tags WHERE drop_id=?", f.ID, up.DropID); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(`DELETE FROM uploads WHERE id=?`, up.ID); err != nil {
		return nil, err
	}
	if up.SubmissionID != "" {
		if _, err := tx.Exec(`UPDATE submissions SET file_count=file_count+1, total_size=total_size+? WHERE id=?`, up.Size, up.SubmissionID); err != nil {
			return nil, err
		}
	}
	dst := a.filePath(f.ID)
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return nil, err
	}
	if err := os.Rename(a.tmpPath(up.ID), dst); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		_ = os.Rename(dst, a.tmpPath(up.ID))
		return nil, err
	}
	return f, nil
}

// DELETE /api/uploads/{id} — cancel an in-progress upload.
func (a *App) handleCancelUpload(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	unlock := a.lockUpload(id)
	defer unlock()
	up, err := a.loadUpload(id, r.Header.Get("X-Upload-Token"))
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`DELETE FROM uploads WHERE id=?`, up.ID); err != nil {
		return err
	}
	_ = os.Remove(a.tmpPath(up.ID))
	return writeJSON(w, 200, map[string]any{"ok": true})
}
