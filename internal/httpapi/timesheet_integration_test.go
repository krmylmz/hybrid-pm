package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/db"
)

type entryResp struct {
	ID           string   `json:"id"`
	WorkItemKey  string   `json:"work_item_key"`
	Date         string   `json:"date"`
	Hours        float64  `json:"hours"`
	Status       string   `json:"status"`
	CostRate     *float64 `json:"cost_rate"`
	CostAmount   *float64 `json:"cost_amount"`
	Currency     *string  `json:"currency"`
	RejectedNote *string  `json:"rejected_note"`
}

type sheetResp struct {
	WeekStart string `json:"week_start"`
	Rows      []struct {
		Key          string      `json:"key"`
		PlannedHours *float64    `json:"planned_hours"`
		CanWrite     bool        `json:"can_write"`
		Entries      []entryResp `json:"entries"`
	} `json:"rows"`
	DayTotals []float64 `json:"day_totals"`
	Total     float64   `json:"total"`
	Draft     int       `json:"draft"`
	Submitted int       `json:"submitted"`
	Approved  int       `json:"approved"`
	Rejected  int       `json:"rejected"`
}

// Timesheet (FR-503, FR-505..507): entry with cost snapshot, weekly submit,
// approval by the project manager, the lock on approved time and AC.
func TestTimesheet(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	var a, b item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A", "duration_days": 5}, &a)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "B", "duration_days": 5}, &b)

	dev, devID := admin.invitee(box, "d@acme.test", "member")
	pm, pmID := admin.invitee(box, "p@acme.test", "member")
	out, _ := admin.invitee(box, "o@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+pmID, map[string]any{"role": "pm"}, nil)

	var res struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"user_id": devID, "display_name": "Dev", "role_name": "Developer"}, &res)
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"role_name": "Developer", "cost_rate": 25, "currency": "TRY", "valid_from": "2027-01-01"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+a.Key+"/assignments/"+res.ID, map[string]any{"planned_hours": 40}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/baselines", map[string]any{"name": "Plan"}, nil)

	// The week holds the assigned item before any time is logged.
	var sh sheetResp
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet?week=2027-01-06", nil, &sh)
	if sh.WeekStart != "2027-01-04" || len(sh.Rows) != 1 || sh.Rows[0].Key != a.Key || *sh.Rows[0].PlannedHours != 40 || !sh.Rows[0].CanWrite {
		t.Fatalf("empty week: %+v", sh)
	}

	var ea, eb entryResp
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.Key, "date": "2027-01-05", "hours": 8}, &ea)
	if ea.Status != "draft" || ea.CostAmount == nil || *ea.CostAmount != 200 || *ea.Currency != "TRY" {
		t.Fatalf("entry: %+v", ea)
	}
	var er errResp
	for _, body := range []map[string]any{
		{"work_item": b.Key, "date": "2027-01-05", "hours": 17}, // 25 h that day
		{"work_item": b.Key, "date": "2027-01-05", "hours": 0},  // no time
		{"work_item": b.Key, "date": "2027-01-05", "hours": 1.5, "activity_type": "x"},
		{"work_item": b.Key, "date": "05.01.2027", "hours": 1},
	} {
		if got := dev.do("POST", "/api/v1/time-entries", body, &er); got != http.StatusUnprocessableEntity {
			t.Fatalf("bad entry %v: %d", body, got)
		}
	}
	if got := out.do("POST", "/api/v1/time-entries", map[string]any{"work_item": a.Key, "date": "2027-01-05", "hours": 1}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "work_item" {
		t.Fatalf("outsider logs: %d %+v", got, er)
	}
	dev.must(http.StatusOK, "PATCH", "/api/v1/time-entries/"+ea.ID, map[string]any{"hours": 6}, &ea)
	if *ea.CostAmount != 150 {
		t.Fatalf("patched cost: %+v", ea)
	}
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": b.Key, "date": "2027-01-07", "hours": 4, "billable": false}, &eb)
	if got := pm.do("PATCH", "/api/v1/time-entries/"+eb.ID, map[string]any{"hours": 1}, nil); got != http.StatusNotFound {
		t.Fatalf("someone else's entry: %d", got)
	}

	var n struct{ Submitted, Decided int }
	dev.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2027-01-04"}, &n)
	if n.Submitted != 2 {
		t.Fatalf("submitted: %d", n.Submitted)
	}
	if got := dev.do("PATCH", "/api/v1/time-entries/"+ea.ID, map[string]any{"hours": 1}, &er); got != http.StatusConflict || er.Error.Code != "time_submitted" {
		t.Fatalf("change submitted: %d %+v", got, er)
	}

	// The project manager decides; a plain member does not.
	var pending struct{ Items []entryResp }
	pm.must(http.StatusOK, "GET", "/api/v1/time-approvals", nil, &pending)
	if len(pending.Items) != 2 {
		t.Fatalf("pending: %+v", pending.Items)
	}
	out.must(http.StatusOK, "GET", "/api/v1/time-approvals", nil, &pending)
	if len(pending.Items) != 0 {
		t.Fatalf("outsider pending: %+v", pending.Items)
	}
	if got := dev.do("POST", "/api/v1/time-approvals", map[string]any{"ids": []string{ea.ID}, "action": "approve"}, nil); got == http.StatusOK {
		t.Fatalf("member approves own time")
	}
	if got := pm.do("POST", "/api/v1/time-approvals", map[string]any{"ids": []string{eb.ID}, "action": "reject"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "note" {
		t.Fatalf("reject without note: %d %+v", got, er)
	}
	pm.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"ids": []string{eb.ID}, "action": "reject", "note": "yanlış iş"}, &n)
	pm.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"ids": []string{ea.ID}, "action": "approve"}, &n)
	if got := pm.do("POST", "/api/v1/time-approvals", map[string]any{"ids": []string{ea.ID}, "action": "approve"}, &er); got != http.StatusConflict {
		t.Fatalf("approve twice: %d", got)
	}

	dev.must(http.StatusOK, "GET", "/api/v1/timesheet?week=2027-01-04", nil, &sh)
	if sh.Approved != 1 || sh.Rejected != 1 || sh.Total != 10 || sh.DayTotals[1] != 6 || sh.DayTotals[3] != 4 || len(sh.Rows) != 2 {
		t.Fatalf("decided week: %+v", sh)
	}
	if got := dev.do("DELETE", "/api/v1/time-entries/"+ea.ID, nil, &er); got != http.StatusConflict || er.Error.Code != "time_approved" {
		t.Fatalf("delete approved: %d %+v", got, er)
	}
	dev.must(http.StatusOK, "PATCH", "/api/v1/time-entries/"+eb.ID, map[string]any{"hours": 3}, &eb)
	if eb.Status != "draft" || eb.RejectedNote != nil {
		t.Fatalf("rejected back to draft: %+v", eb)
	}
	dev.must(http.StatusNoContent, "DELETE", "/api/v1/time-entries/"+eb.ID, nil, nil)

	// A project manager does not approve their own time; an admin can.
	var ep entryResp
	pm.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": b.Key, "date": "2027-01-08", "hours": 2}, &ep)
	if ep.CostAmount != nil {
		t.Fatalf("no rate, no cost: %+v", ep)
	}
	pm.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2027-01-08"}, nil)
	if got := pm.do("POST", "/api/v1/time-approvals", map[string]any{"ids": []string{ep.ID}, "action": "approve"}, nil); got != http.StatusForbidden {
		t.Fatalf("pm approves own time: %d", got)
	}
	admin.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"ids": []string{ep.ID}, "action": "approve"}, nil)

	// Approved time is the actual cost of earned value, and it is locked.
	var ev struct{ AC float64 }
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/earned-value?date=2027-01-08", nil, &ev)
	if ev.AC != 150 {
		t.Fatalf("AC: %+v", ev)
	}
	owner, err := db.Open(context.Background(), e.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := owner.Exec(context.Background(), `UPDATE time_entry SET hours = 1 WHERE id = $1`, ea.ID); err == nil {
		t.Fatal("approved entry changed")
	}
}
