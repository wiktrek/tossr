package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
)

func TestTags(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(Config{DataDir: dir, StorageDir: dir, AppName: "tossr", ChunkSize: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	srv := httptest.NewServer(a.routes())
	defer srv.Close()

	// two accounts, each with a folder holding one file
	type acct struct {
		c            *http.Client
		folder, file string
	}
	newAcct := func(name string, admin bool) acct {
		u, err := a.createUser(NewUser{Username: name, Password: "password1", IsAdmin: admin})
		if err != nil {
			t.Fatal(err)
		}
		x := acct{folder: newID(), file: newID()}
		if _, err := a.db.Exec(`INSERT INTO folders(id, user_id, name, created_at) VALUES(?,?,?,?)`, x.folder, u.ID, "Photos", now()); err != nil {
			t.Fatal(err)
		}
		if _, err := a.db.Exec(`INSERT INTO files(id, user_id, folder_id, name, size, created_at) VALUES(?,?,?,?,?,?)`, x.file, u.ID, x.folder, "cat.jpg", 1, now()); err != nil {
			t.Fatal(err)
		}
		jar, _ := cookiejar.New(nil)
		x.c = &http.Client{Jar: jar}
		return x
	}
	call := func(c *http.Client, method, path string, body any, want int) map[string]any {
		t.Helper()
		var rd *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		} else {
			rd = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rd)
		req.Header.Set("X-Tossr", "1")
		req.Header.Set("Content-Type", "application/json")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out any
		_ = json.NewDecoder(res.Body).Decode(&out)
		if res.StatusCode != want {
			t.Fatalf("%s %s: status %d, want %d (%v)", method, path, res.StatusCode, want, out)
		}
		if m, ok := out.(map[string]any); ok {
			return m
		}
		return map[string]any{"list": out}
	}
	alice, bob := newAcct("alice", true), newAcct("bob", false)
	call(alice.c, "POST", "/api/login", map[string]any{"username": "alice", "password": "password1"}, 200)
	call(bob.c, "POST", "/api/login", map[string]any{"username": "bob", "password": "password1"}, 200)

	work := call(alice.c, "POST", "/api/tags", map[string]any{"name": "  Work   stuff ", "color": "blue"}, 200)
	if work["name"] != "Work stuff" {
		t.Fatalf("name not tidied: %v", work["name"])
	}
	id := work["id"].(string)
	call(alice.c, "POST", "/api/tags", map[string]any{"name": "work STUFF"}, 409)
	call(alice.c, "POST", "/api/tags", map[string]any{"name": "x", "color": "beige"}, 400)
	call(alice.c, "POST", "/api/tags", map[string]any{"name": "x", "color": "#12345g"}, 400)
	if c := call(alice.c, "POST", "/api/tags", map[string]any{"name": "custom", "color": "#A1B2C3"}, 200)["color"]; c != "#a1b2c3" {
		t.Fatalf("custom colour stored as %v", c)
	}
	if c := call(alice.c, "POST", "/api/tags", map[string]any{"name": "short", "color": "#F0a"}, 200)["color"]; c != "#ff00aa" {
		t.Fatalf("short colour stored as %v", c)
	}
	// someone else may use the same name
	call(bob.c, "POST", "/api/tags", map[string]any{"name": "Work stuff"}, 200)

	// tagging: bob's items are skipped, bob can't use alice's tag
	call(alice.c, "POST", "/api/tags/apply", map[string]any{"add": []string{id}, "files": []string{alice.file, bob.file}, "folders": []string{alice.folder}}, 200)
	call(bob.c, "POST", "/api/tags/apply", map[string]any{"add": []string{id}, "files": []string{bob.file}}, 404)
	var n int
	_ = a.db.QueryRow(`SELECT (SELECT COUNT(*) FROM file_tags) + (SELECT COUNT(*) FROM folder_tags)`).Scan(&n)
	if n != 2 {
		t.Fatalf("%d tag links, want 2", n)
	}

	listing := call(alice.c, "GET", "/api/folders/"+alice.folder, nil, 200)
	files := listing["files"].([]any)
	if tags := files[0].(map[string]any)["tags"].([]any); len(tags) != 1 || tags[0] != id {
		t.Fatalf("file tags %v", tags)
	}
	found := call(alice.c, "GET", "/api/search?tag="+id, nil, 200)
	if len(found["files"].([]any)) != 1 || len(found["folders"].([]any)) != 1 {
		t.Fatalf("search by tag found %v", found)
	}
	call(bob.c, "GET", "/api/search?tag="+id, nil, 404)

	tags := call(alice.c, "GET", "/api/tags", nil, 200)["list"].([]any)
	for _, x := range tags {
		if tg := x.(map[string]any); tg["id"] == id && (tg["files"] != 1.0 || tg["folders"] != 1.0) {
			t.Fatalf("counts %v", tg)
		}
	}

	call(bob.c, "PATCH", "/api/tags/"+id, map[string]any{"name": "mine"}, 404)
	call(alice.c, "PATCH", "/api/tags/"+id, map[string]any{"name": "Job", "color": "red"}, 200)
	call(alice.c, "POST", "/api/tags/apply", map[string]any{"remove": []string{id}, "folders": []string{alice.folder}}, 200)
	if found := call(alice.c, "GET", "/api/search?tag="+id, nil, 200); len(found["folders"].([]any)) != 0 {
		t.Fatal("tag not removed from folder")
	}

	// deleting a tagged file drops its links; deleting the tag keeps the items
	call(bob.c, "DELETE", "/api/tags/"+id, nil, 404)
	if _, err := a.db.Exec(`DELETE FROM files WHERE id=?`, alice.file); err != nil {
		t.Fatal(err)
	}
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM file_tags`).Scan(&n)
	if n != 0 {
		t.Fatal("file tag outlived the file")
	}
	call(alice.c, "DELETE", "/api/tags/"+id, nil, 200)
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM folders WHERE id=?`, alice.folder).Scan(&n)
	if n != 1 {
		t.Fatal("deleting a tag removed the folder")
	}

	// ---- rules: all / any / none, and smart folders built on them
	mkFile := func(name string) string {
		id := newID()
		var uid string
		_ = a.db.QueryRow(`SELECT user_id FROM folders WHERE id=?`, alice.folder).Scan(&uid)
		if _, err := a.db.Exec(`INSERT INTO files(id, user_id, folder_id, name, size, created_at) VALUES(?,?,?,?,?,?)`, id, uid, alice.folder, name, 1, now()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	tag := func(name string) string {
		return call(alice.c, "POST", "/api/tags", map[string]any{"name": name}, 200)["id"].(string)
	}
	red, blue, old := tag("red"), tag("blue"), tag("old")
	both, onlyRed, redOld := mkFile("both.txt"), mkFile("red.txt"), mkFile("red-old.txt")
	call(alice.c, "POST", "/api/tags/apply", map[string]any{"add": []string{red}, "files": []string{both, onlyRed, redOld}}, 200)
	call(alice.c, "POST", "/api/tags/apply", map[string]any{"add": []string{blue}, "files": []string{both}}, 200)
	call(alice.c, "POST", "/api/tags/apply", map[string]any{"add": []string{old}, "files": []string{redOld}}, 200)
	names := func(m map[string]any) map[string]bool {
		out := map[string]bool{}
		for _, f := range m["files"].([]any) {
			out[f.(map[string]any)["name"].(string)] = true
		}
		return out
	}
	expect := func(got map[string]bool, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for _, w := range want {
			if !got[w] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	expect(names(call(alice.c, "GET", "/api/search?all="+red+","+blue, nil, 200)), "both.txt")
	expect(names(call(alice.c, "GET", "/api/search?any="+blue+","+old, nil, 200)), "both.txt", "red-old.txt")
	expect(names(call(alice.c, "GET", "/api/search?all="+red+"&none="+old, nil, 200)), "both.txt", "red.txt")
	expect(names(call(alice.c, "GET", "/api/search?all="+red+"&q=old", nil, 200)), "red-old.txt")
	call(bob.c, "GET", "/api/search?any="+red, nil, 404)

	rule := map[string]any{"all": []string{red}, "none": []string{old}}
	call(alice.c, "POST", "/api/smart-folders", map[string]any{"name": "x", "rule": map[string]any{}}, 400)
	call(bob.c, "POST", "/api/smart-folders", map[string]any{"name": "x", "rule": rule}, 404)
	sf := call(alice.c, "POST", "/api/smart-folders", map[string]any{"name": " Current  red ", "rule": rule}, 200)
	if sf["name"] != "Current red" {
		t.Fatalf("smart folder name %v", sf["name"])
	}
	sid := sf["id"].(string)
	expect(names(call(alice.c, "GET", "/api/smart-folders/"+sid, nil, 200)), "both.txt", "red.txt")
	call(bob.c, "GET", "/api/smart-folders/"+sid, nil, 404)
	// it fills itself as items are tagged
	call(alice.c, "POST", "/api/tags/apply", map[string]any{"remove": []string{old}, "files": []string{redOld}}, 200)
	expect(names(call(alice.c, "GET", "/api/smart-folders/"+sid, nil, 200)), "both.txt", "red.txt", "red-old.txt")
	call(alice.c, "PATCH", "/api/smart-folders/"+sid, map[string]any{"rule": map[string]any{"all": []string{red, blue}}}, 200)
	expect(names(call(alice.c, "GET", "/api/smart-folders/"+sid, nil, 200)), "both.txt")
	// a deleted tag drops out of the rule
	call(alice.c, "DELETE", "/api/tags/"+blue, nil, 200)
	got := call(alice.c, "GET", "/api/smart-folders/"+sid, nil, 200)
	if all := got["smart"].(map[string]any)["rule"].(map[string]any)["all"].([]any); len(all) != 1 || all[0] != red {
		t.Fatalf("rule after tag delete %v", all)
	}
	if l := call(alice.c, "GET", "/api/smart-folders", nil, 200)["list"].([]any); len(l) != 1 {
		t.Fatalf("%d smart folders", len(l))
	}
	call(bob.c, "DELETE", "/api/smart-folders/"+sid, nil, 404)
	call(alice.c, "DELETE", "/api/smart-folders/"+sid, nil, 200)
}
