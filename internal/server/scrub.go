package server

import (
	"errors"
	"io"
	"os"
	"path"
	"strings"

	"tossr/internal/encryption"
	"tossr/internal/imaging"
)

type countWriter struct{ n int64 }

func (c *countWriter) Write(p []byte) (int, error) { c.n += int64(len(p)); return len(p), nil }

// scrubBlob removes metadata from a stored (encrypted) image in place and
// returns its new size. Unsupported types are left alone.
func (a *App) scrubBlob(p string, size int64, mime string) (int64, error) {
	if !imaging.CanStrip(mime) {
		return size, nil
	}
	src, err := a.masterKey.Open(p, size)
	if err != nil {
		return size, err
	}
	defer src.Close()
	// first pass for the new size, which the encryption needs up front
	var cw countWriter
	if err := imaging.StripMetadata(mime, src, &cw); err != nil {
		return size, err
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return size, err
	}
	out := p + ".clean"
	f, err := os.OpenFile(out, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return size, err
	}
	fail := func(err error) (int64, error) {
		f.Close()
		_ = os.Remove(out)
		return size, err
	}
	aead, err := a.masterKey.Create(f)
	if err != nil {
		return fail(err)
	}
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		pw.CloseWithError(imaging.StripMetadata(mime, src, pw))
		close(done)
	}()
	n, err := encryption.EncryptStream(f, aead, 0, cw.n, cw.n, pr)
	pr.Close()
	<-done
	if err == nil && n != cw.n {
		err = errors.New("cleaned image changed size between passes")
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		return fail(err)
	}
	f.Close()
	if err := os.Rename(out, p); err != nil {
		return fail(err)
	}
	return cw.n, nil
}

// randomFileName replaces a name with random characters, keeping a simple
// extension so the file still opens with the right app.
func randomFileName(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if len(ext) > 10 || strings.ContainsAny(ext, " ()[]{}") {
		ext = ""
	}
	return randString(12) + ext
}
