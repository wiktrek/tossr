package server

import (
	"log"
	"net/http"
	"time"

	"tossr/internal/webhook"
)

// publicBase is the address links in notifications use: the configured public
// URL, else the address the request came in on.
func (a *App) publicBase(r *http.Request) string {
	if b := a.settings().BaseURL; b != "" || r == nil {
		return b
	}
	scheme := "http"
	if r.TLS != nil || (a.cfg.TrustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// notifyDrop sends the webhook for a finished submission, in the background,
// retrying a few times. Failures end up in the owner's activity log.
func (a *App) notifyDrop(r *http.Request, subID string) {
	var m webhook.Message
	var owner, target, format, slug string
	err := a.db.QueryRow(`SELECT d.id, d.user_id, d.title, d.slug, d.webhook_url, d.webhook_format,
		s.id, s.name, s.email, s.message, s.file_count, s.total_size
		FROM submissions s JOIN drops d ON d.id=s.drop_id WHERE s.id=?`, subID).
		Scan(&m.DropID, &owner, &m.DropTitle, &slug, &target, &format, &m.SubID, &m.From, &m.Email, &m.Message, &m.FileCount, &m.Size)
	if err != nil || target == "" || !ownerActive(a.db, owner, "webhooks") {
		return
	}
	// Only the configured public URL: this runs on an anonymous visitor's
	// request, and its Host header could point the owner's links anywhere.
	if base := a.settings().BaseURL; base != "" {
		m.DropURL, m.AdminURL = base+"/d/"+slug, base+"/drops/"+m.DropID
	}
	m.AppName = a.settings().AppName
	if m.From == "" {
		m.From = m.Email
	}
	files, err := queryFiles(a.db, `SELECT `+fileCols+` FROM files WHERE submission_id=? ORDER BY name LIMIT 100`, subID)
	if err == nil {
		for _, f := range files {
			m.Files = append(m.Files, webhook.File{Name: f.Name, Size: f.Size})
		}
	}
	go func() {
		var err error
		for i, wait := range []time.Duration{0, 5 * time.Second, 30 * time.Second, 2 * time.Minute} {
			time.Sleep(wait)
			if err = m.Deliver(a.webhookClient, target, format, "tossr/"+version); err == nil {
				return
			}
			log.Printf("webhook for drop %s, attempt %d: %v", m.DropID, i+1, err)
		}
		a.logEvent(nil, Event{Owner: owner, Kind: "webhook_failed", Target: m.DropTitle, Detail: map[string]any{"error": err.Error()}})
	}()
}

// POST /api/drops/{id}/webhook-test — sends a test message to the given
// (possibly unsaved) URL and reports what happened.
func (a *App) handleTestWebhook(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "webhooks"); err != nil {
		return err
	}
	var body struct {
		URL    string `json:"url"`
		Format string `json:"format"`
		Title  string `json:"title"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	target, format, err := webhook.Validate(body.URL, body.Format)
	if err != nil {
		return errf(400, "%v", err)
	}
	if target == "" {
		return errf(400, "enter a webhook URL first")
	}
	m := webhook.Message{Test: true, DropTitle: body.Title, AppName: a.settings().AppName}
	if id := r.PathValue("id"); id != "new" {
		d, err := getDrop(a.db, `d.id=? AND d.user_id=?`, id, u.ID)
		if err != nil {
			return err
		}
		m.DropID, m.DropTitle = d.ID, d.Title
		if base := a.publicBase(r); base != "" {
			m.DropURL, m.AdminURL = base+"/d/"+d.Slug, base+"/drops/"+d.ID
		}
	}
	if m.DropTitle == "" {
		m.DropTitle = "Untitled drop"
	}
	if format == "auto" {
		format = webhook.DetectFormat(target)
	}
	if err := m.Deliver(a.webhookClient, target, format, "tossr/"+version); err != nil {
		return errf(502, "the webhook failed: %v", err)
	}
	return writeJSON(w, 200, map[string]any{"ok": true, "format": format})
}
