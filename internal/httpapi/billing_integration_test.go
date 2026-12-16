package httpapi

import (
	"net/http"
	"testing"
	"time"
)

// Progress billing / hakediş (ADR 0045): contract, plan, planned vs actual
// figures, approval in order that freezes figures and closes the period.
func TestBilling(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2025-01-06"}, nil)
	var a, b item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A", "estimate_hours": 30}, &a)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "B", "estimate_hours": 10}, &b)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	pm, pmID := admin.invitee(box, "p@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+pmID, map[string]any{"role": "pm"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"user_id": devID, "display_name": "Dev", "role_name": "Developer"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"role_name": "Developer", "cost_rate": 50, "currency": "USD", "valid_from": "2025-01-01"}, nil)

	if s := dev.do("GET", "/api/v1/projects/HPM/billing", nil, nil); s != http.StatusForbidden && s != http.StatusNotFound {
		t.Fatalf("members do not see the contract: %d", s)
	}
	type contract struct {
		PlannedMargin *float64 `json:"planned_margin"`
		Currency      string   `json:"currency"`
	}
	var c contract
	pm.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/contract", map[string]any{"contract_value": 100000, "currency": "usd", "man_days": 200,
		"target_day_rate": 400, "other_costs": 5000, "start_date": "2025-01-01", "end_date": "2025-12-31"}, &c)
	if c.Currency != "USD" || c.PlannedMargin == nil || *c.PlannedMargin != 15000 {
		t.Fatalf("contract: %+v", c)
	}
	type billing struct {
		ID      string  `json:"id"`
		Status  string  `json:"status"`
		Amount  float64 `json:"amount"`
		Figures *struct {
			Billed      float64  `json:"billed"`
			CompletePct *float64 `json:"complete_pct"`
			ActualMD    float64  `json:"actual_man_days"`
			LaborCost   float64  `json:"labor_cost"`
			OtherCost   float64  `json:"other_cost"`
			Margin      float64  `json:"margin"`
		} `json:"figures"`
	}
	var adv, mid, fin billing
	pm.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/billings", map[string]any{"name": "Avans", "kind": "advance", "percent": 10, "due_date": "2025-01-15"}, &adv)
	pm.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/billings", map[string]any{"name": "Ara", "kind": "progress", "percent": 70, "due_date": "2025-03-31", "milestone": a.Key}, &mid)
	if s := pm.do("POST", "/api/v1/projects/HPM/billings", map[string]any{"name": "Fazla", "kind": "final", "percent": 25, "due_date": "2025-12-31"}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("over 100 %%: %d", s)
	}
	far := time.Now().UTC().AddDate(1, 0, 0).Format(time.DateOnly)
	pm.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/billings", map[string]any{"name": "Final", "kind": "final", "percent": 20, "due_date": far}, &fin)

	// Work: 8 h on A in March (approved), 4 h in April; a licence in March.
	var e1, e2 struct{ ID string }
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2025-03-10", "hours": 8}, &e1)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2025-04-01", "hours": 4}, &e2)
	dev.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2025-03-10"}, nil)
	pm.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{e1.ID}}, nil)
	pm.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/cost-entries", map[string]any{"date": "2025-03-05", "category": "license", "description": "IDE", "amount": 300}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+a.Key, map[string]any{"percent_complete": 50}, nil)

	type view struct {
		Billings    []billing `json:"billings"`
		BilledUntil *string   `json:"billed_until"`
		PercentSum  float64   `json:"percent_sum"`
		CanApprove  bool      `json:"can_approve"`
		Today       *struct {
			Billed      float64  `json:"billed"`
			CompletePct *float64 `json:"complete_pct"`
		} `json:"today"`
	}
	var v view
	pm.must(http.StatusOK, "GET", "/api/v1/projects/HPM/billing", nil, &v)
	m := v.Billings[1]
	if v.PercentSum != 100 || v.CanApprove || m.Amount != 70000 || m.Figures == nil || m.Figures.Billed != 80000 ||
		m.Figures.ActualMD != 1 || m.Figures.LaborCost != 400 || m.Figures.OtherCost != 300 || m.Figures.Margin != 79300 ||
		v.Today == nil || v.Today.Billed != 80000 {
		t.Fatalf("live figures: %+v / %+v", v, m.Figures)
	}
	// Progress on a past date comes from the daily snapshots (none then);
	// today: A 50 % x 30 h of 40 h.
	if m.Figures.CompletePct == nil || *m.Figures.CompletePct != 0 || v.Today.CompletePct == nil || *v.Today.CompletePct != 37.5 {
		t.Fatalf("complete: %v / today %v", m.Figures.CompletePct, v.Today.CompletePct)
	}

	// Approval: admin / PMO only, earliest first, not before its date.
	if s := pm.do("POST", "/api/v1/billings/"+adv.ID+"/approve", map[string]any{}, nil); s != http.StatusForbidden {
		t.Fatalf("pm approves: %d", s)
	}
	var er errResp
	if s := admin.do("POST", "/api/v1/billings/"+mid.ID+"/approve", map[string]any{}, &er); s != http.StatusConflict || er.Error.Code != "billing_order" {
		t.Fatalf("out of order: %d %+v", s, er)
	}
	if s := admin.do("POST", "/api/v1/billings/"+fin.ID+"/approve", map[string]any{"force": true}, nil); s != http.StatusConflict && s != http.StatusUnprocessableEntity {
		t.Fatalf("future billing: %d", s)
	}
	admin.must(http.StatusOK, "POST", "/api/v1/billings/"+adv.ID+"/approve", map[string]any{}, nil)
	// April's entry is after March 31; a draft in March blocks without force.
	var e3 struct{ ID string }
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": b.ID, "date": "2025-03-20", "hours": 2}, &e3)
	if s := admin.do("POST", "/api/v1/billings/"+mid.ID+"/approve", map[string]any{}, &er); s != http.StatusConflict || er.Error.Code != "billing_has_open_time" {
		t.Fatalf("open time before the date: %d %+v", s, er)
	}
	var ap billing
	admin.must(http.StatusOK, "POST", "/api/v1/billings/"+mid.ID+"/approve", map[string]any{"force": true}, &ap)
	if ap.Status != "approved" || ap.Figures == nil || ap.Figures.Billed != 80000 {
		t.Fatalf("approved: %+v", ap)
	}

	// Closed up to March 31: time, costs, the billing itself.
	if s := dev.do("POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2025-03-31", "hours": 1}, &er); s != http.StatusConflict || er.Error.Code != "billing_closed" {
		t.Fatalf("time in a billed period: %d %+v", s, er)
	}
	if s := dev.do("DELETE", "/api/v1/time-entries/"+e3.ID, nil, &er); s != http.StatusConflict || er.Error.Code != "billing_closed" {
		t.Fatalf("delete billed draft: %d %+v", s, er)
	}
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2025-04-02", "hours": 1}, nil)
	if s := pm.do("POST", "/api/v1/projects/HPM/cost-entries", map[string]any{"date": "2025-03-30", "category": "other", "description": "x", "amount": 1}, &er); s != http.StatusConflict || er.Error.Code != "billing_closed" {
		t.Fatalf("cost in a billed period: %d %+v", s, er)
	}
	if s := pm.do("PATCH", "/api/v1/billings/"+mid.ID, map[string]any{"percent": 60}, &er); s != http.StatusConflict {
		t.Fatalf("approved billing changes: %d", s)
	}
	if s := pm.do("PATCH", "/api/v1/billings/"+fin.ID, map[string]any{"due_date": "2025-03-01"}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("plan before the last billing: %d", s)
	}
	if s := pm.do("PUT", "/api/v1/projects/HPM/contract", map[string]any{"contract_value": 100000, "currency": "EUR"}, nil); s != http.StatusConflict {
		t.Fatalf("currency change after approval: %d", s)
	}
	var sheet struct {
		Rows []struct {
			BilledUntil *string `json:"billed_until"`
		} `json:"rows"`
	}
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet?week=2025-03-31", nil, &sheet)
	if len(sheet.Rows) == 0 || sheet.Rows[0].BilledUntil == nil || *sheet.Rows[0].BilledUntil != "2025-03-31" {
		t.Fatalf("sheet billed_until: %+v", sheet)
	}

	// Frozen: later progress does not move an approved billing.
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+a.Key, map[string]any{"percent_complete": 100}, nil)
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/billing", nil, &v)
	if v.BilledUntil == nil || *v.BilledUntil != "2025-03-31" || v.Billings[1].Figures.LaborCost != 400 || !v.CanApprove {
		t.Fatalf("frozen: %+v", v)
	}
	if s := pm.do("DELETE", "/api/v1/billings/"+adv.ID, nil, nil); s != http.StatusConflict {
		t.Fatalf("delete approved: %d", s)
	}
	pm.must(http.StatusNoContent, "DELETE", "/api/v1/billings/"+fin.ID, nil, nil)
}
