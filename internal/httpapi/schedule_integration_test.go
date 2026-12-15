package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/db"
)

type schedItem struct {
	Key        string   `json:"key"`
	StartDate  string   `json:"start_date"`
	FinishDate string   `json:"finish_date"`
	TotalFloat int      `json:"total_float"`
	Critical   bool     `json:"critical"`
	Summary    bool     `json:"summary"`
	Warnings   []string `json:"warnings"`
}

type schedResp struct {
	FinishDate string      `json:"finish_date"`
	Saved      bool        `json:"saved"`
	Changed    int         `json:"changed"`
	Items      []schedItem `json:"items"`
}

func (s schedResp) item(t *testing.T, key string) schedItem {
	t.Helper()
	for _, it := range s.Items {
		if it.Key == key {
			return it
		}
	}
	t.Fatalf("no %s in schedule", key)
	return schedItem{}
}

func TestDependenciesAndSchedule(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	c.signup("acme")
	c.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x"}, nil)
	c.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "OTH", "name": "other"}, nil)

	mk := func(body map[string]any) item {
		var it item
		c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", body, &it)
		return it
	}
	phase := mk(map[string]any{"type": "phase", "title": "Build"})                                                                                       // HPM-1
	a := mk(map[string]any{"type": "task", "title": "A", "parent_id": phase.ID, "duration_days": 3})                                                     // HPM-2
	b := mk(map[string]any{"type": "task", "title": "B", "parent_id": phase.ID, "duration_days": 2})                                                     // HPM-3
	ms := mk(map[string]any{"type": "milestone", "title": "Done", "deadline": "2027-01-07"})                                                             // HPM-4
	mk(map[string]any{"type": "task", "title": "Late", "duration_days": 1, "constraint_type": "start_no_earlier_than", "constraint_date": "2027-01-13"}) // HPM-5
	var other item
	c.must(http.StatusCreated, "POST", "/api/v1/projects/OTH/work-items", map[string]any{"type": "task", "title": "x"}, &other)

	var er errResp
	if got := c.do("POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "x", "constraint_type": "must_start_on"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "constraint_date" {
		t.Fatalf("constraint without date: %d %+v", got, er)
	}

	dep := func(body map[string]any) (int, errResp) {
		var er errResp
		return c.do("POST", "/api/v1/projects/HPM/dependencies", body, &er), er
	}
	var d1 struct {
		ID, Type       string
		PredecessorKey string `json:"predecessor_key"`
		LagDays        int    `json:"lag_days"`
	}
	c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/dependencies", map[string]any{"predecessor": "HPM-2", "successor": b.ID}, &d1)
	c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/dependencies", map[string]any{"predecessor": phase.Key, "successor": ms.Key}, nil)
	for name, tc := range map[string]struct {
		body   map[string]any
		status int
		field  string
	}{
		"self":          {map[string]any{"predecessor": a.Key, "successor": a.Key}, 422, "successor"},
		"parent-child":  {map[string]any{"predecessor": phase.Key, "successor": a.Key}, 422, "successor"},
		"other project": {map[string]any{"predecessor": other.ID, "successor": a.Key}, 422, "predecessor"},
		"bad type":      {map[string]any{"predecessor": a.Key, "successor": "HPM-5", "type": "XX"}, 422, "type"},
		"duplicate":     {map[string]any{"predecessor": a.Key, "successor": b.Key}, 409, ""},
		"cycle":         {map[string]any{"predecessor": ms.Key, "successor": a.Key}, 409, ""},
	} {
		if got, er := dep(tc.body); got != tc.status || er.Error.Field != tc.field {
			t.Errorf("%s: %d %+v", name, got, er)
		}
	}
	var deps struct{ Items []struct{ ID string } }
	c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/dependencies", nil, &deps)
	if len(deps.Items) != 2 {
		t.Fatalf("deps after refused cycle: %d", len(deps.Items))
	}

	// No start date yet.
	if got := c.do("GET", "/api/v1/projects/HPM/schedule", nil, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "start_date" {
		t.Fatalf("no start: %d %+v", got, er)
	}
	c.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM", map[string]any{"start_date": "2027-01-04"}, nil)

	// A Wednesday holiday on the project calendar.
	owner, err := db.Open(context.Background(), e.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := owner.Exec(context.Background(), `
		WITH cal AS (INSERT INTO calendar (tenant_id, name) SELECT tenant_id, 'TR' FROM project WHERE key = 'HPM' RETURNING id, tenant_id),
		     ex AS (INSERT INTO calendar_exception (tenant_id, calendar_id, day, is_working) SELECT tenant_id, id, '2027-01-06', false FROM cal)
		UPDATE project SET calendar_id = (SELECT id FROM cal) WHERE key = 'HPM'`); err != nil {
		t.Fatal(err)
	}

	var preview schedResp
	c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/schedule", nil, &preview)
	if preview.Saved {
		t.Fatal("GET must not save")
	}
	// A: Mon 4, Tue 5, (Wed 6 holiday) Thu 7. B: Fri 8, Mon 11. Milestone end of Mon 11.
	for key, w := range map[string][2]string{
		"HPM-1": {"2027-01-04", "2027-01-11"},
		"HPM-2": {"2027-01-04", "2027-01-07"},
		"HPM-3": {"2027-01-08", "2027-01-11"},
		"HPM-4": {"2027-01-11", "2027-01-11"},
		"HPM-5": {"2027-01-13", "2027-01-13"},
	} {
		if it := preview.item(t, key); it.StartDate != w[0] || it.FinishDate != w[1] {
			t.Errorf("%s: %s..%s, want %s..%s", key, it.StartDate, it.FinishDate, w[0], w[1])
		}
	}
	if preview.FinishDate != "2027-01-13" || !preview.item(t, "HPM-5").Critical || preview.item(t, "HPM-2").TotalFloat != 2 {
		t.Errorf("finish/critical: %+v", preview)
	}
	if len(preview.item(t, "HPM-4").Warnings) != 1 {
		t.Errorf("milestone deadline warning missing")
	}
	var saved schedResp
	c.must(http.StatusOK, "POST", "/api/v1/projects/HPM/schedule", map[string]any{}, &saved)
	if !saved.Saved || saved.Changed != 5 {
		t.Fatalf("save: saved=%v changed=%d", saved.Saved, saved.Changed)
	}
	var wi struct {
		StartDate  *string `json:"start_date"`
		FinishDate *string `json:"finish_date"`
	}
	c.must(http.StatusOK, "GET", "/api/v1/work-items/HPM-3", nil, &wi)
	if wi.StartDate == nil || *wi.StartDate != "2027-01-08" || *wi.FinishDate != "2027-01-11" {
		t.Fatalf("stored dates: %+v", wi)
	}
	c.must(http.StatusOK, "POST", "/api/v1/projects/HPM/schedule", map[string]any{}, &saved)
	if saved.Changed != 0 {
		t.Fatalf("second run changed %d", saved.Changed)
	}

	// Lag on the A->B link moves B and the milestone.
	c.must(http.StatusOK, "PATCH", "/api/v1/dependencies/"+d1.ID, map[string]any{"lag_days": 1, "type": "fs"}, &d1)
	if d1.LagDays != 1 || d1.Type != "FS" || d1.PredecessorKey != "HPM-2" {
		t.Fatalf("patched dep: %+v", d1)
	}
	c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/schedule", nil, &preview)
	if it := preview.item(t, "HPM-3"); it.StartDate != "2027-01-11" {
		t.Fatalf("lag: B starts %s", it.StartDate)
	}

	// Deleting an item hides its links; deleting a link works once.
	c.must(http.StatusNoContent, "DELETE", "/api/v1/work-items/"+ms.Key, nil, nil)
	c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/dependencies", nil, &deps)
	if len(deps.Items) != 1 {
		t.Fatalf("deps after deleting milestone: %d", len(deps.Items))
	}
	c.must(http.StatusNoContent, "DELETE", "/api/v1/dependencies/"+d1.ID, nil, nil)
	if code := c.do("DELETE", "/api/v1/dependencies/"+d1.ID, nil, nil); code != http.StatusNotFound {
		t.Fatalf("second delete: %d", code)
	}

	// Read-only roles can preview but not save; other tenants see nothing.
	beta := e.client()
	beta.signup("beta")
	if code := beta.do("GET", "/api/v1/projects/HPM/schedule", nil, nil); code != http.StatusNotFound {
		t.Fatalf("beta preview: %d", code)
	}
	if code := beta.do("PATCH", "/api/v1/dependencies/"+deps.Items[0].ID, map[string]any{"lag_days": 2}, nil); code != http.StatusNotFound {
		t.Fatalf("beta patch dep: %d", code)
	}
	if _, err := owner.Exec(context.Background(), `UPDATE app_user SET role = 'viewer' WHERE email = 'admin@acme.test'`); err != nil {
		t.Fatal(err)
	}
	c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/schedule", nil, nil)
	if code := c.do("POST", "/api/v1/projects/HPM/schedule", map[string]any{}, nil); code != http.StatusForbidden {
		t.Fatalf("viewer save: %d", code)
	}
}
