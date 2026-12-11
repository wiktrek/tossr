package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Drop webhooks: when a drop receives files the server POSTs a message to a
// URL the owner set. The format is picked from the URL (or set explicitly) so
// ntfy, Discord, Slack and Gotify show a readable notification; anything else
// gets a JSON document.

var webhookFormats = map[string]bool{"auto": true, "json": true, "ntfy": true, "discord": true, "slack": true, "gotify": true}

func validateWebhook(raw, format string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if format == "" || !webhookFormats[format] {
		format = "auto"
	}
	if raw == "" {
		return "", format, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(raw) > 1000 {
		return "", "", errf(400, "webhook must be an http(s) URL")
	}
	return raw, format, nil
}

func detectWebhookFormat(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "json"
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case (host == "discord.com" || host == "discordapp.com") && strings.HasPrefix(u.Path, "/api/webhooks/"):
		return "discord"
	case host == "hooks.slack.com":
		return "slack"
	case strings.HasSuffix(u.Path, "/message") && u.Query().Get("token") != "":
		return "gotify"
	case host == "ntfy.sh" || strings.HasPrefix(host, "ntfy."):
		return "ntfy"
	}
	return "json"
}

type webhookMsg struct {
	DropID, DropTitle, DropURL, AdminURL string
	SubID, From, Email, Message          string
	Files                                []webhookFile
	FileCount, Size                      int64
	Test                                 bool
}

type webhookFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (m *webhookMsg) text() string {
	if m.Test {
		return fmt.Sprintf("Test notification for the drop %q. Webhooks are set up correctly.", m.DropTitle)
	}
	from := m.From
	if from == "" {
		from = "Someone"
	}
	files := "1 file"
	if m.FileCount != 1 {
		files = fmt.Sprintf("%d files", m.FileCount)
	}
	return fmt.Sprintf("%s sent %s (%s) to %s", from, files, formatSize(m.Size), m.DropTitle)
}

// request builds the HTTP request for one delivery.
func (m *webhookMsg) request(ctx context.Context, target, format string) (*http.Request, error) {
	if format == "auto" {
		format = detectWebhookFormat(target)
	}
	text := m.text()
	body := text
	if m.Message != "" {
		body += "\n\n“" + m.Message + "”"
	}
	if m.AdminURL != "" {
		body += "\n" + m.AdminURL
	}
	var payload any
	switch format {
	case "ntfy":
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(strings.TrimSuffix(body, "\n"+m.AdminURL)))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Title", "New files in "+m.DropTitle)
		req.Header.Set("Tags", "inbox_tray")
		if m.AdminURL != "" {
			req.Header.Set("Click", m.AdminURL)
		}
		return req, nil
	case "discord":
		payload = map[string]any{"username": "tossr", "content": body}
	case "slack":
		payload = map[string]any{"text": body}
	case "gotify":
		p := map[string]any{"title": "New files in " + m.DropTitle, "message": body, "priority": 5}
		if m.AdminURL != "" {
			p["extras"] = map[string]any{"client::notification": map[string]any{"click": map[string]any{"url": m.AdminURL}}}
		}
		payload = p
	default:
		event := "drop.upload"
		if m.Test {
			event = "drop.test"
		}
		files := m.Files
		if files == nil {
			files = []webhookFile{}
		}
		payload = map[string]any{
			"event": event, "text": text,
			"drop": map[string]any{"id": m.DropID, "title": m.DropTitle, "url": m.DropURL},
			"submission": map[string]any{"id": m.SubID, "name": m.From, "email": m.Email, "message": m.Message,
				"files": m.FileCount, "size": m.Size},
			"files": files, "link": m.AdminURL,
		}
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

var webhookClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse // a POST shouldn't wander off
	},
}

// deliver makes one attempt and returns a short human error.
func (m *webhookMsg) deliver(target, format string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := m.request(ctx, target, format)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "tossr/"+version)
	if m.Test {
		req.Header.Set("X-Tossr-Event", "drop.test")
	} else {
		req.Header.Set("X-Tossr-Event", "drop.upload")
	}
	res, err := webhookClient.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return ue.Err
		}
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		snippet, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		msg := strings.TrimSpace(string(snippet))
		if msg != "" {
			return fmt.Errorf("HTTP %d: %s", res.StatusCode, msg)
		}
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	return nil
}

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
	var m webhookMsg
	var owner, target, format, slug string
	err := a.db.QueryRow(`SELECT d.id, d.user_id, d.title, d.slug, d.webhook_url, d.webhook_format,
		s.id, s.name, s.email, s.message, s.file_count, s.total_size
		FROM submissions s JOIN drops d ON d.id=s.drop_id WHERE s.id=?`, subID).
		Scan(&m.DropID, &owner, &m.DropTitle, &slug, &target, &format, &m.SubID, &m.From, &m.Email, &m.Message, &m.FileCount, &m.Size)
	if err != nil || target == "" || !ownerActive(a.db, owner, "webhooks") {
		return
	}
	if base := a.publicBase(r); base != "" {
		m.DropURL, m.AdminURL = base+"/d/"+slug, base+"/drops/"+m.DropID
	}
	if m.From == "" {
		m.From = m.Email
	}
	files, err := queryFiles(a.db, `SELECT `+fileCols+` FROM files WHERE submission_id=? ORDER BY name LIMIT 100`, subID)
	if err == nil {
		for _, f := range files {
			m.Files = append(m.Files, webhookFile{f.Name, f.Size})
		}
	}
	go func() {
		var err error
		for i, wait := range []time.Duration{0, 5 * time.Second, 30 * time.Second, 2 * time.Minute} {
			time.Sleep(wait)
			if err = m.deliver(target, format); err == nil {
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
	target, format, err := validateWebhook(body.URL, body.Format)
	if err != nil {
		return err
	}
	if target == "" {
		return errf(400, "enter a webhook URL first")
	}
	m := webhookMsg{Test: true, DropTitle: body.Title}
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
		format = detectWebhookFormat(target)
	}
	if err := m.deliver(target, format); err != nil {
		return errf(502, "the webhook failed: %v", err)
	}
	return writeJSON(w, 200, map[string]any{"ok": true, "format": format})
}
