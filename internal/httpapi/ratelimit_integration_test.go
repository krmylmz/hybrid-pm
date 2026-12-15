package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func withLimits(l RateLimits) func(*Deps) {
	return func(d *Deps) {
		d.RateLimits = &l
		d.ClientIPHeader = "X-Forwarded-For"
	}
}

// loginFrom signs in with the caller IP set through the trusted proxy header.
func (e *env) loginFrom(ip, tenant, email, pw string) *http.Response {
	e.t.Helper()
	b, _ := json.Marshal(map[string]string{"tenant": tenant, "email": email, "password": pw})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/auth/login", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", ip)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func TestLoginRateLimitPerAccount(t *testing.T) {
	e := newEnv(t, withLimits(RateLimits{
		LoginFailuresPerIP: 100, LoginFailuresPerAccount: 3, LoginWindow: time.Minute,
		SignupsPerIP: 100, SignupWindow: time.Minute,
	}))
	e.client().signup("acme")
	const good = "a long enough password"

	// A success in between clears the account counter.
	for i := range 2 {
		if r := e.loginFrom("198.51.100.1", "acme", "admin@acme.test", "wrong password!!"); r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d", i+1, r.StatusCode)
		}
	}
	if r := e.loginFrom("198.51.100.1", "acme", "admin@acme.test", good); r.StatusCode != http.StatusOK {
		t.Fatalf("good login: %d", r.StatusCode)
	}

	// Three failures from different IPs lock the account (any case of the e-mail).
	for i, ip := range []string{"198.51.100.2", "198.51.100.3", "198.51.100.4"} {
		if r := e.loginFrom(ip, "acme", "admin@acme.test", "wrong password!!"); r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d", i+1, r.StatusCode)
		}
	}
	r := e.loginFrom("198.51.100.5", "ACME", "Admin@Acme.test", good)
	if r.StatusCode != http.StatusTooManyRequests || r.Header.Get("Retry-After") == "" {
		t.Fatalf("locked account: %d, Retry-After %q", r.StatusCode, r.Header.Get("Retry-After"))
	}
	// Other accounts are unaffected.
	if r := e.loginFrom("198.51.100.5", "acme", "other@acme.test", good); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("other account: %d", r.StatusCode)
	}
}

func TestLoginRateLimitPerIP(t *testing.T) {
	e := newEnv(t, withLimits(RateLimits{
		LoginFailuresPerIP: 3, LoginFailuresPerAccount: 100, LoginWindow: time.Minute,
		SignupsPerIP: 100, SignupWindow: time.Minute,
	}))
	e.client().signup("acme")
	const good = "a long enough password"

	// Successful sign-ins from one address (an office NAT) do not count.
	for range 5 {
		if r := e.loginFrom("203.0.113.9", "acme", "admin@acme.test", good); r.StatusCode != http.StatusOK {
			t.Fatalf("good login: %d", r.StatusCode)
		}
	}
	// Spraying many accounts from one IP is stopped after 3 failures.
	for i := range 3 {
		email := []string{"a@acme.test", "b@acme.test", "c@acme.test"}[i]
		if r := e.loginFrom("203.0.113.9", "acme", email, good); r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d", i+1, r.StatusCode)
		}
	}
	if r := e.loginFrom("203.0.113.9", "acme", "admin@acme.test", good); r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("blocked IP: %d", r.StatusCode)
	}
	// Another IP still gets in; a forged left-hand X-Forwarded-For entry does not help.
	if r := e.loginFrom("192.0.2.1", "acme", "admin@acme.test", good); r.StatusCode != http.StatusOK {
		t.Fatalf("other IP: %d", r.StatusCode)
	}
	if r := e.loginFrom("192.0.2.99, 203.0.113.9", "acme", "admin@acme.test", good); r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("forged XFF prefix: %d", r.StatusCode)
	}
}

func TestSignupRateLimit(t *testing.T) {
	e := newEnv(t, withLimits(RateLimits{
		LoginFailuresPerIP: 100, LoginFailuresPerAccount: 100, LoginWindow: time.Minute,
		SignupsPerIP: 2, SignupWindow: time.Minute,
	}))
	c := e.client()
	c.signup("one")
	c.signup("two")
	if got := c.do("POST", "/api/v1/auth/signup", map[string]string{
		"tenant_slug": "three", "tenant_name": "x", "email": "x@x.test", "password": "a long enough password", "display_name": "x",
	}, nil); got != http.StatusTooManyRequests {
		t.Fatalf("third sign-up: %d", got)
	}
}
