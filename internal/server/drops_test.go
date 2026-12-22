package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDropReceipt(t *testing.T) {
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
	if _, err := a.db.Exec("INSERT INTO tags(id,user_id,name,color,created_at) VALUES('tag',?,'Example','blue',0)", u.ID); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"title":"Test","slug":"example","brand":"Studio","active":true,"tag_ids":["tag"],"subfolders":true}`))
	if err := a.handleCreateDrop(w, r, u); err != nil {
		t.Fatal(err)
	}
	d, err := getDropBySlug(a.db, "example")
	if err != nil || d.Brand != "Studio" || len(d.TagIDs) != 1 {
		t.Fatal(d, err)
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/", strings.NewReader(`{"files":[{"name":"one","size":3}]}`))
	r.SetPathValue("slug", "example")
	if err := a.handleCreateSubmission(w, r); err != nil {
		t.Fatal(err)
	}
	var result struct {
		ID      string `json:"submission_id"`
		Token   string
		Uploads []uploadSlot
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	slot := result.Uploads[0]
	r = httptest.NewRequest("PUT", "/?offset=0", strings.NewReader("abc"))
	r.SetPathValue("id", slot.ID)
	r.Header.Set("X-Upload-Token", slot.Token)
	if err := a.handleChunk(w, r); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := a.db.QueryRow("SELECT count(*) FROM file_tags WHERE tag_id='tag'").Scan(&count); err != nil || count != 1 {
		t.Fatal(err, count)
	}
	r = httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("id", result.ID)
	r.Header.Set("X-Submission-Token", result.Token)
	if err := a.handleFinishSubmission(w, r); err != nil {
		t.Fatal(err)
	}
	review := httptest.NewRequest("PATCH", "/", strings.NewReader(`{"decision":"approved"}`))
	review.SetPathValue("id", result.ID)
	if err := a.reviewSubmission(w, review, u); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	if err := a.receipt(w, r); err != nil || !strings.Contains(w.Body.String(), "approved") {
		t.Fatal(err, w.Body)
	}
	r.Header.Del("X-Submission-Token")
	if a.receipt(w, r) == nil {
		t.Fatal("unprotected receipt")
	}
}
