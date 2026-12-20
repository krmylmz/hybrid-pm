package httpapi

import (
	"net/http"
	"testing"
)

type roleResp struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	Users       int      `json:"users"`
}

// TestCustomRoles: preset roles, a new role's permissions apply at once,
// rename, delete with move, and the organization never loses its last
// user and role administrator (ADR 0046).
func TestCustomRoles(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")

	var roles struct{ Items []roleResp }
	admin.must(http.StatusOK, "GET", "/api/v1/roles", nil, &roles)
	if len(roles.Items) != 6 {
		t.Fatalf("presets: %+v", roles.Items)
	}

	// A read-only reporting role: reports screen only.
	var rep roleResp
	admin.must(http.StatusCreated, "POST", "/api/v1/roles", map[string]any{
		"name": "Raporlayıcı Ş", "permissions": []string{"screen.reports", "users.view"},
	}, &rep)
	if rep.Key != "raporlayici-s" {
		t.Fatalf("key = %q", rep.Key)
	}
	var er errResp
	if got := admin.do("POST", "/api/v1/roles", map[string]any{"name": "raporlayıcı ş"}, &er); got != http.StatusConflict {
		t.Fatalf("duplicate name: %d", got)
	}
	if got := admin.do("POST", "/api/v1/roles", map[string]any{"name": "x", "permissions": []string{"root"}}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "permissions" {
		t.Fatalf("unknown perm: %d %+v", got, er)
	}

	rc, rcID := admin.invitee(box, "r@acme.test", rep.Key)
	var me struct {
		User struct {
			RoleName    string   `json:"role_name"`
			Permissions []string `json:"permissions"`
		}
	}
	rc.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, &me)
	if me.User.RoleName != "Raporlayıcı Ş" || len(me.User.Permissions) != 2 {
		t.Fatalf("me: %+v", me.User)
	}
	rc.must(http.StatusOK, "GET", "/api/v1/reports/projects", nil, nil)
	if got := rc.do("GET", "/api/v1/my-work", nil, nil); got != http.StatusForbidden {
		t.Fatalf("my-work without screen: %d", got)
	}
	if got := rc.do("POST", "/api/v1/projects", map[string]any{"key": "RPT", "name": "x"}, nil); got != http.StatusForbidden {
		t.Fatalf("read-only write: %d", got)
	}
	if got := rc.do("POST", "/api/v1/roles", map[string]any{"name": "y"}, nil); got != http.StatusForbidden {
		t.Fatalf("non-admin creates role: %d", got)
	}

	// Granting more takes effect on the next request; renaming keeps the key.
	admin.must(http.StatusOK, "PATCH", "/api/v1/roles/"+rep.Key, map[string]any{
		"name": "Analist", "permissions": []string{"screen.reports", "users.view", "screen.my_work", "data.write", "project.create"},
	}, nil)
	rc.must(http.StatusOK, "GET", "/api/v1/my-work", nil, nil)
	rc.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "RPT", "name": "x"}, nil)

	// Delete: refused while held, then users move to the chosen role.
	if got := admin.do("DELETE", "/api/v1/roles/"+rep.Key, nil, &er); got != http.StatusConflict || er.Error.Code != "role_in_use" {
		t.Fatalf("delete held role: %d %+v", got, er)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/roles/"+rep.Key+"?move_to=viewer", nil, nil)
	var users struct{ Items []userResp }
	admin.must(http.StatusOK, "GET", "/api/v1/users", nil, &users)
	for _, u := range users.Items {
		if u.ID == rcID && u.Role != "viewer" {
			t.Fatalf("moved role = %q", u.Role)
		}
	}

	// Lock-out guard: the only admin's role cannot lose users/roles management,
	// nor be deleted into a role without it.
	if got := admin.do("PATCH", "/api/v1/roles/admin", map[string]any{"permissions": []string{"users.manage"}}, &er); got != http.StatusConflict || er.Error.Code != "last_admin" {
		t.Fatalf("strip admin: %d %+v", got, er)
	}
	if got := admin.do("DELETE", "/api/v1/roles/admin?move_to=pmo", nil, &er); got != http.StatusConflict || er.Error.Code != "last_admin" {
		t.Fatalf("delete admin role: %d %+v", got, er)
	}
	// Any other preset can go.
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/roles/guest", nil, nil)
}

// TestAdminPasswordAndBlocks: an admin gives an invited user a username and
// password, resets it, blocks and unblocks the user, and blocks a member
// in one project only (ADR 0047).
func TestAdminPasswordAndBlocks(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")

	var u struct {
		userResp
		Username           *string `json:"username"`
		MustChangePassword bool    `json:"must_change_password"`
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/users", map[string]string{"email": "nomail@acme.test", "display_name": "No Mail", "role": "member"}, &u)
	invite := tokenFrom(t, box.next(t), "/accept-invite")

	var er errResp
	if got := admin.do("POST", "/api/v1/users/"+u.ID+"/password", map[string]any{"password": "short"}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("weak password: %d", got)
	}
	admin.must(http.StatusOK, "POST", "/api/v1/users/"+u.ID+"/password", map[string]any{"password": "first given password", "username": "Ali.Veli"}, &u)
	if u.Status != "active" || u.Username == nil || *u.Username != "ali.veli" || !u.MustChangePassword {
		t.Fatalf("after set: %+v", u)
	}
	// The e-mailed invitation no longer works; the username signs in.
	anon := e.client()
	if got := anon.do("POST", "/api/v1/auth/invite/accept", map[string]string{"token": invite, "password": "a long enough password"}, nil); got == http.StatusOK {
		t.Fatal("old invite still works")
	}
	user := e.client()
	user.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]string{"tenant": "acme", "email": "ali.veli", "password": "first given password"}, nil)
	var me struct {
		User struct {
			MustChangePassword bool `json:"must_change_password"`
		}
	}
	user.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, &me)
	if !me.User.MustChangePassword {
		t.Fatal("must change not set")
	}
	user.must(http.StatusNoContent, "POST", "/api/v1/auth/password", map[string]string{"current_password": "first given password", "new_password": "my own new password"}, nil)
	user.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, &me)
	if me.User.MustChangePassword {
		t.Fatal("must change still set")
	}

	// Reset by the admin ends the user's sessions.
	admin.must(http.StatusOK, "POST", "/api/v1/users/"+u.ID+"/password", map[string]any{"password": "reset by the admin"}, nil)
	if got := user.do("GET", "/api/v1/auth/me", nil, nil); got != http.StatusUnauthorized {
		t.Fatalf("session after reset: %d", got)
	}
	user.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]string{"tenant": "acme", "email": "nomail@acme.test", "password": "reset by the admin"}, nil)

	// Block with a reason, then unblock.
	admin.must(http.StatusOK, "PATCH", "/api/v1/users/"+u.ID, map[string]any{"status": "disabled", "blocked_reason": "left the team"}, nil)
	if got := user.do("GET", "/api/v1/auth/me", nil, nil); got != http.StatusUnauthorized {
		t.Fatalf("blocked session: %d", got)
	}
	var blocked struct {
		Status        string  `json:"status"`
		BlockedReason *string `json:"blocked_reason"`
	}
	admin.must(http.StatusOK, "PATCH", "/api/v1/users/"+u.ID, map[string]any{"status": "active"}, &blocked)
	if blocked.Status != "active" || blocked.BlockedReason != nil {
		t.Fatalf("unblocked: %+v", blocked)
	}
	user.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]string{"tenant": "acme", "email": "ali.veli", "password": "reset by the admin"}, nil)

	// Project block: the member loses PRJ but keeps OTH.
	for _, k := range []string{"PRJ", "OTH"} {
		admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": k, "name": k}, nil)
		admin.must(http.StatusOK, "PUT", "/api/v1/projects/"+k+"/members/"+u.ID, map[string]string{"role": "member"}, nil)
	}
	user.must(http.StatusOK, "GET", "/api/v1/projects/PRJ", nil, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/PRJ/blocks/"+u.ID, map[string]any{"reason": "audit"}, nil)
	if got := user.do("GET", "/api/v1/projects/PRJ", nil, nil); got != http.StatusNotFound {
		t.Fatalf("blocked project: %d", got)
	}
	var list struct{ Items []projResp }
	user.must(http.StatusOK, "GET", "/api/v1/projects", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Key != "OTH" {
		t.Fatalf("projects while blocked: %+v", list)
	}
	var members struct {
		Items []struct {
			UserID  string `json:"user_id"`
			Blocked bool   `json:"blocked"`
			Access  string `json:"access"`
		}
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/PRJ/members", nil, &members)
	for _, m := range members.Items {
		if m.UserID == u.ID && (!m.Blocked || m.Access != "none") {
			t.Fatalf("member row: %+v", m)
		}
	}
	if got := admin.do("PUT", "/api/v1/projects/PRJ/blocks/"+u.ID, map[string]any{}, nil); got != http.StatusOK {
		t.Fatalf("re-block: %d", got)
	}
	var me2 struct{ User struct{ ID string } }
	admin.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, &me2)
	if got := admin.do("PUT", "/api/v1/projects/PRJ/blocks/"+me2.User.ID, map[string]any{}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("self block: %d", got)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/projects/PRJ/blocks/"+u.ID, nil, nil)
	user.must(http.StatusOK, "GET", "/api/v1/projects/PRJ", nil, nil)
}
