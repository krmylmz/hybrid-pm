package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/db"
)

func TestEarnedValue(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	mk := func(body map[string]any) item {
		var it item
		admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", body, &it)
		return it
	}
	a := mk(map[string]any{"type": "task", "title": "A", "duration_days": 5})
	b := mk(map[string]any{"type": "task", "title": "B", "duration_days": 5})
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/dependencies", map[string]any{"predecessor": a.Key, "successor": b.Key}, nil)
	var dev struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"display_name": "Dev"}, &dev)
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"resource_id": dev.ID, "cost_rate": 25, "currency": "TRY", "valid_from": "2027-01-01"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+a.Key+"/assignments/"+dev.ID, map[string]any{"planned_hours": 40}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+b.Key+"/assignments/"+dev.ID, map[string]any{"planned_hours": 80}, nil)

	var er errResp
	if got := admin.do("GET", "/api/v1/projects/HPM/earned-value", nil, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "baseline" {
		t.Fatalf("without baseline: %d %+v", got, er)
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/baselines", map[string]any{"name": "Plan"}, nil)

	// A done, B 20 %; approved time: 1200 on A, 300 on B; a draft entry does not count.
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+a.Key, map[string]any{"status": "done"}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+b.Key, map[string]any{"percent_complete": 20}, nil)
	if got := admin.do("PATCH", "/api/v1/work-items/"+b.Key, map[string]any{"percent_complete": 101}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "percent_complete" {
		t.Fatalf("101 %%: %d", got)
	}
	owner, err := db.Open(context.Background(), e.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := owner.Exec(context.Background(), `
		INSERT INTO time_entry (tenant_id, resource_id, work_item_id, entry_date, hours, status, approved_at, cost_rate, cost_amount, currency)
		SELECT w.tenant_id, $1, w.id, v.d::date, v.h, v.s, CASE WHEN v.s = 'approved' THEN now() END, 25, v.h * 25 * v.k, 'TRY'
		FROM (VALUES ('A', '2027-01-05', 24, 'approved', 2), ('B', '2027-01-12', 12, 'approved', 1), ('B', '2027-01-12', 8, 'draft', 1))
			AS v(t, d, h, s, k)
		JOIN work_item w ON w.title = v.t`, dev.ID); err != nil {
		t.Fatal(err)
	}

	var ev struct {
		BAC, PV, EV, AC float64
		CPI             *float64 `json:"cpi"`
		Series          []struct {
			Date string   `json:"date"`
			EV   *float64 `json:"ev"`
		} `json:"series"`
	}
	// Status Tue 12 Jan: BAC 3000, PV = 1000 + 2000 x 2/5 = 1800, EV = 1000 + 400, AC = 1200 + 300.
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/earned-value?date=2027-01-12", nil, &ev)
	if ev.BAC != 3000 || ev.PV != 1800 || ev.EV != 1400 || ev.AC != 1500 || ev.CPI == nil || *ev.CPI != 0.9333 {
		t.Fatalf("ev: %+v", ev)
	}
	if got := admin.do("GET", "/api/v1/projects/HPM/earned-value?date=12.01.2027", nil, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "date" {
		t.Fatalf("bad date: %d", got)
	}

	// Project viewers read it; outsiders do not see the project.
	v, vID := admin.invitee(box, "v@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+vID, map[string]any{"role": "viewer"}, nil)
	v.must(http.StatusOK, "GET", "/api/v1/projects/HPM/earned-value", nil, nil)
	out, _ := admin.invitee(box, "o@acme.test", "member")
	if got := out.do("GET", "/api/v1/projects/HPM/earned-value", nil, nil); got != http.StatusNotFound {
		t.Fatalf("outsider: %d", got)
	}
}
