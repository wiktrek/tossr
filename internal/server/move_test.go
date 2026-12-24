package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBatchMove(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(Config{DataDir: dir, StorageDir: dir, AppName: "tossr", ChunkSize: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	u, err := a.createUser(NewUser{Username: "owner", Password: "password123", IsAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := a.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO folders(id,user_id,name,created_at) VALUES('dest',?,'Dest',1),('sub',?,'Sub',1)", u.ID, u.ID)
	exec("INSERT INTO files(id,user_id,name,size,mime,created_at) VALUES('a',?,'Sub',1,'text/plain',1)", u.ID)
	const body = `{"folder_id":"dest","folders":["dest","sub"],"files":["missing","a"]}`
	move := func(user *User, body string) (*httptest.ResponseRecorder, error) {
		w := httptest.NewRecorder()
		return w, a.handleMoveItems(w, httptest.NewRequest("POST", "/api/move", strings.NewReader(body)), user)
	}
	if _, err := move(&User{ID: u.ID}, body); err == nil {
		t.Fatal("missing permission accepted")
	}
	if _, err := move(u, `{"files":["a"]}`); err == nil {
		t.Fatal("missing destination accepted")
	}
	w, err := move(u, body)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Moved  int
		Errors []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Moved != 2 || len(result.Errors) != 2 {
		t.Fatal(w.Body.String(), err)
	}
	f, err := a.getFile(u.ID, "a")
	if err != nil || f.FolderID != "dest" || f.Name == "Sub" {
		t.Fatal(f, err)
	}
	for _, q := range []string{"SELECT * FROM files WHERE user_id=? AND folder_id IS ? ORDER BY name COLLATE NOCASE", "SELECT * FROM folders WHERE user_id=? AND parent_id IS ? ORDER BY name COLLATE NOCASE"} {
		rows, err := a.db.Query("EXPLAIN QUERY PLAN "+q, u.ID, "dest")
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			t.Log(detail)
			if strings.Contains(detail, "TEMP B-TREE") {
				t.Fatal(detail)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
}
