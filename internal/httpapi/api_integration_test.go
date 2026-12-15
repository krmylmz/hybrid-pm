package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/krmylmz/hybrid-pm/internal/auth"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/dbtest"
)

// End-to-end API tests against a real database, connected as a non-owner
// role so row level security applies. Skipped without TEST_DATABASE_URL.

type env struct {
	t     *testing.T
	srv   *httptest.Server
	owner string // superuser URL of the test database
	pool  *pgxpool.Pool
}

func newEnv(t *testing.T, opts ...func(*Deps)) *env {
	t.Helper()
	ownerURL := dbtest.FreshDB(t)
	ctx := context.Background()
	if _, err := db.Migrate(ctx, ownerURL); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, dbtest.AppRole(t, ownerURL))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	d := Deps{
		Log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		Pool:           pool,
		AllowSignup:    true,
		PasswordParams: &auth.Params{Memory: 1024, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16},
	}
	for _, o := range opts {
		o(&d)
	}
	h := NewHandler(d)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &env{t: t, srv: srv, owner: ownerURL, pool: pool}
}

// client is a browser-like user with its own cookie jar.
type client struct {
	e  *env
	hc *http.Client
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, hc: &http.Client{Jar: jar}}
}

// do sends a JSON request and decodes a JSON response into out (if non-nil).
func (c *client) do(method, path string, body any, out any) int {
	c.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, rd)
	if method != http.MethodGet && method != http.MethodDelete {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.hc.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			c.e.t.Fatalf("%s %s: decode %q: %v", method, path, raw, err)
		}
	}
	return res.StatusCode
}

func (c *client) must(want int, method, path string, body any, out any) {
	c.e.t.Helper()
	var raw json.RawMessage
	got := c.do(method, path, body, &raw)
	if got != want {
		c.e.t.Fatalf("%s %s: status %d, want %d; body %s", method, path, got, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.e.t.Fatal(err)
		}
	}
}

type item struct {
	ID       string  `json:"id"`
	Key      string  `json:"key"`
	WBS      string  `json:"wbs"`
	ParentID *string `json:"parent_id"`
	Title    string  `json:"title"`
	Type     string  `json:"type"`
}

type errResp struct {
	Error struct{ Code, Field string } `json:"error"`
}

func (c *client) signup(slug string) {
	c.e.t.Helper()
	c.must(http.StatusCreated, "POST", "/api/v1/auth/signup", map[string]string{
		"tenant_slug": slug, "tenant_name": slug + " Inc", "email": "admin@" + slug + ".test",
		"password": "a long enough password", "display_name": "Admin",
	}, nil)
}

func TestAuthFlow(t *testing.T) {
	e := newEnv(t)
	anon := e.client()
	if got := anon.do("GET", "/api/v1/projects", nil, nil); got != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", got)
	}

	c := e.client()
	c.signup("acme")
	var me struct {
		User   auth.User   `json:"user"`
		Tenant auth.Tenant `json:"tenant"`
	}
	c.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, &me)
	if me.User.Role != "admin" || me.Tenant.Slug != "acme" || me.Tenant.BaseCurrency != "TRY" {
		t.Fatalf("me = %+v", me)
	}
	// Own language (web client and e-mails).
	c.must(http.StatusOK, "PATCH", "/api/v1/auth/me", map[string]string{"locale": "en"}, &me)
	if me.User.Locale != "en" {
		t.Fatalf("locale = %q", me.User.Locale)
	}
	if got := c.do("PATCH", "/api/v1/auth/me", map[string]string{"locale": "de"}, nil); got != http.StatusUnprocessableEntity {
		t.Fatalf("bad locale: %d", got)
	}

	// Same slug again: conflict. Weak password: 422 on the password field.
	var er errResp
	if got := e.client().do("POST", "/api/v1/auth/signup", map[string]string{
		"tenant_slug": "acme", "tenant_name": "x", "email": "x@x.test", "password": "a long enough password", "display_name": "x",
	}, &er); got != http.StatusConflict {
		t.Fatalf("duplicate slug: %d", got)
	}
	if got := e.client().do("POST", "/api/v1/auth/signup", map[string]string{
		"tenant_slug": "other", "tenant_name": "x", "email": "x@x.test", "password": "short", "display_name": "x",
	}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "password" {
		t.Fatalf("weak password: %d %+v", got, er)
	}

	c.must(http.StatusNoContent, "POST", "/api/v1/auth/logout", map[string]string{}, nil)
	if got := c.do("GET", "/api/v1/auth/me", nil, nil); got != http.StatusUnauthorized {
		t.Fatalf("after logout: %d", got)
	}

	login := func(tenant, email, pw string) int {
		return c.do("POST", "/api/v1/auth/login", map[string]string{"tenant": tenant, "email": email, "password": pw}, nil)
	}
	for _, bad := range [][3]string{
		{"acme", "admin@acme.test", "wrong password!!"},
		{"acme", "nobody@acme.test", "a long enough password"},
		{"nope", "admin@acme.test", "a long enough password"},
	} {
		if got := login(bad[0], bad[1], bad[2]); got != http.StatusUnauthorized {
			t.Errorf("login %v: %d", bad, got)
		}
	}
	if got := login("ACME", "Admin@Acme.test", "a long enough password"); got != http.StatusOK {
		t.Fatalf("login: %d", got)
	}
	c.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, nil)

	// A forged token that names another tenant does not authenticate.
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer 22222222-2222-2222-2222-222222222222.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("forged token: %d", res.StatusCode)
	}
}

func TestWritesRequireJSON(t *testing.T) {
	e := newEnv(t)
	res, err := http.Post(e.srv.URL+"/api/v1/auth/login", "application/x-www-form-urlencoded", bytes.NewBufferString("a=b"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", res.StatusCode)
	}
}

func TestProjectsAndWorkItems(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	c.signup("acme")

	var p struct {
		Key, Currency, Methodology, Status string
		OwnerID                            *string `json:"owner_id"`
	}
	c.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{
		"key": "HPM", "name": "Hybrid PM", "start_date": "2027-01-04",
	}, &p)
	if p.Currency != "TRY" || p.Methodology != "hybrid" || p.Status != "planned" || p.OwnerID == nil {
		t.Fatalf("defaults: %+v", p)
	}
	var er errResp
	if got := c.do("POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x"}, &er); got != http.StatusConflict {
		t.Fatalf("duplicate key: %d", got)
	}
	if got := c.do("POST", "/api/v1/projects", map[string]any{"key": "h", "name": "x"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "key" {
		t.Fatalf("bad key: %d %+v", got, er)
	}
	if got := c.do("POST", "/api/v1/projects", map[string]any{"key": "ABC", "name": "x", "bogus": 1}, nil); got != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", got)
	}
	if got := c.do("PATCH", "/api/v1/projects/HPM", map[string]any{"finish_date": "2026-01-01"}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("finish before start: %d", got)
	}
	c.must(http.StatusOK, "PATCH", "/api/v1/projects/hpm", map[string]any{"status": "active", "health": "green", "customer_name": "Acme"}, &p)
	if p.Status != "active" {
		t.Fatalf("patch: %+v", p)
	}

	// Build: phase(1) > task(1.1), task(1.2); milestone(2).
	var phase, t1, t2, ms item
	c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "phase", "title": "Design"}, &phase)
	c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "Wireframes", "parent_id": phase.ID, "estimate_hours": 16, "story_points": 3}, &t1)
	c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "Review", "parent_id": "HPM-1"}, &t2)
	c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "milestone", "title": "Design signed off"}, &ms)
	if phase.Key != "HPM-1" || t1.WBS != "1.1" || t2.WBS != "1.2" || ms.WBS != "2" {
		t.Fatalf("keys/wbs: %+v %+v %+v %+v", phase, t1, t2, ms)
	}
	if got := c.do("POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "x", "parent_id": ms.ID}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("child of milestone: %d", got)
	}
	if got := c.do("POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "milestone", "title": "x", "duration_days": 2}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("milestone with duration: %d", got)
	}

	// Reorder: Review before Wireframes.
	var got item
	c.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+t2.Key, map[string]any{"sort_order": 0.5}, &got)
	if got.WBS != "1.1" {
		t.Fatalf("reorder: wbs %s", got.WBS)
	}
	// Move the phase under itself or its child: refused.
	if code := c.do("PATCH", "/api/v1/work-items/"+phase.ID, map[string]any{"parent_id": t1.ID}, &er); code != http.StatusUnprocessableEntity {
		t.Fatalf("cycle: %d", code)
	}
	// Move Wireframes to the root: it becomes the last root item (3).
	c.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+t1.ID, map[string]any{"parent_id": nil, "title": "Wireframes v2"}, &got)
	if got.ParentID != nil || got.WBS != "3" || got.Title != "Wireframes v2" {
		t.Fatalf("move to root: %+v", got)
	}
	// And back under the phase, then delete the phase with its subtree.
	c.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+t1.ID, map[string]any{"parent_id": phase.ID}, &got)
	if got.WBS != "1.2" {
		t.Fatalf("move back: %+v", got)
	}

	var list struct{ Items []item }
	c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/work-items", nil, &list)
	if len(list.Items) != 4 {
		t.Fatalf("list: %d items", len(list.Items))
	}
	wantOrder := []string{"1", "1.1", "1.2", "2"}
	for i, w := range wantOrder {
		if list.Items[i].WBS != w {
			t.Fatalf("tree order: %+v", list.Items)
		}
	}

	c.must(http.StatusNoContent, "DELETE", "/api/v1/work-items/HPM-1", nil, nil)
	c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/work-items", nil, &list)
	if len(list.Items) != 1 || list.Items[0].ID != ms.ID || list.Items[0].WBS != "1" {
		t.Fatalf("after delete: %+v", list.Items)
	}
	if code := c.do("GET", "/api/v1/work-items/"+t1.ID, nil, nil); code != http.StatusNotFound {
		t.Fatalf("deleted child still visible: %d", code)
	}

	// Archived projects are read-only and hidden by default.
	c.must(http.StatusOK, "POST", "/api/v1/projects/HPM/archive", map[string]any{}, nil)
	if code := c.do("POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "x"}, &er); code != http.StatusConflict {
		t.Fatalf("write to archived: %d", code)
	}
	var plist struct{ Items []json.RawMessage }
	c.must(http.StatusOK, "GET", "/api/v1/projects", nil, &plist)
	if len(plist.Items) != 0 {
		t.Fatalf("archived project listed")
	}
	c.must(http.StatusOK, "GET", "/api/v1/projects?archived=true", nil, &plist)
	if len(plist.Items) != 1 {
		t.Fatalf("archived=true: %d", len(plist.Items))
	}
	c.must(http.StatusOK, "POST", "/api/v1/projects/HPM/restore", map[string]any{}, nil)
}

func TestTenantIsolation(t *testing.T) {
	e := newEnv(t)
	acme := e.client()
	acme.signup("acme")
	var task item
	acme.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "Acme project"}, nil)
	acme.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "secret"}, &task)

	beta := e.client()
	beta.signup("beta")
	var list struct{ Items []json.RawMessage }
	beta.must(http.StatusOK, "GET", "/api/v1/projects", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("beta sees acme projects")
	}
	for _, path := range []string{"/api/v1/projects/HPM", "/api/v1/projects/HPM/work-items", "/api/v1/work-items/" + task.ID, "/api/v1/work-items/HPM-1"} {
		if code := beta.do("GET", path, nil, nil); code != http.StatusNotFound {
			t.Errorf("beta GET %s: %d", path, code)
		}
	}
	if code := beta.do("PATCH", "/api/v1/work-items/"+task.ID, map[string]any{"title": "pwned"}, nil); code != http.StatusNotFound {
		t.Errorf("beta PATCH: %d", code)
	}
	if code := beta.do("DELETE", "/api/v1/work-items/"+task.ID, nil, nil); code != http.StatusNotFound {
		t.Errorf("beta DELETE: %d", code)
	}
	// Same project key in another tenant is fine; a parent from another tenant is not.
	beta.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "Beta project"}, nil)
	var er errResp
	if code := beta.do("POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "x", "parent_id": task.ID}, &er); code != http.StatusUnprocessableEntity || er.Error.Field != "parent_id" {
		t.Errorf("cross-tenant parent: %d %+v", code, er)
	}
	var got item
	acme.must(http.StatusOK, "GET", "/api/v1/work-items/HPM-1", nil, &got)
	if got.Title != "secret" {
		t.Fatalf("acme item changed: %+v", got)
	}
}

func TestReadOnlyRole(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	c.signup("acme")
	c.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x"}, nil)

	// Demote the admin to viewer directly in the database (no user admin API yet).
	owner, err := db.Open(context.Background(), e.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := owner.Exec(context.Background(), `UPDATE app_user SET role = 'viewer'`); err != nil {
		t.Fatal(err)
	}
	c.must(http.StatusOK, "GET", "/api/v1/projects/HPM", nil, nil)
	if code := c.do("POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "x"}, nil); code != http.StatusForbidden {
		t.Fatalf("viewer write: %d", code)
	}
}
