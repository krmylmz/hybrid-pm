package httpapi

import (
	"net/http"
	"testing"
)

type sprintResp struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	State           string   `json:"state"`
	Items           int      `json:"items"`
	Points          float64  `json:"points"`
	DonePoints      float64  `json:"done_points"`
	CommittedPoints *float64 `json:"committed_points"`
	CompletedPoints *float64 `json:"completed_points"`
}

type backlogEntry struct {
	ID       string  `json:"id"`
	Key      string  `json:"key"`
	EpicKey  *string `json:"epic_key"`
	Assignee *string `json:"assignee"`
	SprintID *string `json:"sprint_id"`
}

type backlogResp struct {
	Sprints []struct {
		sprintResp
		Entries []backlogEntry `json:"entries"`
	} `json:"sprints"`
	Backlog []backlogEntry `json:"backlog"`
}

func keys(es []backlogEntry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, e.Key)
	}
	return out
}

// Backlog and sprints (FR-407, FR-408): ordering, planning, start, close.
func TestSprints(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "APP", "name": "x", "methodology": "agile"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+devID, map[string]any{"role": "member"}, nil)

	mk := func(body map[string]any) item {
		var it item
		admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", body, &it)
		return it
	}
	epic := mk(map[string]any{"type": "epic", "title": "Checkout"})
	s1 := mk(map[string]any{"type": "story", "title": "Cart", "parent_id": epic.ID, "story_points": 5, "assignee_id": devID})
	s2 := mk(map[string]any{"type": "story", "title": "Pay", "parent_id": epic.ID, "story_points": 3})
	bug := mk(map[string]any{"type": "bug", "title": "Crash", "story_points": 1})
	sub := mk(map[string]any{"type": "subtask", "title": "UI", "parent_id": s1.ID})
	var er errResp
	if got := admin.do("POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "task", "title": "x", "assignee_id": "00000000-0000-0000-0000-000000000000"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "assignee_id" {
		t.Fatalf("unknown assignee: %d %+v", got, er)
	}

	var b backlogResp
	admin.must(http.StatusOK, "GET", "/api/v1/projects/APP/backlog", nil, &b)
	if got := keys(b.Backlog); len(got) != 3 || got[0] != s1.Key || *b.Backlog[0].EpicKey != epic.Key || b.Backlog[0].Assignee == nil {
		t.Fatalf("backlog: %+v", b.Backlog)
	}
	// A member orders the backlog: the bug first.
	dev.must(http.StatusOK, "POST", "/api/v1/projects/APP/backlog/move", map[string]any{"ids": []string{bug.ID}, "before": s1.ID}, &b)
	if got := keys(b.Backlog); got[0] != bug.Key || got[1] != s1.Key {
		t.Fatalf("ordered: %v", got)
	}

	// Sprints are the managers' job.
	if got := dev.do("POST", "/api/v1/projects/APP/sprints", map[string]any{"name": "S1", "start_date": "2027-01-04", "end_date": "2027-01-15"}, nil); got != http.StatusForbidden {
		t.Fatalf("member creates sprint: %d", got)
	}
	var sp1, sp2 sprintResp
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/sprints", map[string]any{"name": "S1", "start_date": "2027-01-04", "end_date": "2027-01-15", "capacity_points": 10}, &sp1)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/sprints", map[string]any{"name": "S2", "start_date": "2027-01-18", "end_date": "2027-01-29"}, &sp2)
	if got := admin.do("POST", "/api/v1/projects/APP/sprints", map[string]any{"name": "S3", "start_date": "2027-01-18", "end_date": "2027-01-01"}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("end before start: %d", got)
	}

	// Plan the two stories into S1; the subtask follows its story.
	dev.must(http.StatusOK, "POST", "/api/v1/projects/APP/backlog/move", map[string]any{"ids": []string{s1.ID, s2.ID}, "sprint_id": sp1.ID}, &b)
	if len(b.Sprints) != 2 || keys(b.Sprints[0].Entries)[0] != s1.Key || b.Sprints[0].Points != 8 || len(b.Backlog) != 1 {
		t.Fatalf("planned: %+v", b)
	}
	var w struct {
		SprintID *string `json:"sprint_id"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/work-items/"+sub.Key, nil, &w)
	if w.SprintID == nil || *w.SprintID != sp1.ID {
		t.Fatalf("subtask sprint: %+v", w)
	}

	admin.must(http.StatusOK, "POST", "/api/v1/sprints/"+sp1.ID+"/start", nil, &sp1)
	if sp1.State != "active" || *sp1.CommittedPoints != 8 {
		t.Fatalf("started: %+v", sp1)
	}
	if got := admin.do("POST", "/api/v1/sprints/"+sp2.ID+"/start", nil, &er); got != http.StatusConflict || er.Error.Code != "sprint_active" {
		t.Fatalf("second active: %d %+v", got, er)
	}
	if got := admin.do("DELETE", "/api/v1/sprints/"+sp1.ID, nil, &er); got != http.StatusConflict {
		t.Fatalf("delete active: %d", got)
	}

	// Finish the cart story, close: the pay story moves to S2.
	dev.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+s1.Key, map[string]any{"status": "done"}, nil)
	dev.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+sub.Key, map[string]any{"status": "done"}, nil)
	var closed struct {
		Sprint sprintResp `json:"sprint"`
		Moved  int        `json:"moved"`
	}
	if got := admin.do("POST", "/api/v1/sprints/"+sp1.ID+"/close", map[string]any{"move_to": sp1.ID}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("move to itself: %d", got)
	}
	admin.must(http.StatusOK, "POST", "/api/v1/sprints/"+sp1.ID+"/close", map[string]any{"move_to": sp2.ID}, &closed)
	if closed.Moved != 1 || closed.Sprint.State != "closed" || *closed.Sprint.CompletedPoints != 5 || *closed.Sprint.CommittedPoints != 8 {
		t.Fatalf("closed: %+v", closed)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/APP/backlog", nil, &b)
	if len(b.Sprints) != 1 || b.Sprints[0].ID != sp2.ID || keys(b.Sprints[0].Entries)[0] != s2.Key {
		t.Fatalf("after close: %+v", b)
	}
	if got := dev.do("PATCH", "/api/v1/work-items/"+bug.Key, map[string]any{"sprint_id": sp1.ID}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("plan into closed sprint: %d", got)
	}
	if got := admin.do("PATCH", "/api/v1/sprints/"+sp1.ID, map[string]any{"name": "x"}, &er); got != http.StatusConflict {
		t.Fatalf("change closed sprint: %d", got)
	}

	// Deleting a planned sprint returns its items to the backlog.
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/sprints/"+sp2.ID, nil, nil)
	admin.must(http.StatusOK, "GET", "/api/v1/projects/APP/backlog", nil, &b)
	if len(b.Sprints) != 0 || len(b.Backlog) != 2 {
		t.Fatalf("after delete: %+v", b)
	}
	var list struct{ Items []sprintResp }
	dev.must(http.StatusOK, "GET", "/api/v1/projects/APP/sprints", nil, &list)
	if len(list.Items) != 1 || list.Items[0].State != "closed" || list.Items[0].Items != 2 {
		t.Fatalf("sprints: %+v", list.Items)
	}
}
