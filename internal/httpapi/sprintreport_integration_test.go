package httpapi

import (
	"net/http"
	"testing"
	"time"
)

// Sprint reports (FR-803): daily snapshots feed the burn-down; closed
// sprints feed velocity.
func TestSprintReport(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "APP", "name": "x"}, nil)
	mk := func(title string, pts, hrs float64) item {
		var it item
		admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "story", "title": title, "story_points": pts, "estimate_hours": hrs}, &it)
		return it
	}
	a, b := mk("A", 5, 10), mk("B", 3, 6)
	now := time.Now().UTC()
	start, end := now.AddDate(0, 0, -2).Format(time.DateOnly), now.AddDate(0, 0, 9).Format(time.DateOnly)
	var sp struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/sprints", map[string]any{"name": "S1", "start_date": start, "end_date": end}, &sp)

	type report struct {
		AddedPoints float64 `json:"added_points"`
		Warnings    []string
		Days        []struct {
			Date            string   `json:"date"`
			IdealPoints     float64  `json:"ideal_points"`
			ScopePoints     *float64 `json:"scope_points"`
			DonePoints      *float64 `json:"done_points"`
			RemainingPoints *float64 `json:"remaining_points"`
			RemainingHours  *float64 `json:"remaining_hours"`
		} `json:"days"`
		Items []struct{ Key string } `json:"items"`
	}
	var r report
	admin.must(http.StatusOK, "GET", "/api/v1/sprints/"+sp.ID+"/report", nil, &r)
	if len(r.Days) != 12 || len(r.Warnings) != 1 || r.Days[0].ScopePoints != nil {
		t.Fatalf("planned report: %+v", r)
	}

	admin.must(http.StatusOK, "POST", "/api/v1/projects/APP/backlog/move", map[string]any{"ids": []string{a.ID, b.ID}, "sprint_id": sp.ID}, nil)
	admin.must(http.StatusOK, "POST", "/api/v1/sprints/"+sp.ID+"/start", nil, nil)
	c := mk("C", 2, 4)
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+c.Key, map[string]any{"sprint_id": sp.ID}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+a.Key, map[string]any{"status": "done"}, nil)

	r = report{}
	admin.must(http.StatusOK, "GET", "/api/v1/sprints/"+sp.ID+"/report", nil, &r)
	td := r.Days[2] // today
	if td.Date != now.Format(time.DateOnly) || *td.ScopePoints != 10 || *td.DonePoints != 5 || *td.RemainingPoints != 5 || *td.RemainingHours != 10 {
		t.Fatalf("today: %+v", td)
	}
	if r.Days[0].ScopePoints != nil || r.Days[3].ScopePoints != nil || r.AddedPoints != 2 || len(r.Items) != 3 {
		t.Fatalf("report: %+v", r)
	}

	admin.must(http.StatusOK, "POST", "/api/v1/sprints/"+sp.ID+"/close", map[string]any{}, nil)
	var v struct {
		Sprints []struct {
			CommittedPoints float64 `json:"committed_points"`
			CompletedPoints float64 `json:"completed_points"`
		} `json:"sprints"`
		Average *float64 `json:"average"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/APP/velocity", nil, &v)
	if len(v.Sprints) != 1 || v.Sprints[0].CommittedPoints != 8 || v.Sprints[0].CompletedPoints != 5 || *v.Average != 5 {
		t.Fatalf("velocity: %+v", v)
	}
	r = report{}
	admin.must(http.StatusOK, "GET", "/api/v1/sprints/"+sp.ID+"/report", nil, &r)
	if *r.Days[2].RemainingPoints != 5 || r.Days[3].RemainingPoints != nil {
		t.Fatalf("closed report: %+v", r.Days[2:4])
	}
}
