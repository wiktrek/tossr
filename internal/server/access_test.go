package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccessControls(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(Config{DataDir: dir, StorageDir: dir, AppName: "tossr", ChunkSize: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	routes := a.routes()
	account := func(name string, admin bool) *User {
		u, err := a.createUser(NewUser{Username: name, Password: "password123", IsAdmin: admin})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	owner := account("owner", true)
	reader := account("reader", false)
	session := func(u *User) *http.Cookie {
		w := httptest.NewRecorder()
		if err := a.startSession(w, httptest.NewRequest("GET", "/", nil), u.ID); err != nil {
			t.Fatal(err)
		}
		return w.Result().Cookies()[0]
	}
	admin, member, other := session(owner), session(reader), session(reader)
	call := func(c *http.Cookie, method, url string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/"+url, nil)
		r.AddCookie(c)
		r.Header.Set("X-Tossr", "1")
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, url, w.Code, w.Body.String())
		}
		return strings.TrimSpace(w.Body.String())
	}
	exec := func(q string, args ...any) {
		if _, err := a.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO folders(id,user_id,parent_id,name,created_at) VALUES('root',?,NULL,'Root',1),('sub',?,'root','Sub',1)", owner.ID, owner.ID)
	exec("INSERT INTO files(id,user_id,folder_id,name,size,created_at) VALUES('file',?,'sub','demo.txt',10,1)", owner.ID)
	exec("INSERT INTO shares(id,user_id,token,folder_id,created_at,recipients) VALUES('first',?,'public-token','root',1,'{}'),('second',?,'invited-token','root',1,json_object(?,'reader'))", owner.ID, owner.ID, reader.ID)
	exec("INSERT INTO drops(id,user_id,slug,title,created_at) VALUES('drop',?,'test','Test',1)", owner.ID)
	inventory := "admin/public-links"
	call(member, "DELETE", inventory, 403)
	call(member, "GET", inventory, 403)
	if body := call(admin, "GET", inventory, 200); !strings.Contains(body, "Sub/demo.txt") || strings.Contains(body, "token") || strings.Contains(body, "second") {
		t.Fatal(body)
	}
	if body := call(member, "GET", "incoming", 200); !strings.Contains(body, "invited-token") || strings.Contains(body, "public-token") {
		t.Fatal(body)
	}
	for i := 0; i < 3; i++ {
		a.logEvent(nil, Event{Owner: owner.ID, Kind: "login_failed", Target: "sample", IP: "127.0.0.1"})
	}
	if body := call(member, "GET", "alerts", 200); body != "[]" {
		t.Fatal(body)
	}
	if body := call(admin, "GET", "alerts", 200); !strings.Contains(body, `"count":3`) {
		t.Fatal(body)
	}
	filters := "activity?from=1&account=owner&ip=127.0.0.1&target=amp&kind=login_failed"
	if body := call(admin, "GET", filters, 200); strings.Count(body, "login_failed") != 3 {
		t.Fatal(body)
	}
	if body := call(member, "GET", filters, 200); body != "[]" {
		t.Fatal(body)
	}
	if body := call(admin, "GET", filters+"&until=2", 200); body != "[]" {
		t.Fatal(body)
	}
	call(member, "DELETE", "me/sessions", 200)
	call(other, "GET", "incoming", 401)
	call(admin, "DELETE", inventory, 200)
	if body := call(admin, "GET", inventory, 200); !strings.Contains(body, `"drops":0`) || !strings.Contains(body, `"links":[]`) {
		t.Fatal(body)
	}
	call(member, "GET", "p/shares/public-token", 404)
	if body := call(member, "GET", "p/shares/invited-token", 200); !strings.Contains(body, "demo.txt") {
		t.Fatal(body)
	}

	exec("INSERT INTO teams VALUES('group','project')")
	exec("INSERT INTO team_users VALUES('group',?)", reader.ID)
	exec(`UPDATE shares SET recipients='{"@group":"@project"}',rights='{"@project":{"view":true}}'`)
	if body := call(member, "GET", "incoming", 200); !strings.Contains(body, "invited-token") {
		t.Fatal(body)
	}
	call(member, "GET", "p/shares/invited-token/files/file", 403)
	call(member, "GET", "p/shares/invited-token/zip", 403)
	exec("UPDATE folders SET private=1 WHERE id='sub'")
	if body := call(member, "GET", "p/shares/invited-token", 200); strings.Contains(body, "demo.txt") {
		t.Fatal(body)
	}
	exec("DELETE FROM team_users")
	call(member, "GET", "p/shares/invited-token", 403)
	a.store.s.RequireMFA = true
	call(member, "GET", "incoming", 403)
	call(member, "POST", "me/totp/setup", 200)
	a.store.s.RequireMFA = false
	a.store.s.IdleMinutes = 1
	exec("UPDATE sessions SET last_seen_at=? WHERE user_id=?", now()-61, reader.ID)
	call(member, "GET", "incoming", 401)
	a.store.s.BaseURL = "https://files.example.org"
	if body := call(admin, "POST", "passkeys/login/begin", 200); !strings.Contains(body, "challenge") {
		t.Fatal(body)
	}
	a.store.s.IPBlock = "192.0.2.0/24"
	call(admin, "GET", "incoming", 403)
	a.store.s.IPBlock = ""
	for i := 0; i < 10; i++ {
		a.failedIP(httptest.NewRequest("GET", "/", nil))
	}
	call(admin, "GET", "incoming", 429)
}
