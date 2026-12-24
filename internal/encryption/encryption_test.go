package encryption

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	key := make(Key, 32)
	rand.Read(key)
	for _, size := range []int64{0, 1, SegSize - 1, SegSize, 3*SegSize + 17} {
		plain := make([]byte, size)
		rand.Read(plain)
		p := filepath.Join(t.TempDir(), "blob")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		aead, err := key.Create(f)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := EncryptStream(f, aead, 0, size, size, bytes.NewReader(plain)); err != nil || n != size {
			t.Fatalf("size %d: wrote %d, %v", size, n, err)
		}
		f.Close()
		if st, _ := os.Stat(p); st.Size() != Size(size) {
			t.Errorf("size %d: %d bytes on disk, Size says %d", size, st.Size(), Size(size))
		}
		r, err := key.Open(p, size)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(r)
		if err != nil || !bytes.Equal(got, plain) {
			t.Errorf("size %d: read back differs (%v)", size, err)
		}
		if size > 10 {
			r.Seek(size-10, io.SeekStart)
			tail, _ := io.ReadAll(r)
			if !bytes.Equal(tail, plain[size-10:]) {
				t.Errorf("size %d: seek read differs", size)
			}
		}
		r.Close()

		other := make(Key, 32)
		rand.Read(other)
		if size > 0 {
			r, _ := other.Open(p, size)
			if _, err := io.ReadAll(r); err != ErrCorrupt {
				t.Errorf("size %d: wrong key gave %v, want ErrCorrupt", size, err)
			}
			r.Close()
		}
	}
}

func BenchmarkEncryptedFile(b *testing.B) {
	for _, size := range []int{4096, 1 << 20} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			f, err := os.CreateTemp(b.TempDir(), "blob")
			if err != nil {
				b.Fatal(err)
			}
			defer f.Close()
			a, err := make(Key, 32).Create(f)
			if err != nil {
				b.Fatal(err)
			}
			data := make([]byte, size)
			n := int64(size)
			b.SetBytes(n)
			b.ReportAllocs()
			for b.Loop() {
				if end, err := EncryptStream(f, a, 0, n, n, bytes.NewReader(data)); err != nil || end != n {
					b.Fatal(end, err)
				}
				if count, err := io.Copy(io.Discard, NewReader(f, a, n, n)); err != nil || count != n {
					b.Fatal(count, err)
				}
			}
		})
	}
}

func TestMasterKeyNeverOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.key")
	first := bytes.Repeat([]byte{1}, 32)
	if err := createMasterKey(path, first); err != nil {
		t.Fatal(err)
	}
	if err := createMasterKey(path, make(Key, 32)); !os.IsExist(err) {
		t.Fatalf("expected existing file error, got %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, first) {
		t.Fatal("original key unavailable or changed", err)
	}
}

func TestSeekAfterFailedSegment(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "blob")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	a, err := make(Key, 32).Create(f)
	if err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte{42}, SegSize+1)
	size := int64(len(data))
	if _, err := EncryptStream(f, a, 0, size, size, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(Size(size) - 1); err != nil {
		t.Fatal(err)
	}
	r := NewReader(f, a, size, size)
	var buf [1]byte
	for _, off := range []int64{0, SegSize, 0} {
		if _, err := r.Seek(off, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		n, err := r.Read(buf[:])
		if off == SegSize {
			if err != ErrCorrupt || n != 0 {
				t.Fatal(n, err)
			}
		} else if err != nil || n != 1 || buf[0] != 42 {
			t.Fatal("bad cached segment", n, err)
		}
	}
}

func TestEncryptStreamBounds(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "blob")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	a, err := make(Key, 32).Create(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, bounds := range [][2]int64{{-1, 2}, {1, 2}, {0, 3}, {2, 1}} {
		if _, err := EncryptStream(f, a, bounds[0], bounds[1], 2, bytes.NewReader([]byte("ab"))); err == nil {
			t.Fatalf("accepted %v", bounds)
		}
	}
	if off, err := EncryptStream(f, a, 0, 1, 2, bytes.NewReader([]byte("ab"))); err != nil || off != 0 {
		t.Fatal(off, err)
	}
}
