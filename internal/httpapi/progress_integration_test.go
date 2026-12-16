package httpapi

import (
	"net/http"
	"testing"
)

// Progress history (ADR 0041): today's point follows the current values,
// weighted by estimated hours; summaries are not counted.
func TestProgressHistory(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	c.signup("acme")
	c.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x"}, nil)
	var ph, a, b item
	c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "phase", "title": "P"}, &ph)
	c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A", "parent_id": ph.ID, "estimate_hours": 10}, &a)
	c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "B", "parent_id": ph.ID, "estimate_hours": 30}, &b)
	c.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+a.ID, map[string]any{"percent_complete": 50}, nil)
	c.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+b.ID, map[string]any{"status": "done"}, nil)
	var h struct {
		Weighting string
		Leaves    int
		Points    []struct {
			Percent float64
			Done    int
		}
	}
	c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/progress-history", nil, &h)
	if h.Weighting != "hours" || h.Leaves != 2 || len(h.Points) == 0 {
		t.Fatalf("history: %+v", h)
	}
	if last := h.Points[len(h.Points)-1]; last.Percent != 87.5 || last.Done != 1 {
		t.Fatalf("today: %+v", last)
	}
}
