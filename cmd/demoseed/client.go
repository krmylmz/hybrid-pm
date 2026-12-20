package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/krmylmz/hybrid-pm/internal/db"
)

// seeder holds the state of one run.
type seeder struct {
	h        http.Handler
	pool     *pgxpool.Pool
	ctx      context.Context
	slug     string
	password string
	today    time.Time
	filesDir string
	tenantID string

	users    map[string]*user // by person key
	projects map[string]*proj // by project key
	order    []*proj
	// resources by person key (and generic resource keys)
	resources map[string]string
	calendars map[string]string // tr, kr, field
	holidays  map[string]map[string]bool
	leaves    map[string]map[string]bool // person key -> day -> on leave
	approvers map[string]string          // project key -> person key of its pm
	plans     []workPlan
	out       io.Writer
}

type user struct {
	p      person
	id     string
	cookie string
}

// apiError is a non-2xx answer.
type apiError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("%s %s: %d %s", e.Method, e.Path, e.Status, strings.TrimSpace(e.Body))
}

// call sends one API request as u (nil = anonymous). body is JSON-encoded
// unless it is a []byte (raw upload).
func (s *seeder) call(u *user, method, path string, body any, out any, headers ...string) error {
	var rd *bytes.Reader
	ctype := "application/json"
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case []byte:
		rd = bytes.NewReader(b)
		ctype = "application/octet-stream"
	default:
		js, err := json.Marshal(b)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(js)
	}
	req := httptest.NewRequestWithContext(s.ctx, method, "http://demo.local/api/v1"+path, rd)
	if body != nil || method == "POST" || method == "PUT" || method == "PATCH" {
		req.Header.Set("Content-Type", ctype)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	if u != nil && u.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "hpm_session", Value: u.cookie})
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	res := rec.Result()
	if res.StatusCode >= 300 {
		return &apiError{Method: method, Path: path, Status: res.StatusCode, Body: rec.Body.String()}
	}
	for _, c := range res.Cookies() {
		if c.Name == "hpm_session" && u != nil {
			u.cookie = c.Value
		}
	}
	if out != nil && rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			return fmt.Errorf("%s %s: decode: %w", method, path, err)
		}
	}
	return nil
}

// must is call that stops the run on any error.
func (s *seeder) must(u *user, method, path string, body any, out any, headers ...string) {
	if err := s.call(u, method, path, body, out, headers...); err != nil {
		fatal("%v", err)
	}
}

func (s *seeder) as(key string) *user {
	u, ok := s.users[key]
	if !ok {
		fatal("unknown person %q", key)
	}
	if u.cookie == "" {
		var out struct{}
		s.must(u, "POST", "/auth/login", map[string]string{"tenant": s.slug, "email": u.p.email(), "password": s.password}, &out)
	}
	return u
}

// sql runs fn in a transaction scoped to the demo tenant (RLS applies).
func (s *seeder) sql(fn func(tx pgx.Tx) error) {
	if err := db.InTenant(s.ctx, s.pool, s.tenantID, fn); err != nil {
		fatal("sql: %v", err)
	}
}

func esc(s string) string { return url.PathEscape(s) }

// ---------------------------------------------------------------- dates

const dayFmt = time.DateOnly

func ds(t time.Time) string { return t.Format(dayFmt) }

func pd(s string) time.Time {
	t, err := time.Parse(dayFmt, s)
	if err != nil {
		fatal("bad date %q", s)
	}
	return t
}

// monday is the Monday of t's week.
func monday(t time.Time) time.Time {
	wd := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -wd)
}

func weekend(t time.Time) bool { return t.Weekday() == time.Saturday || t.Weekday() == time.Sunday }

func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func ptr[T any](v T) *T { return &v }
