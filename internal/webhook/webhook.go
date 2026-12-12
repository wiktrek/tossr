// Package webhook sends drop notifications: when a drop receives files the
// server POSTs a message to a URL the owner set. The format is picked from the
// URL (or set explicitly) so ntfy, Discord, Slack and Gotify show a readable
// notification; anything else gets a JSON document.
package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"tossr/internal/size"
)

// ErrBadURL is returned by Validate for anything but an http(s) URL.
var ErrBadURL = errors.New("webhook must be an http(s) URL")

// formats are the accepted format names; "auto" picks one from the URL.
var formats = map[string]bool{"auto": true, "json": true, "ntfy": true, "discord": true, "slack": true, "gotify": true}

// Validate trims and checks a webhook URL and format. An empty URL is allowed (no webhook).
func Validate(raw, format string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if format == "" || !formats[format] {
		format = "auto"
	}
	if raw == "" {
		return "", format, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(raw) > 1000 {
		return "", "", ErrBadURL
	}
	return raw, format, nil
}

// DetectFormat picks the message format a URL expects.
func DetectFormat(raw string) string {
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

// Message is one notification about a drop.
type Message struct {
	AppName                              string
	DropID, DropTitle, DropURL, AdminURL string
	SubID, From, Email, Message          string
	Files                                []File
	FileCount, Size                      int64
	Test                                 bool
}

// File is one received file listed in a notification.
type File struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (m *Message) text() string {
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
	return fmt.Sprintf("%s sent %s (%s) to %s", from, files, size.Format(m.Size), m.DropTitle)
}

// request builds the HTTP request for one delivery.
func (m *Message) request(ctx context.Context, target, format string) (*http.Request, error) {
	if format == "auto" {
		format = DetectFormat(target)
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
		payload = map[string]any{"username": m.AppName, "content": body}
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
			files = []File{}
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

// ErrPrivate means the target resolved to an address NewClient refuses.
var ErrPrivate = errors.New("this address is on the server's own network; set TOSSR_WEBHOOK_ALLOW_PRIVATE=true to allow it")

// blockedWebhookIP reports addresses a webhook must not reach by default:
// the server itself, the local network and cloud metadata endpoints. Without
// this, anyone allowed to set a webhook could probe internal services.
func blocked(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() ||
		(ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xc0 == 64) // 100.64.0.0/10 (CGNAT, Tailscale)
}

// NewClient returns the HTTP client for deliveries. Unless allowPrivate is set it
// refuses to connect to loopback, private and link-local addresses.
func NewClient(allowPrivate bool) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		// checked on the resolved address at connect time, so DNS tricks can't get around it
		d.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); ip == nil || blocked(ip) {
				return ErrPrivate
			}
			return nil
		}
	}
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil, // a proxy would hide the real destination from the check above
			DialContext:         d.DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
			MaxIdleConns:        10,
			IdleConnTimeout:     90 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse // a POST shouldn't wander off
		},
	}
}

// Deliver makes one attempt and returns a short human error.
func (m *Message) Deliver(client *http.Client, target, format, userAgent string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := m.request(ctx, target, format)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	if m.Test {
		req.Header.Set("X-Tossr-Event", "drop.test")
	} else {
		req.Header.Set("X-Tossr-Event", "drop.upload")
	}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrPrivate) {
			return ErrPrivate
		}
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
