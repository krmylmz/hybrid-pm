// Package mail sends plain-text transactional e-mail (password reset,
// invitations). SMTP only, no third-party API; templates live with callers.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

// Message is one plain-text e-mail.
type Message struct {
	To      string
	Subject string
	Text    string
}

// Sender delivers messages.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// SMTP sends through an SMTP server.
type SMTP struct {
	Host     string // host:port
	From     string // RFC 5322 address, e.g. "Hybrid PM <pm@example.com>"
	Username string
	Password string
	// Mode: "starttls" (smtp://, STARTTLS required), "tls" (smtps://,
	// implicit TLS) or "plain" (smtp+plain://, no TLS; local dev relays only).
	Mode string
}

// NewSMTP parses a URL such as smtp://user:pass@mail.example.com:587,
// smtps://user:pass@mail.example.com:465 or smtp+plain://localhost:1025.
func NewSMTP(rawURL, from string) (*SMTP, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("SMTP_URL: %w", err)
	}
	s := &SMTP{From: from}
	defPort := ""
	switch u.Scheme {
	case "smtp":
		s.Mode, defPort = "starttls", "587"
	case "smtps":
		s.Mode, defPort = "tls", "465"
	case "smtp+plain":
		s.Mode, defPort = "plain", "25"
	default:
		return nil, fmt.Errorf("SMTP_URL: scheme must be smtp, smtps or smtp+plain, got %q", u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, errors.New("SMTP_URL: host missing")
	}
	port := u.Port()
	if port == "" {
		port = defPort
	}
	s.Host = net.JoinHostPort(u.Hostname(), port)
	if u.User != nil {
		s.Username = u.User.Username()
		s.Password, _ = u.User.Password()
	}
	if _, err := mail.ParseAddress(from); err != nil {
		return nil, fmt.Errorf("MAIL_FROM: %w", err)
	}
	return s, nil
}

// Send delivers m. It honours ctx for the connection and overall deadline.
func (s *SMTP) Send(ctx context.Context, m Message) error {
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return err
	}
	to, err := mail.ParseAddress(m.To)
	if err != nil {
		return fmt.Errorf("mail: bad recipient: %w", err)
	}
	body, err := Render(s.From, m, time.Now())
	if err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(s.Host)

	d := net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if s.Mode == "tls" {
		conn, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: host}}).DialContext(ctx, "tcp", s.Host)
	} else {
		conn, err = d.DialContext(ctx, "tcp", s.Host)
	}
	if err != nil {
		return err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(time.Minute))
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if s.Mode == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("mail: server does not offer STARTTLS (use smtps:// or smtp+plain:// for a local relay)")
		}
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return err
		}
	}
	if s.Username != "" {
		// net/smtp refuses PLAIN auth without TLS except to localhost.
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, host)); err != nil {
			return err
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// Render builds the RFC 5322 message: UTF-8 text, quoted-printable body,
// RFC 2047 encoded subject. CR/LF in header values is rejected.
func Render(from string, m Message, now time.Time) ([]byte, error) {
	for _, v := range []string{from, m.To, m.Subject} {
		if strings.ContainsAny(v, "\r\n") {
			return nil, errors.New("mail: header value contains a line break")
		}
	}
	fa, err := mail.ParseAddress(from)
	if err != nil {
		return nil, err
	}
	var id [12]byte
	_, _ = rand.Read(id[:])
	domain := "localhost"
	if i := strings.LastIndexByte(fa.Address, '@'); i >= 0 {
		domain = fa.Address[i+1:]
	}
	var b bytes.Buffer
	hdr := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	hdr("From", fa.String())
	hdr("To", m.To)
	hdr("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	hdr("Date", now.Format(time.RFC1123Z))
	hdr("Message-ID", "<"+hex.EncodeToString(id[:])+"@"+domain+">")
	hdr("MIME-Version", "1.0")
	hdr("Content-Type", "text/plain; charset=utf-8")
	hdr("Content-Transfer-Encoding", "quoted-printable")
	hdr("Auto-Submitted", "auto-generated")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	if _, err := qp.Write([]byte(strings.ReplaceAll(m.Text, "\n", "\r\n"))); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Log "sends" by writing to the log. For development without an SMTP
// server: the full text (including links) is logged, so never use it in prod.
type Log struct{ Log *slog.Logger }

func (l Log) Send(_ context.Context, m Message) error {
	l.Log.Info("mail (dev, not sent)", "to", m.To, "subject", m.Subject, "text", m.Text)
	return nil
}

// Disabled drops messages with a warning. Used in prod without SMTP_URL.
type Disabled struct{ Log *slog.Logger }

func (d Disabled) Send(_ context.Context, m Message) error {
	d.Log.Warn("mail not sent: SMTP_URL is not configured", "subject", m.Subject)
	return nil
}
