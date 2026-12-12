package main

import (
	"bytes"
	"encoding/binary"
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
	blob, err := a.openBlob(a.filePath(id), size)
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
		orient = exifOrientation(io.LimitReader(blob, 256<<10))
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
	out := orientImage(dst, orient)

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
	aead, err := a.newEncryptedFile(f)
	if err == nil {
		_, err = encryptStream(f, aead, 0, int64(len(data)), int64(len(data)), bytes.NewReader(data))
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

// exifOrientation reads the EXIF orientation tag (1–8) from a JPEG, or 1.
func exifOrientation(r io.Reader) int {
	data, err := io.ReadAll(r)
	if err != nil || len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xD8 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			i += 2
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // image data starts; no EXIF before it
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[i+2:]))
		end := i + 2 + segLen
		if segLen < 2 || end > len(data) {
			return 1
		}
		if marker == 0xE1 && segLen > 8 && string(data[i+4:i+10]) == "Exif\x00\x00" {
			return tiffOrientation(data[i+10 : end])
		}
		i = end
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	ifd := int(bo.Uint32(t[4:]))
	if ifd+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[ifd:]))
	for k := 0; k < n; k++ {
		e := ifd + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orientImage applies an EXIF orientation so the thumbnail is upright.
func orientImage(src *image.RGBA, o int) image.Image {
	if o <= 1 || o > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(x, y))
		}
	}
	return dst
}

func (a *App) serveThumb(w http.ResponseWriter, r *http.Request, f *File) error {
	if f.ThumbSize <= 0 {
		return errNotFound
	}
	if err := a.requireStorage(); err != nil {
		return err
	}
	blob, err := a.openBlob(a.thumbPath(f.ID), f.ThumbSize)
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
