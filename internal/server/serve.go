package server

import (
	"archive/zip"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"tossr/internal/encryption"
	"tossr/internal/imaging"
)

// ---------- serving ----------

// inlineSafe reports whether a mime type may be rendered by the browser.
func inlineSafe(m string) (string, bool) {
	base, _, _ := mime.ParseMediaType(m)
	switch {
	case base == "image/svg+xml":
		return "", false
	case strings.HasPrefix(base, "image/"), strings.HasPrefix(base, "video/"), strings.HasPrefix(base, "audio/"), base == "application/pdf":
		return base, true
	case strings.HasPrefix(base, "text/"), base == "application/json", base == "application/xml":
		return "text/plain; charset=utf-8", true
	}
	return "", false
}

func (a *App) serveFile(w http.ResponseWriter, r *http.Request, f *File, inline bool) error {
	return a.serveCheckedFile(w, r, f, inline, nil)
}

func (a *App) serveCheckedFile(w http.ResponseWriter, r *http.Request, f *File, inline bool, beforeSend func() error) error {
	if err := a.requireStorage(); err != nil {
		return err
	}
	fh, err := a.masterKey.Open(a.filePath(f.ID), f.Size)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errf(404, "file content is missing on disk")
		}
		if errors.Is(err, encryption.ErrCorrupt) {
			return errf(500, "file failed its integrity check (wrong encryption key or damaged data)")
		}
		return err
	}
	defer fh.Close()
	if inline && r.URL.Query().Get("archive") == "1" {
		return listArchive(w, fh, f.Size)
	}
	// authenticate the first segment before committing to a 200 response
	if _, err := fh.Read(make([]byte, 1)); err != nil && f.Size > 0 {
		return errf(500, "file failed its integrity check (wrong encryption key or damaged data)")
	}
	_, _ = fh.Seek(0, io.SeekStart)
	if beforeSend != nil {
		if err := beforeSend(); err != nil {
			return err
		}
	}
	h := w.Header()
	disp := "attachment"
	ctype := "application/octet-stream"
	if inline {
		if ct, ok := inlineSafe(f.Mime); ok {
			disp, ctype = "inline", ct
		}
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": f.Name}))
	h.Set("X-Content-Type-Options", "nosniff")
	if ctype != "application/pdf" {
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	}
	h.Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", time.Unix(f.CreatedAt, 0), fh)
	return nil
}

func (a *App) serveZip(w http.ResponseWriter, name string, files []*File) error {
	if err := a.requireStorage(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".zip"}))
	zw := zip.NewWriter(w)
	for _, f := range files {
		fh, err := a.masterKey.Open(a.filePath(f.ID), f.Size)
		if err != nil {
			log.Printf("zip: open %s: %v", f.ID, err)
			continue
		}
		p := f.Path
		if p == "" {
			p = f.Name
		}
		hdr := &zip.FileHeader{Name: p, Method: zip.Store, Modified: time.Unix(f.CreatedAt, 0)}
		hdr.SetMode(0o644)
		zf, err := zw.CreateHeader(hdr)
		if err == nil {
			_, err = copyCtx(zf, fh)
		}
		fh.Close()
		if err != nil {
			return errClientGone
		}
	}
	if err := zw.Close(); err != nil {
		return errClientGone
	}
	return nil
}

// ---------- photo cleaning and multi-file downloads ----------

// cleanMu keeps two cleanings of the same stored file from racing.
var cleanMu sync.Mutex

// POST /api/files/{id}/clean — remove location and camera details from a photo already stored.
func (a *App) handleCleanFile(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "upload"); err != nil {
		return err
	}
	if err := a.requireStorage(); err != nil {
		return err
	}
	f, err := a.getFile(u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	cleanMu.Lock()
	defer cleanMu.Unlock()
	p := a.filePath(f.ID)
	// go by the content, not the name, as uploads do
	kind := a.sniffBlob(p, f.Size)
	if !imaging.CanStrip(kind) {
		return errf(400, "only JPEG, PNG and WebP photos can be cleaned")
	}
	size, err := a.scrubBlob(p, f.Size, kind)
	if err != nil {
		if errors.Is(err, imaging.ErrBadImage) {
			return errf(400, "this photo couldn't be read")
		}
		return err
	}
	if _, err := a.db.Exec(`UPDATE files SET size=? WHERE id=?`, size, f.ID); err != nil {
		return err
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "file_cleaned", Target: f.Name, Detail: map[string]any{"saved": f.Size - size}})
	f.Size = size
	return writeJSON(w, 200, f)
}

// GET /api/zip?files=a,b&folders=c — several files and folders in one zip.
func (a *App) handleZipSelection(w http.ResponseWriter, r *http.Request, u *User) error {
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, ",")
	}
	fileIDs, folderIDs := split(r.URL.Query().Get("files")), split(r.URL.Query().Get("folders"))
	if len(fileIDs)+len(folderIDs) == 0 {
		return errf(400, "nothing selected")
	}
	if len(fileIDs)+len(folderIDs) > 2000 {
		return errf(400, "too many items selected")
	}
	var out []*File
	used := map[string]bool{}
	// selected items can come from different folders (search): keep names apart
	unique := func(name string) string {
		n := name
		for i := 2; used[strings.ToLower(n)]; i++ {
			ext := path.Ext(name)
			n = strings.TrimSuffix(name, ext) + " (" + strconv.Itoa(i) + ")" + ext
		}
		used[strings.ToLower(n)] = true
		return n
	}
	for _, id := range folderIDs {
		f, err := getFolder(a.db, u.ID, id)
		if err != nil {
			return err
		}
		files, err := subtreeFiles(a.db, u.ID, f.ID)
		if err != nil {
			return err
		}
		dir := unique(f.Name)
		for _, x := range files {
			x.Path = path.Join(dir, x.Path)
		}
		out = append(out, files...)
	}
	for _, id := range fileIDs {
		f, err := a.getFile(u.ID, id)
		if err != nil {
			return err
		}
		f.Path = unique(f.Name)
		out = append(out, f)
	}
	a.logEvent(r, Event{Actor: u.ID, Kind: "selection_downloaded", Target: "Files",
		Detail: map[string]any{"files": len(out), "items": len(fileIDs) + len(folderIDs)}})
	return a.serveZip(w, "tossr-"+time.Now().Format("2006-01-02"), out)
}

// zip.NewReader only needs the directory. Bound metadata reads even on malformed archives.
type zipDirectory struct {
	io.ReadSeeker
	remaining int
}

func (d *zipDirectory) ReadAt(p []byte, off int64) (int, error) {
	if len(p) > d.remaining {
		return 0, errors.New("archive directory too large")
	}
	d.remaining -= len(p)
	if _, err := d.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	return io.ReadFull(d, p)
}
func listArchive(w http.ResponseWriter, src io.ReadSeeker, size int64) error {
	z, err := zip.NewReader(&zipDirectory{src, 4 << 20}, size)
	if err != nil || len(z.File) > 10000 {
		return errf(422, "Invalid or oversized ZIP directory")
	}
	entries := make([]string, 0, len(z.File))
	for _, f := range z.File {
		entries = append(entries, f.Name+"  ("+strconv.FormatUint(f.UncompressedSize64, 10)+" bytes)")
	}
	return writeJSON(w, 200, entries)
}
