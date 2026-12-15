package httpapi

import (
	"net/http"
	"testing"
)

// Bulk edit (FR-310): one patch for many items, all or nothing; bulk
// delete takes subtrees; access and project scope are checked per item.
func TestBulkEdit(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "APP", "name": "x"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "OPS", "name": "y"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	viewer, viewerID := admin.invitee(box, "v@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+devID, map[string]any{"role": "member"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+viewerID, map[string]any{"role": "viewer"}, nil)

	var epic, a, b, c, other item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "epic", "title": "E"}, &epic)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "story", "title": "A", "parent_id": epic.ID}, &a)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "story", "title": "B", "parent_id": epic.ID}, &b)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "task", "title": "C"}, &c)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/OPS/work-items", map[string]any{"type": "task", "title": "O"}, &other)

	// Patch: status, priority and assignee on three items (keys or ids).
	var res struct{ Updated, Deleted int }
	dev.must(http.StatusOK, "POST", "/api/v1/projects/APP/work-items/bulk", map[string]any{"ids": []string{a.Key, b.ID, c.Key, a.ID},
		"patch": map[string]any{"status": "in_progress", "priority": 1, "assignee_id": devID}}, &res)
	if res.Updated != 3 {
		t.Fatalf("updated: %+v", res)
	}
	var got struct {
		Status     string  `json:"status"`
		Priority   int     `json:"priority"`
		AssigneeID *string `json:"assignee_id"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/work-items/"+b.Key, nil, &got)
	if got.Status != "in_progress" || got.Priority != 1 || got.AssigneeID == nil || *got.AssigneeID != devID {
		t.Fatalf("b after bulk: %+v", got)
	}

	// All or nothing: an item of another project fails the whole batch.
	var er errResp
	if code := dev.do("POST", "/api/v1/projects/APP/work-items/bulk", map[string]any{"ids": []string{a.Key, other.Key}, "patch": map[string]any{"priority": 5}}, &er); code != http.StatusUnprocessableEntity || er.Error.Field != "ids" {
		t.Fatalf("foreign item: %d %+v", code, er)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/work-items/"+a.Key, nil, &got)
	if got.Priority != 1 {
		t.Fatalf("partial write: %+v", got)
	}
	// A bad value in the patch also writes nothing.
	if code := dev.do("POST", "/api/v1/projects/APP/work-items/bulk", map[string]any{"ids": []string{a.Key}, "patch": map[string]any{"priority": 9}}, &er); code != http.StatusUnprocessableEntity {
		t.Fatalf("bad patch: %d", code)
	}
	for _, body := range []map[string]any{
		{"ids": []string{a.Key}},
		{"ids": []string{a.Key}, "patch": map[string]any{}},
		{"ids": []string{a.Key}, "patch": map[string]any{"title": "x"}},
		{"ids": []string{}, "delete": true},
		{"ids": []string{a.Key}, "patch": map[string]any{"priority": 2}, "delete": true},
	} {
		if code := dev.do("POST", "/api/v1/projects/APP/work-items/bulk", body, &er); code != http.StatusUnprocessableEntity {
			t.Fatalf("%v: %d", body, code)
		}
	}
	if code := viewer.do("POST", "/api/v1/projects/APP/work-items/bulk", map[string]any{"ids": []string{a.Key}, "patch": map[string]any{"priority": 2}}, nil); code != http.StatusForbidden {
		t.Fatalf("viewer bulk: %d", code)
	}

	// Delete: the epic (with A and B) and A again; C stays.
	dev.must(http.StatusOK, "POST", "/api/v1/projects/APP/work-items/bulk", map[string]any{"ids": []string{a.Key, epic.Key}, "delete": true}, &res)
	if res.Deleted != 1 {
		t.Fatalf("deleted: %+v", res)
	}
	var list struct{ Items []item }
	admin.must(http.StatusOK, "GET", "/api/v1/projects/APP/work-items", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Key != c.Key {
		t.Fatalf("after delete: %+v", list.Items)
	}
}
