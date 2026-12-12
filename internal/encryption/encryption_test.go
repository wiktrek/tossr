package encryption

import (
	"bytes"
	"crypto/rand"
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
