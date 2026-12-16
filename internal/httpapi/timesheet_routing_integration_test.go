package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

// Pilot feedback on the timesheet: items are picked by search instead of a
// typed key, the sheet says who approves each project, and approvers (then
// the owner) get notifications.
func TestTimesheetPickerAndApprovers(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "Hybrid", "start_date": "2027-01-04"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "OPS", "name": "Operations"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "SEC", "name": "Secret"}, nil)
	var a, b item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "Login page"}, &a)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/OPS/work-items", map[string]any{"type": "task", "title": "Server patching"}, &b)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/SEC/work-items", map[string]any{"type": "task", "title": "Login audit"}, nil)

	dev, devID := admin.invitee(box, "d@acme.test", "member")
	pm, pmID := admin.invitee(box, "p@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+pmID, map[string]any{"role": "pm"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/OPS/members/"+devID, map[string]any{"role": "member"}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+a.Key, map[string]any{"assignee_id": devID}, nil)

	type found struct {
		Items []struct {
			Key        string `json:"key"`
			ProjectKey string `json:"project_key"`
			Mine       bool   `json:"mine"`
		} `json:"items"`
	}
	var f found
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet/items?q=login", nil, &f)
	if len(f.Items) != 1 || f.Items[0].Key != a.Key || !f.Items[0].Mine {
		t.Fatalf("search 'login' (SEC is not the dev's): %+v", f)
	}
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet/items?q=operat", nil, &f)
	if len(f.Items) != 1 || f.Items[0].Key != b.Key {
		t.Fatalf("search by project name: %+v", f)
	}
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet/items?q="+strings.ToLower(b.Key), nil, &f)
	if len(f.Items) != 1 || f.Items[0].Key != b.Key {
		t.Fatalf("search by key: %+v", f)
	}
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet/items?q=%25", nil, &f)
	if len(f.Items) != 0 {
		t.Fatalf("wildcards are literal: %+v", f)
	}
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet/items", nil, &f)
	if len(f.Items) != 2 || f.Items[0].Key != a.Key {
		t.Fatalf("no query, own item first: %+v", f)
	}

	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2027-01-05", "hours": 6}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": b.ID, "date": "2027-01-06", "hours": 2}, nil)
	type approvers struct {
		ProjectKey string   `json:"project_key"`
		Names      []string `json:"names"`
		Fallback   bool     `json:"fallback"`
	}
	var sheet struct {
		Approvers []approvers `json:"approvers"`
	}
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet?week=2027-01-05", nil, &sheet)
	if len(sheet.Approvers) != 2 || sheet.Approvers[0].ProjectKey != "HPM" || len(sheet.Approvers[0].Names) != 2 {
		t.Fatalf("approvers on the sheet (HPM: admin creator + pm): %+v", sheet.Approvers)
	}
	var sub struct {
		Submitted int         `json:"submitted"`
		Approvers []approvers `json:"approvers"`
	}
	dev.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2027-01-05"}, &sub)
	if sub.Submitted != 2 || len(sub.Approvers) != 2 {
		t.Fatalf("submit: %+v", sub)
	}

	type notes struct {
		Items []struct {
			Kind  string  `json:"kind"`
			Title string  `json:"title"`
			Body  *string `json:"body"`
		} `json:"items"`
	}
	var pn notes
	pm.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &pn)
	if len(pn.Items) != 1 || pn.Items[0].Kind != "time_submitted" || !strings.Contains(pn.Items[0].Title, "HPM") || pn.Items[0].Body == nil || *pn.Items[0].Body != "1 × 6 h" {
		t.Fatalf("pm notification: %+v", pn)
	}
	var an notes
	admin.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &an)
	if len(an.Items) != 2 {
		t.Fatalf("admin (pm of both as creator) gets both projects: %+v", an)
	}

	var pending struct {
		Items []struct{ ID string } `json:"items"`
	}
	pm.must(http.StatusOK, "GET", "/api/v1/time-approvals", nil, &pending)
	if len(pending.Items) != 1 {
		t.Fatalf("pm pending: %+v", pending)
	}
	pm.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"ids": []string{pending.Items[0].ID}, "action": "approve"}, nil)
	var dn notes
	dev.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &dn)
	if len(dn.Items) != 2 || dn.Items[0].Kind != "time_approved" || dn.Items[0].Title != "HPM" {
		t.Fatalf("owner told of approval: %+v", dn)
	}
}
