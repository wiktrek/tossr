package server

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/smtp"
	"os"
	"time"
)

func (a *App) notifySecurity(e Event) {
	switch e.Kind {
	case "new_device", "ip_banned", "passkey_added", "passkeys_removed", "public_links_revoked", "totp_disabled":
	case "login_failed", "share_denied", "share_password_failed", "webdav_login_failed":
		var count int
		if a.db.QueryRow("SELECT count(*) FROM events WHERE owner_id=? AND kind=? AND at>=?", e.Owner, e.Kind, now()-600).Scan(&count) != nil || count != 3 {
			return
		}
	default:
		return
	}
	if os.Getenv("TOSSR_ALERT_TO")+os.Getenv("TOSSR_ALERT_DISCORD")+os.Getenv("TOSSR_ALERT_WEBHOOK") == "" {
		return
	}
	var name string
	if e.Owner != "" {
		_ = a.db.QueryRow("SELECT username FROM users WHERE id=?", e.Owner).Scan(&name)
	}
	text := fmt.Sprintf("Tossr security alert · %s · account %s · %s", e.Kind, name, e.IP)
	select {
	case a.notifyLimit <- struct{}{}:
	default:
		log.Print("security notification queue full")
		return
	}
	go func() {
		defer func() { <-a.notifyLimit }()
		for _, channel := range []string{"TOSSR_ALERT_DISCORD", "TOSSR_ALERT_WEBHOOK"} {
			if target := os.Getenv(channel); target != "" {
				payload := map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}}
				if channel == "TOSSR_ALERT_WEBHOOK" {
					payload = map[string]any{"event": e.Kind, "account": name, "ip": e.IP, "at": now()}
				}
				b, _ := json.Marshal(payload)
				resp, err := a.webhookClient.Post(target, "application/json", bytes.NewReader(b))
				if err != nil {
					log.Printf("%s delivery failed", channel)
					continue
				}
				resp.Body.Close()
				if resp.StatusCode >= 300 {
					log.Printf("%s returned %d", channel, resp.StatusCode)
				}
			}
		}
		if to := os.Getenv("TOSSR_ALERT_TO"); to != "" {
			if err := sendAlert(to, text); err != nil {
				log.Print("security email delivery failed")
			}
		}
	}()
}
func sendAlert(to, text string) error {
	addr := os.Getenv("TOSSR_SMTP_ADDR")
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if user := os.Getenv("TOSSR_SMTP_USER"); user != "" {
		if err = c.Auth(smtp.PlainAuth("", user, os.Getenv("TOSSR_SMTP_PASSWORD"), host)); err != nil {
			return err
		}
	}
	from := os.Getenv("TOSSR_SMTP_FROM")
	if err = c.Mail(from); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return err
	}
	out, err := c.Data()
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(out, "From: %s\r\nTo: %s\r\nSubject: Tossr security alert\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", from, to, text); err != nil {
		return err
	}
	return out.Close()
}
