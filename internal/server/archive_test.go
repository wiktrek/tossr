package server

import (
	"archive/zip"
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArchiveDirectory(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	f, _ := z.Create("folder/item")
	f.Write([]byte("secret"))
	z.Close()
	w := httptest.NewRecorder()
	if err := listArchive(w, bytes.NewReader(buf.Bytes()), int64(buf.Len())); err != nil || !strings.Contains(w.Body.String(), "folder/item  (6 bytes)") || strings.Contains(w.Body.String(), "secret") {
		t.Fatal(err, w.Body)
	}
	if listArchive(w, bytes.NewReader(nil), 0) == nil {
		t.Fatal("accepted invalid zip")
	}
}
