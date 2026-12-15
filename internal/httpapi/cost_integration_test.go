package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/db"
)

type costResp struct {
	Currency     string  `json:"currency"`
	PlannedHours float64 `json:"planned_hours"`
	PlannedCost  float64 `json:"planned_cost"`
	Complete     bool    `json:"complete"`
	Items        []struct {
		Key         string   `json:"key"`
		Title       string   `json:"title"`
		PlannedCost float64  `json:"planned_cost"`
		DirectCost  float64  `json:"direct_cost"`
		RateDate    string   `json:"rate_date"`
		Complete    bool     `json:"complete"`
		Warnings    []string `json:"warnings"`
	} `json:"items"`
}

func TestPlannedCost(t *testing.T) {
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
	phase := mk(map[string]any{"type": "phase", "title": "Phase"})
	a := mk(map[string]any{"type": "task", "title": "A", "duration_days": 5, "parent_id": phase.ID})
	b := mk(map[string]any{"type": "task", "title": "B", "duration_days": 2, "parent_id": phase.ID})
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/dependencies", map[string]any{"predecessor": a.Key, "successor": b.Key}, nil)

	// Resources: a person-less generic role and a consultant paid in EUR.
	type res struct {
		ID string `json:"id"`
	}
	var dev, cons res
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"display_name": "Developer", "role_name": "Developer"}, &dev)
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"display_name": "Consultant"}, &cons)
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"role_name": "Developer", "cost_rate": 100, "currency": "TRY", "valid_from": "2027-01-01", "valid_to": "2027-01-10"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"role_name": "Developer", "cost_rate": 120, "currency": "TRY", "valid_from": "2027-01-11"}, nil)
	var er errResp
	if got := admin.do("POST", "/api/v1/rate-cards", map[string]any{"role_name": "Developer", "cost_rate": 1, "currency": "TRY", "valid_from": "2027-01-05", "valid_to": "2027-01-06"}, &er); got != http.StatusConflict || er.Error.Code != "rate_period_overlap" {
		t.Fatalf("overlap: %d %+v", got, er)
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"resource_id": cons.ID, "cost_rate": 50, "currency": "EUR", "valid_from": "2027-01-01"}, nil)

	// A: Jan 4-8, B: Jan 11-12 (the second Developer rate).
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+a.Key+"/assignments/"+dev.ID, map[string]any{"planned_hours": 40}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+b.Key+"/assignments/"+dev.ID, map[string]any{"planned_hours": 10}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+b.Key+"/assignments/"+cons.ID, map[string]any{"planned_hours": 2}, nil)

	var c costResp
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/costs", nil, &c)
	// No EUR rate yet: the consultant has no cost and the plan is incomplete.
	if c.Currency != "TRY" || c.PlannedCost != 4000+1200 || c.Complete || c.PlannedHours != 52 {
		t.Fatalf("costs without FX: %+v", c)
	}

	owner, err := db.Open(context.Background(), e.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := owner.Exec(context.Background(), `INSERT INTO fx_rate (tenant_id, base, quote, rate_date, rate)
		SELECT id, 'EUR', 'TRY', '2027-01-01', 40 FROM tenant WHERE slug = 'acme'`); err != nil {
		t.Fatal(err)
	}
	c = costResp{}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/costs", nil, &c)
	if c.PlannedCost != 4000+1200+4000 || !c.Complete || c.Items[0].PlannedCost != c.PlannedCost || c.Items[2].RateDate != "2027-01-11" {
		t.Fatalf("costs: %+v", c)
	}

	// The baseline freezes the cost; a later change shows as a cost variance.
	var bl struct {
		ID          string   `json:"id"`
		PlannedCost *float64 `json:"planned_cost"`
		Currency    *string  `json:"currency"`
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/baselines", map[string]any{"name": "Plan"}, &bl)
	if bl.PlannedCost == nil || *bl.PlannedCost != 9200 || *bl.Currency != "TRY" {
		t.Fatalf("baseline: %+v", bl)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+a.Key+"/assignments/"+dev.ID, map[string]any{"planned_hours": 50}, nil)
	var cmp struct {
		PlannedCost  float64  `json:"planned_cost"`
		CostVariance *float64 `json:"cost_variance"`
		Items        []struct {
			Title        string   `json:"title"`
			State        string   `json:"state"`
			BaselineCost *float64 `json:"baseline_cost"`
			CostVariance *float64 `json:"cost_variance"`
		} `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/baselines/"+bl.ID+"/compare", nil, &cmp)
	if cmp.PlannedCost != 10200 || cmp.CostVariance == nil || *cmp.CostVariance != 1000 {
		t.Fatalf("compare: %+v", cmp)
	}
	if r := cmp.Items[1]; r.Title != "A" || r.State != "changed" || *r.BaselineCost != 4000 || *r.CostVariance != 1000 {
		t.Fatalf("A: %+v", r)
	}

	// Members assign work and see costs, but neither manage resources nor read rates.
	mem, memID := admin.invitee(box, "dev@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+memID, map[string]any{"role": "member"}, nil)
	mem.must(http.StatusOK, "GET", "/api/v1/resources", nil, nil)
	mem.must(http.StatusOK, "GET", "/api/v1/projects/HPM/costs", nil, nil)
	mem.must(http.StatusNoContent, "DELETE", "/api/v1/work-items/"+b.Key+"/assignments/"+cons.ID, nil, nil)
	if got := mem.do("GET", "/api/v1/rate-cards", nil, nil); got != http.StatusForbidden {
		t.Fatalf("member reads rates: %d", got)
	}
	if got := mem.do("POST", "/api/v1/resources", map[string]any{"display_name": "x"}, nil); got != http.StatusForbidden {
		t.Fatalf("member creates resource: %d", got)
	}
	viewer, viewerID := admin.invitee(box, "view@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+viewerID, map[string]any{"role": "viewer"}, nil)
	if got := viewer.do("PUT", "/api/v1/work-items/"+a.Key+"/assignments/"+dev.ID, map[string]any{"planned_hours": 1}, nil); got != http.StatusForbidden {
		t.Fatalf("viewer assigns: %d", got)
	}
	outsider, _ := admin.invitee(box, "out@acme.test", "member")
	if got := outsider.do("GET", "/api/v1/projects/HPM/costs", nil, nil); got != http.StatusNotFound {
		t.Fatalf("outsider reads costs: %d", got)
	}
	var list struct{ Items []struct{ Resource string } }
	admin.must(http.StatusOK, "GET", "/api/v1/work-items/"+b.Key+"/assignments", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Resource != "Developer" {
		t.Fatalf("assignments: %+v", list.Items)
	}
}
