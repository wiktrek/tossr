// Package encryption is how tossr encrypts files at rest.
//
// Every stored file (and every in-progress upload) is encrypted with
// AES-256-GCM in independent 64 KiB segments, so files can be written
// incrementally (chunked uploads) and read at random offsets (HTTP range
// requests, video seeking) without decrypting the whole file.
//
// Layout:  "TSR1" | salt(16) | seg0 ciphertext+tag | seg1 ... | segN
//
//	file key    = HMAC-SHA256(master key, "tossr/file/v1" | salt)
//	nonce(i)    = 4 zero bytes | uint64 big-endian segment index
//	AAD         = uint64 big-endian plaintext size of the whole file
//
// A fresh random salt per file means a fresh key per file, so the
// counter-based nonces are never reused under the same key. Binding the
// total size into the AAD makes truncation/extension detectable, and GCM
// authenticates every segment, so tampered data fails to decrypt.
package encryption

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
)

const (
	SegSize    = 64 << 10 // plaintext bytes per segment
	TagSize    = 16       // GCM tag added to each segment
	HeaderSize = 4 + 16   // magic and salt
	magic      = "TSR1"
)

// ErrCorrupt means stored data is damaged or was encrypted with another key.
var ErrCorrupt = errors.New("stored file failed integrity check")

// Key is the 32-byte master key every file key is derived from.
type Key []byte

// LoadMasterKey reads TOSSR_ENCRYPTION_KEY or the file named by
// TOSSR_ENCRYPTION_KEY_FILE (base64 or hex, 32 bytes), or falls back to
// <data>/master.key, generating it on first start. inData reports the
// fallback, which is weaker: the key sits next to the data it protects.
func LoadMasterKey(path string) (key Key, inData bool, err error) {
	v, from := strings.TrimSpace(os.Getenv("TOSSR_ENCRYPTION_KEY")), "TOSSR_ENCRYPTION_KEY"
	if f := os.Getenv("TOSSR_ENCRYPTION_KEY_FILE"); v == "" && f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, false, fmt.Errorf("TOSSR_ENCRYPTION_KEY_FILE: %w", err)
		}
		v, from = strings.TrimSpace(string(b)), f
	}
	if v != "" {
		for _, dec := range []func(string) ([]byte, error){base64.StdEncoding.DecodeString, base64.RawURLEncoding.DecodeString, hex.DecodeString} {
			if k, err := dec(v); err == nil && len(k) == 32 {
				return k, false, nil
			}
		}
		return nil, false, fmt.Errorf("%s must hold a 32-byte key, base64 or hex encoded (create one with: tossr key)", from)
	}
	k, err := os.ReadFile(path)
	if err == nil {
		if len(k) != 32 {
			return nil, true, fmt.Errorf("%s is corrupt (expected 32 bytes)", path)
		}
		return k, true, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, true, err
	}
	k = make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, true, err
	}
	if err := createMasterKey(path, k); err != nil {
		return nil, true, err
	}
	log.Printf("generated encryption key at %s — back it up; without it stored files can't be decrypted", path)
	return k, true, nil
}

// A second startup must never overwrite a key created after our initial read.
func createMasterKey(path string, key Key) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(key)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

// NewKeyText returns a fresh encryption key, base64 encoded.
func NewKeyText() string {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(k)
}

func (k Key) fileAEAD(salt []byte) (cipher.AEAD, error) {
	m := hmac.New(sha256.New, k)
	m.Write([]byte("tossr/file/v1"))
	m.Write(salt)
	block, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Nonce is the GCM nonce of segment i.
func Nonce(i int64) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n[4:], uint64(i))
	return n
}

// AAD is the additional data binding every segment to the file's total size.
func AAD(size int64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(size))
	return b
}

// Offset is where plaintext offset off (a segment boundary) starts on disk.
func Offset(off int64) int64 { return HeaderSize + off/SegSize*(SegSize+TagSize) }

// Create writes a fresh header (new salt, so a new file key) to f and returns the file's AEAD.
func (k Key) Create(f *os.File) (cipher.AEAD, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	if err := f.Truncate(0); err != nil {
		return nil, err
	}
	if _, err := f.WriteAt(append([]byte(magic), salt...), 0); err != nil {
		return nil, err
	}
	return k.fileAEAD(salt)
}

// Resume reads f's header and returns its AEAD, to continue writing it.
func (k Key) Resume(f *os.File) (cipher.AEAD, error) {
	hdr := make([]byte, HeaderSize)
	if _, err := f.ReadAt(hdr, 0); err != nil || string(hdr[:4]) != magic {
		return nil, ErrCorrupt
	}
	return k.fileAEAD(hdr[4:])
}

// EncryptStream reads plaintext from r and writes it to f from plaintext
// offset off (a segment boundary) up to end, for a file of fileSize bytes.
// Only whole segments (or the file's final short segment) are written; a
// trailing partial segment is discarded, so the caller resumes from the
// returned offset.
func EncryptStream(f *os.File, aead cipher.AEAD, off, end, fileSize int64, r io.Reader) (int64, error) {
	if off < 0 || end < off || end > fileSize || (off < end && off%SegSize != 0) {
		return off, errors.New("invalid encryption range")
	}
	buf := make([]byte, min(int64(SegSize), fileSize-off)+TagSize)
	aad := AAD(fileSize)
	for off < end {
		want := min(int64(SegSize), fileSize-off)
		if want > end-off {
			break
		}
		n, err := io.ReadFull(r, buf[:want])
		if int64(n) < want {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return off, nil
			}
			return off, err
		}
		out := aead.Seal(buf[:0], Nonce(off/SegSize), buf[:n], aad)
		if _, err := f.WriteAt(out, Offset(off)); err != nil {
			return off, err
		}
		off += want
	}
	return off, nil
}

// Reader gives random-access plaintext reads over an encrypted file.
type Reader struct {
	f       *os.File
	aead    cipher.AEAD
	size    int64
	pos     int64
	cur     int64 // index of the decrypted segment in plain, -1 if none
	ct      []byte
	plain   []byte
	aadSize []byte
}

// Open opens the encrypted file at path, which holds size plaintext bytes.
func (k Key) Open(path string, size int64) (*Reader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	aead, err := k.Resume(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return NewReader(f, aead, size, size), nil
}

// NewReader reads size plaintext bytes from f, whose segments were sealed for
// a file of aadSize bytes (normally the same as size).
func NewReader(f *os.File, aead cipher.AEAD, size, aadSize int64) *Reader {
	return &Reader{f: f, aead: aead, size: size, cur: -1, ct: make([]byte, max(0, min(int64(SegSize), size))+TagSize), aadSize: AAD(aadSize)}
}

func (d *Reader) Read(p []byte) (int, error) {
	if d.pos >= d.size {
		return 0, io.EOF
	}
	idx := d.pos / SegSize
	if idx != d.cur {
		// Reading ciphertext overwrites the cached plaintext, even on failure.
		d.cur = -1
		n := min(int64(SegSize), d.size-idx*SegSize) + TagSize
		if _, err := d.f.ReadAt(d.ct[:n], Offset(idx*SegSize)); err != nil {
			return 0, ErrCorrupt
		}
		plain, err := d.aead.Open(d.ct[:0], Nonce(idx), d.ct[:n], d.aadSize)
		if err != nil {
			return 0, ErrCorrupt
		}
		d.plain, d.cur = plain, idx
	}
	n := copy(p, d.plain[d.pos-idx*SegSize:])
	d.pos += int64(n)
	return n, nil
}

func (d *Reader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += d.pos
	case io.SeekEnd:
		offset += d.size
	}
	if offset < 0 {
		return 0, errors.New("negative seek")
	}
	d.pos = offset
	return offset, nil
}

func (d *Reader) Close() error { return d.f.Close() }

// Size is the on-disk size of an encrypted file holding size plaintext bytes.
func Size(size int64) int64 {
	segs := (size + SegSize - 1) / SegSize
	return HeaderSize + size + segs*TagSize
}
