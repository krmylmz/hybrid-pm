package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

// invitee invites a user with a system role, accepts the invite in a fresh
// client and returns that signed-in client and the user's id.
func (c *client) invitee(box outbox, email, role string) (*client, string) {
	c.e.t.Helper()
	var u userResp
	c.must(http.StatusCreated, "POST", "/api/v1/users", map[string]string{"email": email, "display_name": email, "role": role}, &u)
	tok := tokenFrom(c.e.t, box.next(c.e.t), "/accept-invite")
	nc := c.e.client()
	nc.must(http.StatusOK, "POST", "/api/v1/auth/invite/accept", map[string]string{"token": tok, "password": "a long enough password"}, nil)
	return nc, u.ID
}

type memberResp struct {
	UserID string `json:"user_id"`
	Role   string `json:"role"`
	Access string `json:"access"`
}

type projResp struct {
	Key    string `json:"key"`
	Access string `json:"access"`
}

func TestProjectRoles(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	var me struct{ User struct{ ID string } }
	admin.must(http.StatusOK, "GET", "/api/v1/auth/me", nil, &me)

	pm, pmID := admin.invitee(box, "pm@acme.test", "pm")
	dev, devID := admin.invitee(box, "dev@acme.test", "member")
	look, lookID := admin.invitee(box, "look@acme.test", "viewer")
	pmo, _ := admin.invitee(box, "pmo@acme.test", "pmo")

	// Only admin, pmo and pm may create projects; the creator manages it.
	var er errResp
	if got := dev.do("POST", "/api/v1/projects", map[string]any{"key": "DEV", "name": "x"}, &er); got != http.StatusForbidden {
		t.Fatalf("member creates project: %d", got)
	}
	var p projResp
	pm.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "Hybrid PM", "start_date": "2027-01-04"}, &p)
	if p.Access != "manage" {
		t.Fatalf("creator access: %+v", p)
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "OTH", "name": "Other"}, nil)

	// Non-members see nothing: list is empty and the project answers 404.
	var list struct{ Items []projResp }
	dev.must(http.StatusOK, "GET", "/api/v1/projects", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("non-member lists %+v", list.Items)
	}
	for _, path := range []string{"/api/v1/projects/HPM", "/api/v1/projects/HPM/work-items", "/api/v1/projects/HPM/members", "/api/v1/projects/HPM/schedule"} {
		if got := dev.do("GET", path, nil, nil); got != http.StatusNotFound {
			t.Errorf("non-member GET %s: %d", path, got)
		}
	}
	// pm does not see OTH; admin and pmo see both.
	pm.must(http.StatusOK, "GET", "/api/v1/projects", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Key != "HPM" {
		t.Fatalf("pm lists %+v", list.Items)
	}
	pmo.must(http.StatusOK, "GET", "/api/v1/projects", nil, &list)
	if len(list.Items) != 2 || list.Items[0].Access != "manage" {
		t.Fatalf("pmo lists %+v", list.Items)
	}

	var task item
	pm.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "Build"}, &task)
	if got := dev.do("PATCH", "/api/v1/work-items/"+task.Key, map[string]any{"title": "x"}, nil); got != http.StatusNotFound {
		t.Fatalf("non-member edits item: %d", got)
	}

	// Members: only managers change them; bad role is 422; unknown user 404.
	if got := pm.do("PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "owner"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "role" {
		t.Fatalf("bad role: %d %+v", got, er)
	}
	if got := pm.do("PUT", "/api/v1/projects/HPM/members/00000000-0000-0000-0000-000000000000", map[string]any{"role": "member"}, nil); got != http.StatusNotFound {
		t.Fatalf("unknown user: %d", got)
	}
	var m memberResp
	pm.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, &m)
	if m.Role != "member" || m.Access != "write" {
		t.Fatalf("set member: %+v", m)
	}
	// A system viewer made project pm still only reads.
	pm.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+lookID, map[string]any{"role": "pm"}, &m)
	if m.Access != "read" {
		t.Fatalf("viewer as pm: %+v", m)
	}

	// Project member: edits items and links, but not the project, members or saved schedule.
	dev.must(http.StatusOK, "GET", "/api/v1/projects/HPM", nil, &p)
	if p.Access != "write" {
		t.Fatalf("member access: %+v", p)
	}
	var t2 item
	dev.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+task.Key, map[string]any{"duration_days": 3}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "Test"}, &t2)
	var dep struct{ ID string }
	dev.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/dependencies", map[string]any{"predecessor": task.Key, "successor": t2.Key}, &dep)
	dev.must(http.StatusOK, "GET", "/api/v1/projects/HPM/schedule", nil, nil)
	for _, c := range []struct{ method, path string }{
		{"PATCH", "/api/v1/projects/HPM"},
		{"POST", "/api/v1/projects/HPM/archive"},
		{"POST", "/api/v1/projects/HPM/schedule"},
		{"PUT", "/api/v1/projects/HPM/members/" + devID},
		{"DELETE", "/api/v1/projects/HPM/members/" + lookID},
	} {
		body := map[string]any{}
		if c.method == "PUT" {
			body["role"] = "pm"
		}
		if got := dev.do(c.method, c.path, body, &er); got != http.StatusForbidden {
			t.Errorf("member %s %s: %d", c.method, c.path, got)
		}
	}

	// Project viewer: reads, cannot write.
	pm.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "viewer"}, nil)
	dev.must(http.StatusOK, "GET", "/api/v1/projects/HPM/dependencies", nil, nil)
	dev.must(http.StatusOK, "GET", "/api/v1/projects/HPM/members", nil, nil)
	if got := dev.do("PATCH", "/api/v1/work-items/"+task.Key, map[string]any{"title": "x"}, &er); got != http.StatusForbidden {
		t.Fatalf("viewer edits item: %d", got)
	}
	if got := dev.do("DELETE", "/api/v1/dependencies/"+dep.ID, nil, nil); got != http.StatusForbidden {
		t.Fatalf("viewer deletes link: %d", got)
	}
	if got := look.do("POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "x"}, nil); got != http.StatusForbidden {
		t.Fatalf("system viewer writes: %d", got)
	}

	// The project manager saves the schedule; the last active manager stays.
	pm.must(http.StatusOK, "POST", "/api/v1/projects/HPM/schedule", map[string]any{}, nil)
	if got := pm.do("DELETE", "/api/v1/projects/HPM/members/"+pmID, nil, &er); got != http.StatusConflict || er.Error.Code != "last_project_manager" {
		t.Fatalf("remove last pm: %d %+v", got, er)
	}
	if got := pm.do("PUT", "/api/v1/projects/HPM/members/"+pmID, map[string]any{"role": "member"}, &er); got != http.StatusConflict {
		t.Fatalf("demote last pm: %d", got)
	}
	// Admin can manage without being a member, and hand the project over.
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "pm"}, nil)
	pm.must(http.StatusNoContent, "DELETE", "/api/v1/projects/HPM/members/"+pmID, nil, nil)
	if got := pm.do("GET", "/api/v1/projects/HPM", nil, nil); got != http.StatusNotFound {
		t.Fatalf("removed pm still sees project: %d", got)
	}

	// Setting the owner makes them a manager again.
	admin.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM", map[string]any{"owner_id": pmID}, nil)
	var members struct{ Items []memberResp }
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/members", nil, &members)
	roles := map[string]string{}
	for _, mm := range members.Items {
		roles[mm.UserID] = mm.Role
	}
	if roles[pmID] != "pm" || roles[devID] != "pm" || roles[lookID] != "pm" || roles[me.User.ID] != "" {
		t.Fatalf("members after owner change: %+v", members.Items)
	}
	raw, _ := json.Marshal(members.Items)
	if members.Items[0].Role != "pm" {
		t.Fatalf("order: %s", raw)
	}
}
