package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestTransfer(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(Config{DataDir: dir, StorageDir: dir, AppName: "tossr", ChunkSize: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	a.stor, err = a.openStorage(dir)
	if err != nil {
		t.Fatal(err)
	}
	u, err := a.createUser(NewUser{Username: "alice", Password: "password1", IsAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/uploads", strings.NewReader(`{"duration":3600,"once":true,"files":[{"name":"test.txt","size":3}]}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	if err := a.handleInitUpload(w, r, u); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Transfer string
		Uploads  []uploadSlot
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	slot := result.Uploads[0]
	r = httptest.NewRequest("PUT", "/api/uploads/"+slot.ID+"?offset=0", strings.NewReader("abc"))
	r.SetPathValue("id", slot.ID)
	r.Header.Set("X-Upload-Token", slot.Token)
	if err := a.handleChunk(httptest.NewRecorder(), r); err != nil {
		t.Fatal(err)
	}
	dav := davFS{a: a, u: u, r: httptest.NewRequest("PUT", "/test.txt", nil), body: &bodyTracker{complete: true}, expected: 3}
	writer, err := dav.create("/test.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); !errors.Is(err, os.ErrExist) {
		t.Fatalf("temporary file overwrite: %v", err)
	}
	routes := a.routes()
	for _, code := range []int{http.StatusOK, http.StatusNotFound} {
		w = httptest.NewRecorder()
		routes.ServeHTTP(w, httptest.NewRequest("GET", "/api/p/send/"+result.Transfer, nil))
		if w.Code != code || code == 200 && w.Body.String() != "abc" {
			t.Fatal(w.Code, w.Body)
		}
	}
	a.db.Exec("UPDATE transfers SET expires=0")
	a.expireTransfers()
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM files").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
