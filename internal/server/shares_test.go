package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCustomShare(t *testing.T) {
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
	if _, err = a.db.Exec("INSERT INTO folders(id,user_id,name,created_at) VALUES(?,?,?,?)", "photos", u.ID, "Photos", now()); err != nil {
		t.Fatal(err)
	}
	expires := now() + 12345
	body, _ := json.Marshal(map[string]any{"folder_id": "photos", "title": "  Trip  ", "message": "Day one\nDay two", "expires_at": expires})
	req := httptest.NewRequest("POST", "/api/shares", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	if err = a.handleSaveShare(w, req, u); err != nil {
		t.Fatal(err)
	}
	var link Share
	if err = json.Unmarshal(w.Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest("GET", "/api/p/shares/"+link.Token, nil)
	req.SetPathValue("token", link.Token)
	w = httptest.NewRecorder()
	if err = a.handlePublicShare(w, req); err != nil {
		t.Fatal(err)
	}
	var info struct {
		Name, Title, Message string
		ExpiresAt            int64 `json:"expires_at"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.Name != "Photos" || info.Title != "Trip" || info.Message != "Day one\nDay two" || info.ExpiresAt != expires {
		t.Fatalf("unexpected public share: %+v", info)
	}

	if _, err = a.db.Exec("UPDATE shares SET downloads=2 WHERE id=?", link.ID); err != nil {
		t.Fatal(err)
	}
	patch := func(owner *User, body string) error {
		req := httptest.NewRequest("PATCH", "/api/shares/"+link.ID, strings.NewReader(body))
		req.SetPathValue("id", link.ID)
		req.Header.Set("Content-Type", "application/json")
		return a.handleSaveShare(httptest.NewRecorder(), req, owner)
	}
	other := *u
	other.ID = newID()
	if err := patch(&other, `{"title":"wrong"}`); err != errNotFound {
		t.Fatalf("non-owner edit: %v", err)
	}
	if err := patch(u, `{"folder_id":"other"}`); err == nil {
		t.Fatal("changed target")
	}
	if err := patch(u, `{"title":"Updated","password":"secret","max_downloads":5,"log_downloads":false}`); err != nil {
		t.Fatal(err)
	}
	load := func() *Share {
		s, err := scanShare(a.db.QueryRow(`SELECT `+shareCols+` FROM shares s WHERE s.token=?`, link.Token))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	updated := load()
	if updated.ID != link.ID || updated.Title != "Updated" || updated.Message != info.Message || updated.Downloads != 2 || updated.MaxDownloads != 5 || updated.ExpiresAt != expires || updated.LogDownloads || !updated.HasPassword {
		t.Fatalf("unexpected edit: %+v", updated)
	}
	if err := patch(u, `{"message":"New message"}`); err != nil {
		t.Fatal(err)
	}
	if got := load(); got.PasswordHash != updated.PasswordHash || got.LogDownloads {
		t.Fatal("omitted settings changed")
	}
	if err := patch(u, `{"password":"replacement"}`); err != nil {
		t.Fatal(err)
	}
	if load().unlockSubject() == updated.unlockSubject() {
		t.Fatal("old unlock key still valid")
	}
	if err := patch(u, `{"password":""}`); err != nil {
		t.Fatal(err)
	}
	if load().HasPassword {
		t.Fatal("password was not removed")
	}
	reader, err := a.createUser(NewUser{Username: "reader", Password: "password2"})
	if err != nil {
		t.Fatal(err)
	}
	if err = patch(u, `{"recipients":["reader"]}`); err != nil {
		t.Fatal(err)
	}
	if err = patch(u, `{"title":"Still restricted"}`); err != nil {
		t.Fatal(err)
	}
	visit := httptest.NewRequest("GET", "/", nil)
	visit.SetPathValue("token", link.Token)
	if _, err = a.openShare(visit); err == nil {
		t.Fatal("anonymous access")
	}
	session := httptest.NewRecorder()
	if err = a.startSession(session, visit, reader.ID); err != nil {
		t.Fatal(err)
	}
	visit.AddCookie(session.Result().Cookies()[0])
	if _, err = a.openShare(visit); err != nil {
		t.Fatal(err)
	}
	if err = patch(u, `{"recipients":["missing"]}`); err == nil {
		t.Fatal("unknown recipient")
	}
	if err = patch(u, `{"recipients":["owner"]}`); err != nil {
		t.Fatal(err)
	}
	if _, err = a.openShare(visit); err == nil {
		t.Fatal("revoked access")
	}
	var denied int
	if err = a.db.QueryRow("SELECT count(*) FROM events WHERE kind='share_denied' AND owner_id=?", u.ID).Scan(&denied); err != nil || denied != 1 {
		t.Fatalf("denied events %d: %v", denied, err)
	}
	if err = patch(u, `{"recipients":[]}`); err != nil {
		t.Fatal(err)
	}
	if _, err = a.openShare(visit); err != nil {
		t.Fatal(err)
	}
}
