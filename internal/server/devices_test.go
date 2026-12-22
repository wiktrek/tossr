package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeviceDelivery(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(Config{DataDir: dir, StorageDir: dir, AppName: "tossr", ChunkSize: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	u, err := a.createUser(NewUser{Username: "alice", Password: "password1", IsAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err := a.registerDevice(w, httptest.NewRequest("POST", "/api/devices?guest=1", nil), u); err != nil {
		t.Fatal(err)
	}
	var key struct{ ID, Secret string }
	if err := json.Unmarshal(w.Body.Bytes(), &key); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/p/receive", nil)
	if a.receiveDevice(w, r) == nil {
		t.Fatal("missing key accepted")
	}
	r.Header.Set("X-Device-Key", key.Secret)
	if err := a.receiveDevice(w, r); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec("INSERT INTO transfers(token,user_id,expires,once_only) VALUES('sample',?,?,1)", u.ID, now()+60); err != nil {
		t.Fatal(err)
	}
	send := func(user *User) error {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"token":"sample"}`))
		req.SetPathValue("id", key.ID)
		return a.sendDevice(w, req, user)
	}
	if send(&User{ID: "other"}) == nil {
		t.Fatal("cross-account delivery")
	}
	if err := send(u); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	if err := a.receiveDevice(w, r); err != nil || !strings.Contains(w.Body.String(), "sample") {
		t.Fatal(err, w.Body)
	}
	a.db.Exec("UPDATE devices SET expires=0")
	if a.receiveDevice(w, r) == nil {
		t.Fatal("expired key accepted")
	}
}
