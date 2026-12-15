package mail

import (
	"strings"
	"testing"
	"time"
)

func TestNewSMTP(t *testing.T) {
	s, err := NewSMTP("smtp://u%40x:p%3Ass@mail.example.com", "Hybrid PM <pm@example.com>")
	if err != nil {
		t.Fatal(err)
	}
	if s.Host != "mail.example.com:587" || s.Mode != "starttls" || s.Username != "u@x" || s.Password != "p:ss" {
		t.Fatalf("%+v", s)
	}
	if s, _ := NewSMTP("smtps://mail.example.com", "pm@example.com"); s.Host != "mail.example.com:465" || s.Mode != "tls" {
		t.Fatalf("smtps: %+v", s)
	}
	if s, _ := NewSMTP("smtp+plain://localhost:1025", "pm@example.com"); s.Mode != "plain" {
		t.Fatalf("plain: %+v", s)
	}
	for _, bad := range []string{"http://x", "smtp://", "smtp://mail.example.com"} {
		from := "pm@example.com"
		if bad == "smtp://mail.example.com" {
			from = "not an address"
		}
		if _, err := NewSMTP(bad, from); err == nil {
			t.Errorf("%q / %q accepted", bad, from)
		}
	}
}

func TestRender(t *testing.T) {
	raw, err := Render("Hybrid PM <pm@example.com>", Message{
		To: "ayşe@example.com", Subject: "Parola sıfırlama", Text: "Merhaba Ayşe,\nbağlantı: https://x/reset-password#token=abc\n",
	}, time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{
		"Subject: =?utf-8?q?Parola_s=C4=B1f=C4=B1rlama?=\r\n",
		"Content-Type: text/plain; charset=utf-8\r\n",
		"Merhaba Ay=C5=9Fe,\r\n",
		"\r\n\r\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if _, err := Render("pm@example.com", Message{To: "a@b.c", Subject: "x\r\nBcc: evil@x"}, time.Now()); err == nil {
		t.Fatal("header injection accepted")
	}
}
