package server

import (
	"archive/zip"
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tossr/internal/encryption"
)

func TestLibrary(t *testing.T) {
	dir := t.TempDir()
	a, e := newApp(Config{DataDir: dir, StorageDir: dir, AppName: "tossr", ChunkSize: 8 << 20})
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(e)
	defer a.db.Close()
	a.stor, e = a.openStorage(dir)
	check(e)
	a.stor.available.Store(true)
	u, e := a.createUser(NewUser{Username: "owner", Password: "password1", IsAdmin: true})
	check(e)
	exec := func(q string, args ...any) { t.Helper(); _, e := a.db.Exec(q, args...); check(e) }
	folder, sub, file := newID(), newID(), newID()
	exec("INSERT INTO folders(id,user_id,name,created_at) VALUES(?,?, 'Root',1)", folder, u.ID)
	exec("INSERT INTO folders(id,user_id,parent_id,name,created_at) VALUES(?,?,?, 'Sub',1)", sub, u.ID, folder)
	put := func(id, mime string, data []byte) {
		size := int64(len(data))
		exec("INSERT INTO files(id,user_id,folder_id,name,size,mime,created_at) VALUES(?,?,?,?,?,?,1)", id, u.ID, sub, id, size, mime)
		p := a.filePath(id)
		check(os.MkdirAll(filepath.Dir(p), 0700))
		h, e := os.Create(p)
		check(e)
		defer h.Close()
		key, e := a.masterKey.Create(h)
		check(e)
		_, e = encryption.EncryptStream(h, key, 0, size, size, bytes.NewReader(data))
		check(e)
	}
	data := []byte(strings.Repeat("x", 65534) + "Needle")
	put(file, "text/plain", data)
	put(newID(), "text/plain", data)
	call := func(action, id, want string) {
		t.Helper()
		w := httptest.NewRecorder()
		check(a.library(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"action":"`+action+`","id":"`+id+`","text":"needle"}`)), u))
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s: %s", action, w.Body.String())
		}
	}
	call("pin", folder, "true")
	call("favorite", file, "true")
	call("favorites", "", folder)
	call("describe", file, "true")
	call("details", file, "needle")
	call("comment", file, "true")
	r := httptest.NewRequest("GET", "/?inline=1", nil)
	r.SetPathValue("id", file)
	check(a.handleDownload(httptest.NewRecorder(), r, u))
	call("recent", "", file)
	call("details", file, "needle")
	call("folders", "", "Root")
	call("users", "", "owner")
	call("duplicates", "", file)
	call("content", "", file)
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	entry, e := writer.Create("nested/readme.txt")
	check(e)
	_, e = entry.Write([]byte("hello"))
	check(e)
	check(writer.Close())
	archive := newID()
	put(archive, "application/zip", buf.Bytes())
	for url, want := range map[string]string{"/": "nested/readme.txt", "/?entry=0": "hello"} {
		r := httptest.NewRequest("GET", url, nil)
		r.SetPathValue("id", archive)
		w := httptest.NewRecorder()
		check(a.archive(w, r, u))
		if !strings.Contains(w.Body.String(), want) {
			t.Fatal(w.Body.String())
		}
	}
	tag := newID()
	exec("INSERT INTO tags(id,user_id,name,created_at) VALUES(?,?, 'work',1)", tag, u.ID)
	exec("INSERT INTO file_tags VALUES(?,?)", file, tag)
	before, e := a.usage(u.ID)
	check(e)
	tx, e := a.db.Begin()
	check(e)
	_, e = recycle(tx, u.ID, folder, true)
	check(e)
	check(tx.Commit())
	after, e := a.usage(u.ID)
	check(e)
	if before != after || before == 0 {
		t.Fatal(before, after)
	}
	call("trash", "", folder)
	if e = a.emptyBatch("wrong", folder, true); e == nil {
		t.Fatal("cross-account restore")
	}
	exec("INSERT INTO folders(id,user_id,name,created_at) VALUES(?,?, 'Root',1)", newID(), u.ID)
	check(a.emptyBatch(u.ID, folder, true))
	restored, e := getFolder(a.db, u.ID, folder)
	check(e)
	if restored.Name == "Root" {
		t.Fatal("name collision")
	}
	var linked string
	check(a.db.QueryRow("SELECT tag_id FROM file_tags WHERE file_id=?", file).Scan(&linked))
	if linked != tag {
		t.Fatal("tag lost")
	}
	_, e = a.getFile(u.ID, file)
	check(e)
	tx, e = a.db.Begin()
	check(e)
	_, e = recycle(tx, u.ID, file, false)
	check(e)
	check(tx.Commit())
	check(a.emptyBatch(u.ID, file, false))
	if _, e = os.Stat(a.filePath(file)); !os.IsNotExist(e) {
		t.Fatal("purged blob still present")
	}

	call("recent", "", archive)
	tx, e = a.db.Begin()
	check(e)
	_, e = recycle(tx, u.ID, archive, false)
	check(e)
	check(tx.Commit())
	old := time.Now().Add(-31 * 24 * time.Hour)
	check(os.Chtimes(a.filePath(archive), old, old))
	exec("UPDATE bin SET deleted=? WHERE id=?", old.Unix(), archive)
	call("days", "", "true")
	a.cleanup()
	call("trash", "", archive)
	if _, e = os.Stat(a.filePath(archive)); e != nil {
		t.Fatal(e)
	}
	check(a.library(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(`{"action":"days","days":30}`)), u))
	a.cleanup()
	call("trash", "", "[]")
	if _, e = os.Stat(a.filePath(archive)); !os.IsNotExist(e) {
		t.Fatal("expired blob still present")
	}
}
