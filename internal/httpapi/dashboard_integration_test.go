package httpapi

import (
	"net/http"
	"testing"
)

type dashResp struct {
	Progress struct {
		Items        int      `json:"items"`
		Todo         int      `json:"todo"`
		InProgress   int      `json:"in_progress"`
		Done         int      `json:"done"`
		DonePct      *float64 `json:"done_pct"`
		DoneHoursPct *float64 `json:"done_hours_pct"`
		LoggedHours  float64  `json:"logged_hours"`
	} `json:"progress"`
	Milestones []struct {
		Key      string `json:"key"`
		DaysLate int    `json:"days_late"`
		Done     bool   `json:"done"`
	} `json:"milestones"`
	Late []struct {
		Key      string `json:"key"`
		DaysLate int    `json:"days_late"`
	} `json:"late"`
	LateCount int `json:"late_count"`
	AtRisk    int `json:"at_risk_count"`
	DueSoon   []struct {
		Key string `json:"key"`
	} `json:"due_soon"`
	Budget *struct {
		Budget float64 `json:"budget"`
	} `json:"budget"`
	Sprint *struct {
		Name        string  `json:"name"`
		ScopePoints float64 `json:"scope_points"`
		DonePoints  float64 `json:"done_points"`
	} `json:"sprint"`
}

// Project dashboard (FR-801): progress over leaves, late and at-risk items,
// milestones, budget and the active sprint.
func TestProjectDashboard(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	var phase, a, b, c, ms item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "phase", "title": "P"}, &phase)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A", "parent_id": phase.ID, "estimate_hours": 10, "status": "done", "story_points": 3}, &a)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "B", "parent_id": phase.ID, "estimate_hours": 30, "status": "in_progress", "deadline": "2027-01-05", "story_points": 5}, &b)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "C", "parent_id": phase.ID, "deadline": "2027-01-15"}, &c)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "milestone", "title": "M", "deadline": "2027-01-08"}, &ms)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"label": "Labor", "category": "labor", "amount": 1000}, nil)
	var sp struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/sprints", map[string]any{"name": "S1", "start_date": "2027-01-04", "end_date": "2027-01-15"}, &sp)
	admin.must(http.StatusOK, "POST", "/api/v1/projects/HPM/backlog/move", map[string]any{"ids": []string{a.ID, b.ID}, "sprint_id": sp.ID}, nil)
	admin.must(http.StatusOK, "POST", "/api/v1/sprints/"+sp.ID+"/start", map[string]any{}, nil)

	var d dashResp
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/dashboard?today=2027-01-11", nil, &d)
	p := d.Progress
	// Leaves: A, B, C, M (the phase is a summary).
	if p.Items != 4 || p.Done != 1 || p.InProgress != 1 || p.Todo != 2 || *p.DonePct != 25 || *p.DoneHoursPct != 25 {
		t.Fatalf("progress: %+v", p)
	}
	// B (deadline 5th) and M (8th) are late; C is due within 14 days.
	if d.LateCount != 2 || d.Late[0].Key != b.Key || d.Late[0].DaysLate != 6 {
		t.Fatalf("late: %+v", d.Late)
	}
	if len(d.Milestones) != 1 || d.Milestones[0].DaysLate != 3 || len(d.DueSoon) != 1 || d.DueSoon[0].Key != c.Key {
		t.Fatalf("milestones / due soon: %+v %+v", d.Milestones, d.DueSoon)
	}
	if d.Budget == nil || d.Budget.Budget != 1000 {
		t.Fatalf("budget: %+v", d.Budget)
	}
	if d.Sprint == nil || d.Sprint.Name != "S1" || d.Sprint.ScopePoints != 8 || d.Sprint.DonePoints != 3 {
		t.Fatalf("sprint: %+v", d.Sprint)
	}
	admin.must(http.StatusNotFound, "GET", "/api/v1/projects/NOPE/dashboard", nil, nil)
	admin.must(http.StatusUnprocessableEntity, "GET", "/api/v1/projects/HPM/dashboard?today=x", nil, nil)
}
