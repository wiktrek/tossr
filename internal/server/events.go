package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
)

// Event is one entry in the activity log. Actor is who did it (empty for
// anonymous visitors of public links); Owner is whose account it concerns,
// which is what users see in their own activity.
type Event struct {
	ID         int64          `json:"id"`
	At         int64          `json:"at"`
	Actor      string         `json:"actor_id"`
	ActorName  string         `json:"actor"`
	Owner      string         `json:"owner_id"`
	OwnerName  string         `json:"owner"`
	Kind       string         `json:"kind"`
	Target     string         `json:"target"`
	Detail     map[string]any `json:"detail,omitempty"`
	IP         string         `json:"ip"`
	NoIP       bool           `json:"-"` // the sender asked not to be tracked
	detailJSON string
}

// freshDownload is false for range requests that resume a download midway,
// so one download is logged (and counted) once.
func freshDownload(r *http.Request) bool {
	rg := r.Header.Get("Range")
	return rg == "" || strings.HasPrefix(rg, "bytes=0-")
}

// logEvent records an event; r supplies the client address and may be nil.
// Failures are logged, never returned: the log must not break the action.
func (a *App) logEvent(r *http.Request, e Event) {
	if e.Owner == "" {
		e.Owner = e.Actor
	}
	if e.NoIP {
		e.IP = ""
	} else if r != nil && e.IP == "" {
		e.IP = a.clientIP(r)
	}
	detail := ""
	if len(e.Detail) > 0 {
		b, _ := json.Marshal(e.Detail)
		detail = string(b)
	}
	if len(e.Target) > 300 {
		e.Target = e.Target[:300]
	}
	if _, err := a.db.Exec(`INSERT INTO events(at, actor_id, owner_id, kind, target, detail, ip) VALUES(?,?,?,?,?,?,?)`,
		now(), e.Actor, e.Owner, e.Kind, e.Target, detail, e.IP); err != nil {
		log.Printf("activity log: %v", err)
		return
	}
	a.notifySecurity(e)
}

const eventSelect = `SELECT e.id, e.at, e.actor_id, COALESCE(ua.username,''), e.owner_id, COALESCE(uo.username,''),
	e.kind, e.target, e.detail, e.ip
	FROM events e LEFT JOIN users ua ON ua.id = e.actor_id LEFT JOIN users uo ON uo.id = e.owner_id`

// queryEvents lists events involving userID (all events when it's empty).
func (a *App) queryEvents(userID string, r *http.Request) ([]*Event, error) {
	where, args := `1=1`, []any{}
	if userID != "" {
		where, args = `(e.owner_id=? OR e.actor_id=?)`, []any{userID, userID}
	}
	params := r.URL.Query()
	for _, filter := range []struct{ key, expr string }{
		{"target", "instr(lower(e.target),lower(?))>0"}, {"ip", "e.ip=?"}, {"account", "(ua.username=? COLLATE NOCASE OR uo.username=? COLLATE NOCASE)"},
	} {
		if value := strings.TrimSpace(params.Get(filter.key)); value != "" {
			where += " AND " + filter.expr
			args = append(args, value)
			if filter.key == "account" {
				args = append(args, value)
			}
		}
	}
	for key, op := range map[string]string{"from": ">=", "until": "<"} {
		if v := params.Get(key); v != "" {
			ts, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return nil, errf(400, "invalid time filter")
			}
			where += " AND e.at" + op + "?"
			args = append(args, ts)
		}
	}
	limit := 50
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 200 {
		limit = n
	}
	if before, err := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64); err == nil && before > 0 {
		where += ` AND e.id < ?`
		args = append(args, before)
	}
	if k := r.URL.Query().Get("kind"); k != "" {
		// comma-separated kind prefixes, e.g. "share" matches share_created, share_download, …
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
		var ors []string
		for _, p := range strings.Split(k, ",") {
			if p = strings.TrimSpace(p); p != "" && len(ors) < 10 {
				ors = append(ors, `e.kind LIKE ? ESCAPE '\'`)
				args = append(args, esc.Replace(p)+"%")
			}
		}
		if len(ors) > 0 {
			where += ` AND (` + strings.Join(ors, " OR ") + `)`
		}
	}
	rows, err := a.db.Query(eventSelect+` WHERE `+where+` ORDER BY e.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Event{}
	for rows.Next() {
		e := &Event{}
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.ActorName, &e.Owner, &e.OwnerName, &e.Kind, &e.Target, &e.detailJSON, &e.IP); err != nil {
			return nil, err
		}
		if e.detailJSON != "" {
			_ = json.Unmarshal([]byte(e.detailJSON), &e.Detail)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// GET /api/activity — what happened in the user's account, and what they did.
func (a *App) handleMyActivity(w http.ResponseWriter, r *http.Request, u *User) error {
	ev, err := a.queryEvents(u.ID, r)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, ev)
}

// GET /api/admin/activity?user=<id> — everything, optionally for one account.
func (a *App) handleAdminActivity(w http.ResponseWriter, r *http.Request, _ *User) error {
	ev, err := a.queryEvents(r.URL.Query().Get("user"), r)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, ev)
}

// describeAgent turns a User-Agent into "Firefox on Linux" for the log.
func describeAgent(ua string) string {
	has := func(s string) bool { return strings.Contains(ua, s) }
	browser := "Browser"
	switch {
	case has("Edg/"):
		browser = "Edge"
	case has("Firefox/"):
		browser = "Firefox"
	case has("Chrome/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	case ua == "":
		return ""
	default:
		// command-line tools and WebDAV clients: first product token, e.g. "curl"
		name, _, _ := strings.Cut(ua, "/")
		name, _, _ = strings.Cut(name, " ")
		if len(name) > 40 {
			name = name[:40]
		}
		return name
	}
	os := ""
	switch {
	case has("iPhone"), has("iPad"):
		os = "iOS"
	case has("Android"):
		os = "Android"
	case has("Windows"):
		os = "Windows"
	case has("Mac OS"):
		os = "macOS"
	case has("Linux"):
		os = "Linux"
	}
	if os == "" {
		return browser
	}
	return browser + " on " + os
}
