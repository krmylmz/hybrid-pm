package httpapi

import (
	"net/http"
	"testing"
)

type myWorkResp struct {
	Today   string         `json:"today"`
	WeekEnd string         `json:"week_end"`
	Counts  map[string]int `json:"counts"`
	Planned float64        `json:"planned_hours"`
	Spent   float64        `json:"spent_hours"`
	Remain  float64        `json:"remaining_hours"`
	Items   []struct {
		Key                string   `json:"key"`
		DueBucket          string   `json:"due_bucket"`
		Due                *string  `json:"due"`
		AssignedToMe       bool     `json:"assigned_to_me"`
		MyPlannedHours     *float64 `json:"my_planned_hours"`
		MySpentHours       float64  `json:"my_spent_hours"`
		MySpentToday       float64  `json:"my_spent_today"`
		SpentHours         float64  `json:"spent_hours"`
		RemainingHours     *float64 `json:"remaining_hours"`
		RemainingEstimated bool     `json:"remaining_estimated"`
		Done               bool     `json:"done"`
		CanWrite           bool     `json:"can_write"`
	} `json:"items"`
}

// My work (FR-502): assigned and resource-assigned items, due buckets,
// effort figures, done filter and project access.
func TestMyWork(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "OTH", "name": "y", "start_date": "2027-01-04"}, nil)
	mk := func(proj, title string, extra map[string]any) item {
		body := map[string]any{"type": "task", "title": title, "duration_days": 2}
		for k, v := range extra {
			body[k] = v
		}
		var it item
		admin.must(http.StatusCreated, "POST", "/api/v1/projects/"+proj+"/work-items", body, &it)
		return it
	}
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)

	// Today is Wednesday 2027-01-06; the week ends Sunday 2027-01-10.
	late := mk("HPM", "Late", map[string]any{"deadline": "2027-01-05", "assignee_id": devID, "estimate_hours": 10})
	now := mk("HPM", "Now", map[string]any{"deadline": "2027-01-06", "assignee_id": devID, "remaining_hours": 3})
	week := mk("HPM", "Week", map[string]any{"deadline": "2027-01-09"})
	later := mk("HPM", "Later", map[string]any{"deadline": "2027-02-01", "assignee_id": devID})
	done := mk("HPM", "Done", map[string]any{"assignee_id": devID, "status": "done"})
	mk("HPM", "Someone else", map[string]any{"deadline": "2027-01-06"})
	hidden := mk("OTH", "Not a member", map[string]any{"assignee_id": devID})

	// A resource assignment counts too.
	var res struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"user_id": devID, "display_name": "Dev"}, &res)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+week.Key+"/assignments/"+res.ID, map[string]any{"planned_hours": 16}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": late.Key, "date": "2027-01-06", "hours": 4}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": late.Key, "date": "2027-01-05", "hours": 2}, nil)

	var mw myWorkResp
	dev.must(http.StatusOK, "GET", "/api/v1/my-work?today=2027-01-06", nil, &mw)
	if mw.WeekEnd != "2027-01-10" {
		t.Fatalf("week end: %+v", mw)
	}
	var keys []string
	for _, it := range mw.Items {
		keys = append(keys, it.Key+":"+it.DueBucket)
	}
	want := []string{late.Key + ":overdue", now.Key + ":today", week.Key + ":this_week", later.Key + ":later"}
	if len(keys) != len(want) {
		t.Fatalf("items: %v, want %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("items: %v, want %v", keys, want)
		}
	}
	l := mw.Items[0]
	if !l.AssignedToMe || l.MySpentHours != 6 || l.MySpentToday != 4 || l.SpentHours != 6 || !l.RemainingEstimated || *l.RemainingHours != 4 || !l.CanWrite {
		t.Fatalf("late: %+v", l)
	}
	if n := mw.Items[1]; n.RemainingEstimated || *n.RemainingHours != 3 {
		t.Fatalf("now: %+v", n)
	}
	if w := mw.Items[2]; w.AssignedToMe || w.MyPlannedHours == nil || *w.MyPlannedHours != 16 {
		t.Fatalf("week: %+v", w)
	}
	if mw.Counts["overdue"] != 1 || mw.Counts["today"] != 1 || mw.Planned != 16 || mw.Spent != 6 || mw.Remain != 7 {
		t.Fatalf("totals: %+v", mw)
	}

	// Done items on request; still nothing from projects the caller cannot see.
	dev.must(http.StatusOK, "GET", "/api/v1/my-work?today=2027-01-06&done=true", nil, &mw)
	found := map[string]bool{}
	for _, it := range mw.Items {
		found[it.Key] = it.Done
	}
	if d, ok := found[done.Key]; !ok || !d || len(mw.Items) != 5 {
		t.Fatalf("with done: %+v", mw.Items)
	}
	if _, ok := found[hidden.Key]; ok {
		t.Fatal("item of a project the caller is not a member of")
	}

	// Admin has no own work here; bad day is rejected.
	admin.must(http.StatusOK, "GET", "/api/v1/my-work", nil, &mw)
	if len(mw.Items) != 0 {
		t.Fatalf("admin: %+v", mw.Items)
	}
	admin.must(http.StatusUnprocessableEntity, "GET", "/api/v1/my-work?today=06.01.2027", nil, nil)
}
