package main

// Encryption at rest.
//
// Every stored file (and every in-progress upload) is encrypted with
// AES-256-GCM in independent 64 KiB segments, so files can be written
// incrementally (chunked uploads) and read at random offsets (HTTP range
// requests, video seeking) without decrypting the whole file.
//
// Layout:  "TSR1" | salt(16) | seg0 ciphertext+tag | seg1 ... | segN
//
//   file key    = HMAC-SHA256(master key, "tossr/file/v1" | salt)
//   nonce(i)    = 4 zero bytes | uint64 big-endian segment index
//   AAD         = uint64 big-endian plaintext size of the whole file
//
// A fresh random salt per file means a fresh key per file, so the
// counter-based nonces are never reused under the same key. Binding the
// total size into the AAD makes truncation/extension detectable, and GCM
// authenticates every segment, so tampered data fails to decrypt.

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
	segSize = 64 << 10
	tagSize = 16
	hdrSize = 4 + 16
	magic   = "TSR1"
)

var errCorrupt = errors.New("stored file failed integrity check")

// loadMasterKey reads TOSSR_ENCRYPTION_KEY or the file named by
// TOSSR_ENCRYPTION_KEY_FILE (base64 or hex, 32 bytes), or falls back to
// <data>/master.key, generating it on first start. inData reports the
// fallback, which is weaker: the key sits next to the data it protects.
func loadMasterKey(path string) (key []byte, inData bool, err error) {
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
	if err := os.WriteFile(path, k, 0o600); err != nil {
		return nil, true, err
	}
	log.Printf("generated encryption key at %s — back it up; without it stored files can't be decrypted", path)
	return k, true, nil
}

// newKeyText returns a fresh encryption key, base64 encoded.
func newKeyText() string {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(k)
}

func (a *App) fileAEAD(salt []byte) (cipher.AEAD, error) {
	m := hmac.New(sha256.New, a.masterKey)
	m.Write([]byte("tossr/file/v1"))
	m.Write(salt)
	block, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func segNonce(i int64) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n[4:], uint64(i))
	return n
}

func sizeAAD(size int64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(size))
	return b
}

// encOffset is where plaintext offset off (a segment boundary) starts on disk.
func encOffset(off int64) int64 { return hdrSize + off/segSize*(segSize+tagSize) }

// newEncryptedFile writes a fresh header and returns the file's AEAD.
func (a *App) newEncryptedFile(f *os.File) (cipher.AEAD, error) {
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
	return a.fileAEAD(salt)
}

func (a *App) openEncryptedFile(f *os.File) (cipher.AEAD, error) {
	hdr := make([]byte, hdrSize)
	if _, err := f.ReadAt(hdr, 0); err != nil || string(hdr[:4]) != magic {
		return nil, errCorrupt
	}
	return a.fileAEAD(hdr[4:])
}

// encryptStream reads plaintext from r and writes it to f from plaintext
// offset off (a segment boundary) up to end, for a file of fileSize bytes.
// Only whole segments (or the file's final short segment) are written; a
// trailing partial segment is discarded, so the caller resumes from the
// returned offset.
func encryptStream(f *os.File, aead cipher.AEAD, off, end, fileSize int64, r io.Reader) (int64, error) {
	buf := make([]byte, segSize)
	out := make([]byte, 0, segSize+tagSize)
	aad := sizeAAD(fileSize)
	for off < end {
		want := min(int64(segSize), fileSize-off)
		n, err := io.ReadFull(r, buf[:want])
		if int64(n) < want {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return off, nil
			}
			return off, err
		}
		out = aead.Seal(out[:0], segNonce(off/segSize), buf[:n], aad)
		if _, err := f.WriteAt(out, encOffset(off)); err != nil {
			return off, err
		}
		off += want
	}
	return off, nil
}

// decReader gives random-access plaintext reads over an encrypted file.
type decReader struct {
	f       *os.File
	aead    cipher.AEAD
	size    int64
	pos     int64
	cur     int64 // index of the decrypted segment in plain, -1 if none
	ct      []byte
	plain   []byte
	aadSize []byte
}

func (a *App) openBlob(path string, size int64) (*decReader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	aead, err := a.openEncryptedFile(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &decReader{f: f, aead: aead, size: size, cur: -1, ct: make([]byte, segSize+tagSize), aadSize: sizeAAD(size)}, nil
}

func (d *decReader) Read(p []byte) (int, error) {
	if d.pos >= d.size {
		return 0, io.EOF
	}
	idx := d.pos / segSize
	if idx != d.cur {
		n := min(int64(segSize), d.size-idx*segSize) + tagSize
		if _, err := d.f.ReadAt(d.ct[:n], encOffset(idx*segSize)); err != nil {
			return 0, errCorrupt
		}
		plain, err := d.aead.Open(d.plain[:0], segNonce(idx), d.ct[:n], d.aadSize)
		if err != nil {
			return 0, errCorrupt
		}
		d.plain, d.cur = plain, idx
	}
	n := copy(p, d.plain[d.pos-idx*segSize:])
	d.pos += int64(n)
	return n, nil
}

func (d *decReader) Seek(offset int64, whence int) (int64, error) {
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

func (d *decReader) Close() error { return d.f.Close() }
