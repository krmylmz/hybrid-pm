package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/mail"
)

// outbox is a mail.Sender that hands messages to the test.
type outbox chan mail.Message

func (o outbox) Send(_ context.Context, m mail.Message) error {
	o <- m
	return nil
}

func (o outbox) next(t *testing.T) mail.Message {
	t.Helper()
	select {
	case m := <-o:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no e-mail sent")
		return mail.Message{}
	}
}

func (o outbox) none(t *testing.T) {
	t.Helper()
	select {
	case m := <-o:
		t.Fatalf("unexpected e-mail to %s", m.To)
	case <-time.After(200 * time.Millisecond):
	}
}

func withOutbox(o outbox) func(*Deps) {
	return func(d *Deps) {
		d.Mail = o
		d.PublicURL = "https://pm.example.com/"
	}
}

// tokenFrom extracts the token from the link in an e-mail.
func tokenFrom(t *testing.T, m mail.Message, path string) string {
	t.Helper()
	prefix := "https://pm.example.com" + path + "#token="
	i := strings.Index(m.Text, prefix)
	if i < 0 {
		t.Fatalf("no %s link in:\n%s", path, m.Text)
	}
	tok, _, _ := strings.Cut(m.Text[i+len(prefix):], "\n")
	return strings.TrimSpace(tok)
}

func TestPasswordReset(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	other := e.client() // a second session of the same user
	other.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]string{
		"tenant": "acme", "email": "admin@acme.test", "password": "a long enough password"}, nil)

	anon := e.client()
	// Unknown accounts get the same answer and no e-mail.
	anon.must(http.StatusAccepted, "POST", "/api/v1/auth/password-reset", map[string]string{"tenant": "acme", "email": "nobody@acme.test"}, nil)
	anon.must(http.StatusAccepted, "POST", "/api/v1/auth/password-reset", map[string]string{"tenant": "nope", "email": "admin@acme.test"}, nil)
	box.none(t)

	anon.must(http.StatusAccepted, "POST", "/api/v1/auth/password-reset", map[string]string{"tenant": "ACME", "email": "Admin@acme.test"}, nil)
	first := tokenFrom(t, box.next(t), "/reset-password")
	// A second request replaces the first link.
	anon.must(http.StatusAccepted, "POST", "/api/v1/auth/password-reset", map[string]string{"tenant": "acme", "email": "admin@acme.test"}, nil)
	m := box.next(t)
	if m.To != "admin@acme.test" || !strings.Contains(m.Subject, "parola") {
		t.Fatalf("mail: %+v", m)
	}
	tok := tokenFrom(t, m, "/reset-password")

	var er errResp
	confirm := func(token, pw string) int {
		return anon.do("POST", "/api/v1/auth/password-reset/confirm", map[string]string{"token": token, "password": pw}, &er)
	}
	if got := confirm(first, "brand new password 1"); got != http.StatusUnprocessableEntity || er.Error.Field != "token" {
		t.Fatalf("replaced link: %d %+v", got, er)
	}
	if got := confirm(tok, "short"); got != http.StatusUnprocessableEntity || er.Error.Field != "password" {
		t.Fatalf("weak password: %d %+v", got, er)
	}
	if got := confirm("garbage", "brand new password 1"); got != http.StatusUnprocessableEntity {
		t.Fatalf("garbage token: %d", got)
	}
	if got := confirm(tok, "brand new password 1"); got != http.StatusNoContent {
		t.Fatalf("reset: %d %+v", got, er)
	}
	if got := confirm(tok, "brand new password 2"); got != http.StatusUnprocessableEntity {
		t.Fatalf("link reused: %d", got)
	}

	// Every session ended; old password gone, new one works.
	for _, c := range []*client{admin, other} {
		if got := c.do("GET", "/api/v1/auth/me", nil, nil); got != http.StatusUnauthorized {
			t.Fatalf("session survived reset: %d", got)
		}
	}
	login := func(pw string) int {
		return anon.do("POST", "/api/v1/auth/login", map[string]string{"tenant": "acme", "email": "admin@acme.test", "password": pw}, nil)
	}
	if got := login("a long enough password"); got != http.StatusUnauthorized {
		t.Fatalf("old password: %d", got)
	}
	if got := login("brand new password 1"); got != http.StatusOK {
		t.Fatalf("new password: %d", got)
	}
}

func TestPasswordResetRateLimit(t *testing.T) {
	box := make(outbox, 10)
	l := DefaultRateLimits
	l.ResetRequestsPerAccount = 2
	e := newEnv(t, withOutbox(box), withLimits(l))
	e.client().signup("acme")
	c := e.client()
	for range 2 {
		c.must(http.StatusAccepted, "POST", "/api/v1/auth/password-reset", map[string]string{"tenant": "acme", "email": "admin@acme.test"}, nil)
	}
	if got := c.do("POST", "/api/v1/auth/password-reset", map[string]string{"tenant": "acme", "email": "admin@acme.test"}, nil); got != http.StatusTooManyRequests {
		t.Fatalf("third request: %d", got)
	}
	// Unknown accounts are limited the same way, so 429 reveals nothing.
	for range 2 {
		c.must(http.StatusAccepted, "POST", "/api/v1/auth/password-reset", map[string]string{"tenant": "acme", "email": "x@acme.test"}, nil)
	}
	if got := c.do("POST", "/api/v1/auth/password-reset", map[string]string{"tenant": "acme", "email": "x@acme.test"}, nil); got != http.StatusTooManyRequests {
		t.Fatalf("unknown account third request: %d", got)
	}
}

func TestChangePassword(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	c.signup("acme")
	other := e.client()
	other.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]string{
		"tenant": "acme", "email": "admin@acme.test", "password": "a long enough password"}, nil)

	var er errResp
	if got := c.do("POST", "/api/v1/auth/password", map[string]string{"current_password": "wrong one!!", "new_password": "brand new password 1"}, &er); got != http.StatusUnprocessableEntity || er.Error.Code != "invalid_current_password" {
		t.Fatalf("wrong current: %d %+v", got, er)
	}
	if got := c.do("POST", "/api/v1/auth/password", map[string]string{"current_password": "a long enough password", "new_password": "short"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "new_password" {
		t.Fatalf("weak new: %d %+v", got, er)
	}
	c.must(http.StatusNoContent, "POST", "/api/v1/auth/password", map[string]string{"current_password": "a long enough password", "new_password": "brand new password 1"}, nil)
	c.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, nil) // current session stays
	if got := other.do("GET", "/api/v1/auth/me", nil, nil); got != http.StatusUnauthorized {
		t.Fatalf("other session survived: %d", got)
	}
}
