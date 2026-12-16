package httpapi

import (
	"net/http"
	"testing"
)

// The project currency can change after creation (pilot feedback, ADR 0034):
// planned cost follows the new currency through FX and baseline costs are
// converted with the rate of the day they were taken.
func TestProjectCurrencyChange(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	admin.signup("acme")
	var p struct {
		Currency          string `json:"currency"`
		ReportingCurrency string `json:"reporting_currency"`
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04", "currency": "eur", "reporting_currency": "USD"}, &p)
	if p.Currency != "EUR" {
		t.Fatalf("currency at creation: %+v", p)
	}
	var a item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A", "duration_days": 5}, &a)
	var dev struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"display_name": "Dev"}, &dev)
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"resource_id": dev.ID, "cost_rate": 100, "currency": "TRY", "valid_from": "2027-01-01"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+a.Key+"/assignments/"+dev.ID, map[string]any{"planned_hours": 10}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/fx-rates", map[string]any{"base": "EUR", "quote": "TRY", "rate": 40, "rate_date": "2026-01-01"}, nil)

	// 10 h x 100 TRY = 1000 TRY = 25 EUR.
	var costs struct {
		Currency    string  `json:"currency"`
		PlannedCost float64 `json:"planned_cost"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/costs", nil, &costs)
	if costs.Currency != "EUR" || costs.PlannedCost != 25 {
		t.Fatalf("EUR costs: %+v", costs)
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/baselines", map[string]any{"name": "Plan"}, nil)
	var list struct {
		Items []struct{ ID string } `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/baselines", nil, &list)
	bl := list.Items

	var er errResp
	if got := admin.do("PATCH", "/api/v1/projects/HPM", map[string]any{"currency": "EURO"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "currency" {
		t.Fatalf("bad currency: %d %+v", got, er)
	}
	admin.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM", map[string]any{"currency": "try", "reporting_currency": "EUR"}, &p)
	if p.Currency != "TRY" || p.ReportingCurrency != "EUR" {
		t.Fatalf("patched: %+v", p)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/costs", nil, &costs)
	if costs.Currency != "TRY" || costs.PlannedCost != 1000 {
		t.Fatalf("TRY costs: %+v", costs)
	}
	// The EUR baseline (25) is shown as 1000 TRY: no variance.
	var cmp struct {
		CostVariance *float64 `json:"cost_variance"`
		Warnings     []string `json:"warnings"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/baselines/"+bl[0].ID+"/compare", nil, &cmp)
	if cmp.CostVariance == nil || *cmp.CostVariance != 0 || len(cmp.Warnings) != 1 {
		t.Fatalf("compare after change: %+v", cmp)
	}
	var ev struct{ BAC float64 }
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/earned-value?date=2027-01-05", nil, &ev)
	if ev.BAC != 1000 {
		t.Fatalf("EV BAC in TRY: %+v", ev)
	}

	// Without a USD rate the baseline costs are not compared, and EV says why.
	admin.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM", map[string]any{"currency": "USD"}, nil)
	cmp.CostVariance, cmp.Warnings = nil, nil
	admin.must(http.StatusOK, "GET", "/api/v1/baselines/"+bl[0].ID+"/compare", nil, &cmp)
	if cmp.CostVariance != nil || len(cmp.Warnings) != 1 {
		t.Fatalf("compare without FX: %+v", cmp)
	}
	if got := admin.do("GET", "/api/v1/projects/HPM/earned-value", nil, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "baseline" {
		t.Fatalf("EV without FX: %d %+v", got, er)
	}
}
