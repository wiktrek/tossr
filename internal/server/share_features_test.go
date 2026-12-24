package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestShareReplacementAndLimit(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(Config{DataDir: dir, StorageDir: dir, AppName: "tossr", ChunkSize: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	u, err := a.createUser(NewUser{Username: "owner", Password: "password1", IsAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if _, err = a.db.Exec("INSERT INTO files(id,user_id,name,size,created_at) VALUES(?,?,?,1,?)", id, u.ID, id, now()); err != nil {
			t.Fatal(err)
		}
	}
	save := func(id, body string) Share {
		method := "POST"
		if id != "" {
			method = "PATCH"
		}
		r := httptest.NewRequest(method, "/api/shares", strings.NewReader(body))
		r.SetPathValue("id", id)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if err := a.handleSaveShare(w, r, u); err != nil {
			t.Fatal(err)
		}
		var s Share
		if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if _, err = a.createUser(NewUser{Username: "viewer", Password: "password2"}); err != nil {
		t.Fatal(err)
	}
	original := save("", `{"file_id":"a","recipients":["viewer"],"max_downloads":1,"bandwidth":100,"watermark":"Review","log_downloads":false}`)
	s := save(original.ID, `{"replacement_id":"b"}`)
	if s.Token != original.Token || s.FileID != "b" || s.Bandwidth != 100 || s.Watermark != "Review" {
		t.Fatalf("unexpected replacement %+v", s)
	}
	results := make(chan error, 8)
	for range 8 {
		go func() {
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Range", "bytes=1-")
			results <- a.countDownload(r, &s, "b")
		}()
	}
	success := 0
	for range 8 {
		if err := <-results; err == nil {
			success++
		} else if e, ok := err.(*apiError); !ok || e.Code != 410 {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("%d accepted", success)
	}
	w := httptest.NewRecorder()
	if err = a.handleListShares(w, httptest.NewRequest("GET", "/api/shares?history=1&parents=1&file_id=b", nil), u); err != nil {
		t.Fatal(err)
	}
	var list []Share
	if err = json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0].Downloads != 1 || len(list[0].Daily) != 1 || len(list[0].Viewers) != 1 || list[0].Viewers[0] != "viewer" {
		t.Fatal(w.Body.String(), err)
	}
}
