package httpapi

import (
	"net/http"
	"testing"
)

type budgetFigures struct {
	LaborBudget      float64  `json:"labor_budget"`
	LaborBudgetHours float64  `json:"labor_budget_hours"`
	ExpenseBudget    float64  `json:"expense_budget"`
	Budget           float64  `json:"budget"`
	PlannedCost      float64  `json:"planned_cost"`
	ActualCost       float64  `json:"actual_cost"`
	ActualHours      float64  `json:"actual_hours"`
	Remaining        float64  `json:"remaining"`
	PlannedPct       *float64 `json:"planned_pct"`
	Level            string   `json:"level"`
	Warnings         []string `json:"warnings"`
}

type budgetResp struct {
	Currency string        `json:"currency"`
	WarnPct  int           `json:"warn_pct"`
	AlertPct int           `json:"alert_pct"`
	Complete bool          `json:"complete"`
	Warnings []string      `json:"warnings"`
	Total    budgetFigures `json:"total"`
	Lines    []struct {
		ID          string  `json:"id"`
		WorkItemKey *string `json:"work_item_key"`
		Label       string  `json:"label"`
		Amount      float64 `json:"amount"`
	} `json:"lines"`
	Items []struct {
		Key string `json:"key"`
		budgetFigures
	} `json:"items"`
}

// Budget (FR-602) and budget vs planned vs actual with thresholds (FR-604).
func TestBudget(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	var phase, a item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "phase", "title": "Build"}, &phase)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A", "duration_days": 5, "parent_id": phase.ID}, &a)

	dev, devID := admin.invitee(box, "d@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)
	var res struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"user_id": devID, "display_name": "Dev", "role_name": "Developer"}, &res)
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"role_name": "Developer", "cost_rate": 100, "currency": "TRY", "valid_from": "2027-01-01"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+a.Key+"/assignments/"+res.ID, map[string]any{"planned_hours": 40}, nil)

	// No budget yet: planned labor cost is flagged.
	var b budgetResp
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/budget", nil, &b)
	if b.Currency != "TRY" || b.WarnPct != 90 || b.AlertPct != 100 || b.Total.Level != "none" || b.Total.PlannedCost != 4000 || len(b.Lines) != 0 {
		t.Fatalf("empty budget: %+v", b)
	}

	type line struct {
		ID string `json:"id"`
	}
	var labor, travel line
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"work_item": phase.Key, "category": "labor", "label": "Development", "amount": 4200, "hours": 50}, &labor)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"category": "expense", "label": "Travel", "amount": 100, "currency": "EUR"}, &travel)
	var er errResp
	for _, body := range []map[string]any{
		{"category": "expense", "label": "x", "amount": 1, "hours": 2}, // hours on expense
		{"category": "other", "label": "x", "amount": 1},
		{"category": "labor", "label": " ", "amount": 1},
		{"category": "labor", "label": "x", "amount": -1},
		{"category": "labor", "label": "x"},
		{"category": "labor", "label": "x", "amount": 1, "work_item": "NOPE-1"},
	} {
		if got := admin.do("POST", "/api/v1/projects/HPM/budget-lines", body, &er); got != http.StatusUnprocessableEntity {
			t.Fatalf("bad line %v: %d", body, got)
		}
	}

	// 4000 planned of a 4200 labor budget is 95 %: amber. EUR has no FX rate.
	b = budgetResp{}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/budget", nil, &b)
	if b.Complete || len(b.Warnings) == 0 || b.Total.LaborBudget != 4200 || b.Total.ExpenseBudget != 0 || b.Total.Level != "amber" || *b.Total.PlannedPct != 95.2 {
		t.Fatalf("budget without FX: %+v", b)
	}
	if len(b.Items) != 1 || b.Items[0].Key != phase.Key || b.Items[0].Level != "amber" || b.Items[0].LaborBudgetHours != 50 {
		t.Fatalf("phase row: %+v", b.Items)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/fx-rates", map[string]any{"base": "EUR", "quote": "TRY", "rate_date": "2026-01-01", "rate": 40}, nil)

	// Thresholds move the level; the warn threshold cannot exceed the alert one.
	admin.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM/budget", map[string]any{"warn_pct": 96}, nil)
	if got := admin.do("PATCH", "/api/v1/projects/HPM/budget", map[string]any{"warn_pct": 120}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("warn above alert: %d", got)
	}

	// Approved time is the actual.
	var ent entryResp
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.Key, "date": "2027-01-05", "hours": 8}, &ent)
	dev.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2027-01-04"}, nil)
	admin.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"ids": []string{ent.ID}, "action": "approve"}, nil)

	b = budgetResp{}
	dev.must(http.StatusOK, "GET", "/api/v1/projects/HPM/budget", nil, &b)
	if !b.Complete || b.Total.ExpenseBudget != 4000 || b.Total.Budget != 8200 || b.Total.ActualCost != 800 || b.Total.ActualHours != 8 ||
		b.Total.Remaining != 7400 || b.Total.Level != "green" || b.Items[0].ActualCost != 800 {
		t.Fatalf("budget: %+v", b)
	}

	// Lowering the labor line past the plan turns it red.
	admin.must(http.StatusOK, "PATCH", "/api/v1/budget-lines/"+labor.ID, map[string]any{"amount": 3000, "hours": nil}, nil)
	b = budgetResp{}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/budget", nil, &b)
	if b.Items[0].Level != "red" || b.Items[0].LaborBudgetHours != 0 {
		t.Fatalf("over budget: %+v", b.Items)
	}
	if got := admin.do("PATCH", "/api/v1/budget-lines/"+travel.ID, map[string]any{"hours": 3}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("hours on expense: %d", got)
	}

	// Members read but do not edit; outsiders do not see it.
	if got := dev.do("POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"category": "labor", "label": "x", "amount": 1}, nil); got != http.StatusForbidden {
		t.Fatalf("member adds line: %d", got)
	}
	if got := dev.do("DELETE", "/api/v1/budget-lines/"+travel.ID, nil, nil); got != http.StatusForbidden {
		t.Fatalf("member deletes line: %d", got)
	}
	if got := dev.do("PATCH", "/api/v1/projects/HPM/budget", map[string]any{"warn_pct": 50}, nil); got != http.StatusForbidden {
		t.Fatalf("member sets thresholds: %d", got)
	}
	outsider, _ := admin.invitee(box, "o@acme.test", "member")
	if got := outsider.do("GET", "/api/v1/projects/HPM/budget", nil, nil); got != http.StatusNotFound {
		t.Fatalf("outsider reads budget: %d", got)
	}
	if got := outsider.do("DELETE", "/api/v1/budget-lines/"+travel.ID, nil, nil); got != http.StatusNotFound {
		t.Fatalf("outsider deletes line: %d", got)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/budget-lines/"+travel.ID, nil, nil)
	b = budgetResp{}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/budget", nil, &b)
	if len(b.Lines) != 1 || *b.Lines[0].WorkItemKey != phase.Key {
		t.Fatalf("lines: %+v", b.Lines)
	}
}
