package httpapi

import (
	"net/http"
	"testing"
)

// Links between projects (FR-208): milestone to milestone, the successor
// project uses the predecessor's saved date, cycles across projects refused.
func TestCrossProjectLinks(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	for _, k := range []string{"APP", "INF"} {
		admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": k, "name": k, "start_date": "2027-01-04"}, nil)
	}
	mk := func(key string, body map[string]any) item {
		var it item
		admin.must(http.StatusCreated, "POST", "/api/v1/projects/"+key+"/work-items", body, &it)
		return it
	}
	// INF: build (5 days) -> servers ready (milestone, end of Fri 8 Jan).
	build := mk("INF", map[string]any{"type": "task", "title": "Build", "duration_days": 5})
	ready := mk("INF", map[string]any{"type": "milestone", "title": "Servers ready"})
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/INF/dependencies", map[string]any{"predecessor": build.Key, "successor": ready.Key}, nil)
	// APP: go-live milestone waits for INF's; deploy (2 days) follows go-live... and
	// a kickoff milestone that feeds INF later (for the cycle test).
	gate := mk("APP", map[string]any{"type": "milestone", "title": "Infra gate"})
	deploy := mk("APP", map[string]any{"type": "task", "title": "Deploy", "duration_days": 2})
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/dependencies", map[string]any{"predecessor": gate.Key, "successor": deploy.Key}, nil)
	done := mk("APP", map[string]any{"type": "milestone", "title": "Live"})
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/dependencies", map[string]any{"predecessor": deploy.Key, "successor": done.Key}, nil)

	var er errResp
	// Only milestone to milestone across projects.
	if got := admin.do("POST", "/api/v1/projects/APP/dependencies", map[string]any{"predecessor": build.Key, "successor": gate.Key}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "predecessor" {
		t.Fatalf("task across projects: %d %+v", got, er)
	}
	var link struct {
		ID       string `json:"id"`
		External bool   `json:"external"`
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/dependencies", map[string]any{"predecessor": ready.Key, "successor": gate.Key}, &link)
	if !link.External {
		t.Fatalf("link not external: %+v", link)
	}

	// INF not saved yet: APP schedules without it and warns.
	var s schedResp
	admin.must(http.StatusOK, "GET", "/api/v1/projects/APP/schedule", nil, &s)
	if it := s.item(t, gate.Key); it.FinishDate != "2027-01-04" || len(it.Warnings) != 1 {
		t.Fatalf("unsaved predecessor: %+v", it)
	}
	// After INF saves its plan, APP's gate moves to Fri 8 Jan and deploy follows.
	admin.must(http.StatusOK, "POST", "/api/v1/projects/INF/schedule", map[string]any{}, nil)
	s = schedResp{} // omitted warnings must not survive from the last decode
	admin.must(http.StatusOK, "GET", "/api/v1/projects/APP/schedule", nil, &s)
	if it := s.item(t, gate.Key); it.FinishDate != "2027-01-08" || len(it.Warnings) != 0 {
		t.Fatalf("gate: %+v", it)
	}
	if it := s.item(t, deploy.Key); it.StartDate != "2027-01-11" || it.FinishDate != "2027-01-12" {
		t.Fatalf("deploy: %+v", it)
	}
	if len(s.Items) != 3 {
		t.Fatalf("external predecessor leaked into the result: %d items", len(s.Items))
	}

	// Both projects list the link.
	var deps struct {
		Items []struct {
			ID       string `json:"id"`
			External bool   `json:"external"`
		}
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/INF/dependencies", nil, &deps)
	if len(deps.Items) != 2 {
		t.Fatalf("INF deps: %+v", deps.Items)
	}

	// Closing the loop APP:Live -> INF:Build's milestone... INF needs a
	// milestone ahead of Build that Live feeds: Live -> kickoff -> Build -> ready -> gate -> deploy -> Live.
	kickoff := mk("INF", map[string]any{"type": "milestone", "title": "Kickoff"})
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/INF/dependencies", map[string]any{"predecessor": kickoff.Key, "successor": build.Key}, nil)
	if got := admin.do("POST", "/api/v1/projects/INF/dependencies", map[string]any{"predecessor": done.Key, "successor": kickoff.Key}, &er); got != http.StatusConflict || er.Error.Code != "dependency_cycle" {
		t.Fatalf("cross cycle: %d %+v", got, er)
	}

	// A project member who cannot see INF cannot link to it.
	pm, _ := admin.invitee(box, "pm@acme.test", "pm")
	pm.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "OWN", "name": "own", "start_date": "2027-01-04"}, nil)
	var own item
	pm.must(http.StatusCreated, "POST", "/api/v1/projects/OWN/work-items", map[string]any{"type": "milestone", "title": "m"}, &own)
	if got := pm.do("POST", "/api/v1/projects/OWN/dependencies", map[string]any{"predecessor": ready.Key, "successor": own.Key}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "predecessor" {
		t.Fatalf("hidden predecessor: %d %+v", got, er)
	}

	// Deleting the link from the successor project frees the gate.
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/dependencies/"+link.ID, nil, nil)
	s = schedResp{}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/APP/schedule", nil, &s)
	if it := s.item(t, gate.Key); it.FinishDate != "2027-01-04" {
		t.Fatalf("after delete: %+v", it)
	}
}
