package httpapi

import (
	"net/http"
	"testing"
)

// Overtime rules (FR-508, ADR 0044): hours above the normal day and on
// non-working days are overtime, priced with the multiplier, and may need
// admin / PMO approval.
func TestOvertimeRules(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	var a item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A"}, &a)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	pm, pmID := admin.invitee(box, "p@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+pmID, map[string]any{"role": "pm"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"user_id": devID, "display_name": "Dev", "role_name": "Developer"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"role_name": "Developer", "cost_rate": 100, "currency": "TRY", "valid_from": "2027-01-01"}, nil)

	for _, bad := range []map[string]any{{"overtime_rate": 6}, {"overtime_approval": "boss"}, {"overtime_daily_hours": 0}, {"overtime_non_working": nil}} {
		if s := admin.do("PUT", "/api/v1/time-policy", bad, nil); s != http.StatusUnprocessableEntity {
			t.Fatalf("policy %v: %d", bad, s)
		}
	}
	var pol struct {
		Rate     float64 `json:"overtime_rate"`
		Approval string  `json:"overtime_approval"`
		NonWork  bool    `json:"overtime_non_working"`
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/time-policy", map[string]any{"overtime_rate": 1.5, "overtime_approval": "admin_pmo"}, &pol)
	if pol.Rate != 1.5 || pol.Approval != "admin_pmo" || !pol.NonWork {
		t.Fatalf("policy: %+v", pol)
	}

	type entry struct {
		ID       string  `json:"id"`
		Overtime float64 `json:"overtime_hours"`
		Cost     float64 `json:"cost_amount"`
	}
	var e1, e2, sat entry
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2027-01-05", "hours": 6}, &e1)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2027-01-05", "hours": 4}, &e2)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2027-01-09", "hours": 3}, &sat)
	if e1.Overtime != 0 || e1.Cost != 600 || e2.Overtime != 2 || e2.Cost != 500 || sat.Overtime != 3 || sat.Cost != 450 {
		t.Fatalf("split: %+v %+v %+v", e1, e2, sat)
	}
	// Deleting the first entry gives its normal hours to the next one.
	dev.must(http.StatusNoContent, "DELETE", "/api/v1/time-entries/"+e1.ID, nil, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2027-01-05", "hours": 6}, &e1)
	if e1.Overtime != 2 || e1.Cost != 700 {
		t.Fatalf("re-logged entry is the one over the day: %+v", e1)
	}
	var sheet struct {
		DayOvertime []float64 `json:"day_overtime"`
		Overtime    float64   `json:"overtime"`
		Rows        []struct {
			Entries []entry `json:"entries"`
		} `json:"rows"`
	}
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet?week=2027-01-05", nil, &sheet)
	if sheet.Overtime != 5 || sheet.DayOvertime[1] != 2 || sheet.DayOvertime[5] != 3 {
		t.Fatalf("sheet overtime: %+v", sheet)
	}
	for _, en := range sheet.Rows[0].Entries {
		if en.ID == e2.ID && (en.Overtime != 0 || en.Cost != 400) {
			t.Fatalf("e2 back to normal: %+v", en)
		}
	}

	// Overtime needs admin / PMO approval; the pm approves the rest.
	dev.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2027-01-05"}, nil)
	pm.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{e2.ID}}, nil)
	if s := pm.do("POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{e1.ID}}, nil); s != http.StatusForbidden {
		t.Fatalf("pm approves overtime: %d", s)
	}
	admin.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{e1.ID, sat.ID}}, nil)

	// A longer normal day: 9 hours on Wednesday are not overtime.
	admin.must(http.StatusOK, "PUT", "/api/v1/time-policy", map[string]any{"overtime_daily_hours": 10}, nil)
	var wed entry
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2027-01-06", "hours": 9}, &wed)
	if wed.Overtime != 0 {
		t.Fatalf("10-hour normal day: %+v", wed)
	}
	var ps struct {
		Months []struct {
			Overtime float64 `json:"overtime"`
		} `json:"months"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/time-periods?year=2027", nil, &ps)
	if ps.Months[0].Overtime != 5 {
		t.Fatalf("January overtime: %+v", ps.Months[0])
	}
}
