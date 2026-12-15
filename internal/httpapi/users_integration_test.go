package httpapi

import (
	"net/http"
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/auth"
)

type userResp struct {
	ID     string `json:"id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	Status string `json:"status"`
}

func TestInviteFlow(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")

	var er errResp
	if got := admin.do("POST", "/api/v1/users", map[string]string{"email": "bad", "display_name": "B"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "email" {
		t.Fatalf("bad email: %d %+v", got, er)
	}
	if got := admin.do("POST", "/api/v1/users", map[string]string{"email": "b@acme.test", "display_name": "B", "role": "root"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "role" {
		t.Fatalf("bad role: %d %+v", got, er)
	}
	var bob userResp
	admin.must(http.StatusCreated, "POST", "/api/v1/users", map[string]string{"email": "Bob@Acme.test", "display_name": "Bob", "role": "pm"}, &bob)
	if bob.Status != "invited" || bob.Role != "pm" || bob.Email != "bob@acme.test" {
		t.Fatalf("invited: %+v", bob)
	}
	if got := admin.do("POST", "/api/v1/users", map[string]string{"email": "bob@acme.test", "display_name": "B"}, &er); got != http.StatusConflict {
		t.Fatalf("duplicate: %d", got)
	}
	first := tokenFrom(t, box.next(t), "/accept-invite")

	// Invited users cannot sign in or reset a password.
	anon := e.client()
	if got := anon.do("POST", "/api/v1/auth/login", map[string]string{"tenant": "acme", "email": "bob@acme.test", "password": "whatever password"}, nil); got != http.StatusUnauthorized {
		t.Fatalf("invited login: %d", got)
	}
	anon.must(http.StatusAccepted, "POST", "/api/v1/auth/password-reset", map[string]string{"tenant": "acme", "email": "bob@acme.test"}, nil)
	box.none(t)

	// Resend replaces the first link.
	admin.must(http.StatusOK, "POST", "/api/v1/users/"+bob.ID+"/resend-invite", map[string]any{}, nil)
	m := box.next(t)
	if m.To != "bob@acme.test" {
		t.Fatalf("resend to %s", m.To)
	}
	tok := tokenFrom(t, m, "/accept-invite")
	if got := anon.do("POST", "/api/v1/auth/invite/inspect", map[string]string{"token": first}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("old link: %d", got)
	}
	var info auth.InviteInfo
	anon.must(http.StatusOK, "POST", "/api/v1/auth/invite/inspect", map[string]string{"token": tok}, &info)
	if info.Email != "bob@acme.test" || info.TenantSlug != "acme" || info.InvitedBy != "Admin" {
		t.Fatalf("inspect: %+v", info)
	}

	bobc := e.client()
	if got := bobc.do("POST", "/api/v1/auth/invite/accept", map[string]string{"token": tok, "password": "short"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "password" {
		t.Fatalf("weak: %d %+v", got, er)
	}
	var me struct{ User auth.User }
	bobc.must(http.StatusOK, "POST", "/api/v1/auth/invite/accept", map[string]string{"token": tok, "password": "bobs long password", "display_name": "Bob B."}, &me)
	if me.User.DisplayName != "Bob B." || me.User.Role != "pm" {
		t.Fatalf("accepted: %+v", me)
	}
	bobc.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, nil) // signed in
	if got := e.client().do("POST", "/api/v1/auth/invite/accept", map[string]string{"token": tok, "password": "another long one"}, nil); got != http.StatusUnprocessableEntity {
		t.Fatalf("reuse: %d", got)
	}
	if got := admin.do("POST", "/api/v1/users/"+bob.ID+"/resend-invite", map[string]any{}, &er); got != http.StatusConflict {
		t.Fatalf("resend after accept: %d", got)
	}

	// Non-admins can list but not invite or change users.
	var list struct{ Items []userResp }
	bobc.must(http.StatusOK, "GET", "/api/v1/users", nil, &list)
	if len(list.Items) != 2 {
		t.Fatalf("list: %+v", list.Items)
	}
	if got := bobc.do("POST", "/api/v1/users", map[string]string{"email": "c@acme.test", "display_name": "C"}, nil); got != http.StatusForbidden {
		t.Fatalf("pm invite: %d", got)
	}
	if got := bobc.do("PATCH", "/api/v1/users/"+bob.ID, map[string]string{"role": "admin"}, nil); got != http.StatusForbidden {
		t.Fatalf("pm self-promote: %d", got)
	}

	// Disabling ends Bob's sessions and blocks sign-in.
	var u userResp
	admin.must(http.StatusOK, "PATCH", "/api/v1/users/"+bob.ID, map[string]string{"status": "disabled"}, &u)
	if got := bobc.do("GET", "/api/v1/auth/me", nil, nil); got != http.StatusUnauthorized {
		t.Fatalf("disabled session: %d", got)
	}
	admin.must(http.StatusOK, "PATCH", "/api/v1/users/"+bob.ID, map[string]string{"status": "active", "role": "viewer"}, &u)
	if u.Status != "active" || u.Role != "viewer" {
		t.Fatalf("re-enabled: %+v", u)
	}
	bobc.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]string{"tenant": "acme", "email": "bob@acme.test", "password": "bobs long password"}, nil)
}

func TestReenableNeverAcceptedUser(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	var u userResp
	admin.must(http.StatusCreated, "POST", "/api/v1/users", map[string]string{"email": "c@acme.test", "display_name": "C"}, &u)
	tok := tokenFrom(t, box.next(t), "/accept-invite")
	admin.must(http.StatusOK, "PATCH", "/api/v1/users/"+u.ID, map[string]string{"status": "disabled"}, &u)
	if got := e.client().do("POST", "/api/v1/auth/invite/accept", map[string]string{"token": tok, "password": "c long password"}, nil); got != http.StatusUnprocessableEntity {
		t.Fatalf("disabled invite still works: %d", got)
	}
	admin.must(http.StatusOK, "PATCH", "/api/v1/users/"+u.ID, map[string]string{"status": "active"}, &u)
	if u.Status != "invited" {
		t.Fatalf("re-enabled never-accepted user: %+v", u)
	}
	admin.must(http.StatusOK, "POST", "/api/v1/users/"+u.ID+"/resend-invite", map[string]any{}, nil)
	tok = tokenFrom(t, box.next(t), "/accept-invite")
	e.client().must(http.StatusOK, "POST", "/api/v1/auth/invite/accept", map[string]string{"token": tok, "password": "c long password"}, nil)
}

func TestLastAdminProtected(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	var me struct{ User auth.User }
	admin.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, &me)

	var er errResp
	for _, patch := range []map[string]string{{"role": "member"}, {"status": "disabled"}} {
		if got := admin.do("PATCH", "/api/v1/users/"+me.User.ID, patch, &er); got != http.StatusConflict || er.Error.Code != "last_admin" {
			t.Fatalf("%v: %d %+v", patch, got, er)
		}
	}
	// With a second active admin the first may step down.
	var ann userResp
	admin.must(http.StatusCreated, "POST", "/api/v1/users", map[string]string{"email": "ann@acme.test", "display_name": "Ann", "role": "admin"}, &ann)
	tok := tokenFrom(t, box.next(t), "/accept-invite")
	// An invited admin does not count until accepted.
	if got := admin.do("PATCH", "/api/v1/users/"+me.User.ID, map[string]string{"role": "member"}, &er); got != http.StatusConflict {
		t.Fatalf("invited admin counted: %d", got)
	}
	e.client().must(http.StatusOK, "POST", "/api/v1/auth/invite/accept", map[string]string{"token": tok, "password": "anns long password"}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/users/"+me.User.ID, map[string]string{"role": "member"}, nil)
	if got := admin.do("POST", "/api/v1/users", map[string]string{"email": "x@acme.test", "display_name": "X"}, nil); got != http.StatusForbidden {
		t.Fatalf("demoted admin still invites: %d", got)
	}
}

func TestUsersTenantIsolation(t *testing.T) {
	e := newEnv(t, withOutbox(make(outbox, 10)))
	acme := e.client()
	acme.signup("acme")
	var bob userResp
	acme.must(http.StatusCreated, "POST", "/api/v1/users", map[string]string{"email": "bob@acme.test", "display_name": "Bob"}, &bob)

	beta := e.client()
	beta.signup("beta")
	var list struct{ Items []userResp }
	beta.must(http.StatusOK, "GET", "/api/v1/users", nil, &list)
	if len(list.Items) != 1 {
		t.Fatalf("beta sees %d users", len(list.Items))
	}
	if got := beta.do("PATCH", "/api/v1/users/"+bob.ID, map[string]string{"role": "admin"}, nil); got != http.StatusNotFound {
		t.Fatalf("cross-tenant patch: %d", got)
	}
	if got := beta.do("POST", "/api/v1/users/"+bob.ID+"/resend-invite", map[string]any{}, nil); got != http.StatusNotFound {
		t.Fatalf("cross-tenant resend: %d", got)
	}
}
