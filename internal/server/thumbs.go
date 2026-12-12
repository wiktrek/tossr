package server

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tossr/internal/encryption"
	"tossr/internal/imaging"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// Thumbnails: small JPEGs for image files, generated in the background after
// an upload and stored encrypted next to the files, like everything else.
// files.thumb is 0 while not tried yet, -1 when no thumbnail can be made, and
// otherwise the thumbnail's size in bytes (needed to decrypt it).

const (
	thumbMax       = 400        // longest side in pixels
	thumbMaxPixels = 40_000_000 // skip larger images: decoding needs ~4 bytes per pixel
	thumbMaxBytes  = 200 << 20
)

var thumbMimes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true, "image/bmp": true, "image/tiff": true,
}

func (s *storage) thumbsDir() string      { return filepath.Join(s.root, "thumbs") }
func (a *App) thumbPath(id string) string { return filepath.Join(a.stor.thumbsDir(), id[:2], id) }

// queueThumb asks the background worker for a thumbnail. If the queue is
// full the file is picked up later by the cleanup job.
func (a *App) queueThumb(id string) {
	select {
	case a.thumbQueue <- id:
	default:
	}
}

func (a *App) thumbWorker() {
	for id := range a.thumbQueue {
		var size, thumb int64
		var mt string
		if err := a.db.QueryRow(`SELECT size, mime, thumb FROM files WHERE id=?`, id).Scan(&size, &mt, &thumb); err != nil || thumb != 0 {
			continue
		}
		if !a.stor.available.Load() {
			continue
		}
		start := time.Now()
		n, err := a.makeThumb(id, size, mt)
		if err != nil {
			n = -1
			if !errors.Is(err, errNoThumb) {
				log.Printf("thumbnail %s: %v", id, err)
			}
		} else if d := time.Since(start); d > 5*time.Second {
			log.Printf("thumbnail %s took %s", id, d.Round(time.Millisecond))
		}
		_, _ = a.db.Exec(`UPDATE files SET thumb=? WHERE id=? AND thumb=0`, n, id)
	}
}

var errNoThumb = errors.New("no thumbnail for this file")

func (a *App) makeThumb(id string, size int64, mt string) (int64, error) {
	base, _, _ := strings.Cut(mt, ";")
	if !thumbMimes[strings.TrimSpace(base)] || size > thumbMaxBytes || size == 0 {
		return 0, errNoThumb
	}
	blob, err := a.masterKey.Open(a.filePath(id), size)
	if err != nil {
		return 0, err
	}
	defer blob.Close()
	cfg, _, err := image.DecodeConfig(blob)
	if err != nil {
		return 0, errNoThumb // not actually a decodable image
	}
	if cfg.Width*cfg.Height > thumbMaxPixels || cfg.Width == 0 || cfg.Height == 0 {
		return 0, errNoThumb
	}
	orient := 1
	if base == "image/jpeg" {
		_, _ = blob.Seek(0, io.SeekStart)
		orient = imaging.ExifOrientation(io.LimitReader(blob, 256<<10))
	}
	_, _ = blob.Seek(0, io.SeekStart)
	src, _, err := image.Decode(blob)
	if err != nil {
		return 0, errNoThumb
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > thumbMax || h > thumbMax {
		if w >= h {
			w, h = thumbMax, max(1, h*thumbMax/w)
		} else {
			w, h = max(1, w*thumbMax/h), thumbMax
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src) // transparent PNGs on white
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)
	out := imaging.Orient(dst, orient)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 80}); err != nil {
		return 0, err
	}
	n := int64(buf.Len())
	if err := a.writeEncrypted(a.thumbPath(id), buf.Bytes()); err != nil {
		return 0, err
	}
	return n, nil
}

// writeEncrypted stores data encrypted at path, atomically.
func (a *App) writeEncrypted(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp := filepath.Join(a.stor.tmpDir(), "w-"+randString(12))
	f, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	aead, err := a.masterKey.Create(f)
	if err == nil {
		_, err = encryption.EncryptStream(f, aead, 0, int64(len(data)), int64(len(data)), bytes.NewReader(data))
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (a *App) serveThumb(w http.ResponseWriter, r *http.Request, f *File) error {
	if f.ThumbSize <= 0 {
		return errNotFound
	}
	if err := a.requireStorage(); err != nil {
		return err
	}
	blob, err := a.masterKey.Open(a.thumbPath(f.ID), f.ThumbSize)
	if err != nil {
		return errNotFound
	}
	defer blob.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Unix(f.CreatedAt, 0), blob)
	return nil
}

func (a *App) handleThumb(w http.ResponseWriter, r *http.Request, u *User) error {
	f, err := a.getFile(u.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	return a.serveThumb(w, r, f)
}

// backfillThumbs queues images that don't have a thumbnail yet (uploaded
// before this feature, or missed because the queue was full).
func (a *App) backfillThumbs() {
	rows, err := a.db.Query(`SELECT id FROM files WHERE thumb=0 AND mime LIKE 'image/%' ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		a.queueThumb(id)
	}
}
