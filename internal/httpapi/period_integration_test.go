package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Month-end close of time entry (FR-506, ADR 0043): a closed month takes no
// new, changed, submitted or decided time until an admin reopens it; the
// policy closes the previous month by itself.
func TestTimePeriodClose(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "Hybrid", "start_date": "2025-09-01"}, nil)
	var a item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "Login page"}, &a)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)

	type entry struct{ ID string }
	var e1, e2, e3 entry
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2025-09-30", "hours": 4}, &e1)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2025-10-01", "hours": 3}, &e2)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2025-09-29", "hours": 1}, &e3)
	dev.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2025-09-29"}, nil)
	admin.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{e1.ID}}, nil)

	var er errResp
	if s := admin.do("POST", "/api/v1/time-periods/2025-09/close", map[string]any{}, &er); s != http.StatusConflict || er.Error.Code != "period_has_open_time" {
		t.Fatalf("close with a submitted entry: %d %+v", s, er)
	}
	if s := dev.do("POST", "/api/v1/time-periods/2025-09/close", map[string]any{"force": true}, nil); s != http.StatusForbidden {
		t.Fatalf("members cannot close: %d", s)
	}
	cur := time.Now().UTC().Format("2006-01")
	if s := admin.do("POST", "/api/v1/time-periods/"+cur+"/close", map[string]any{"force": true}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("the running month cannot close: %d", s)
	}
	admin.must(http.StatusNoContent, "POST", "/api/v1/time-periods/2025-09/close", map[string]any{"force": true}, nil)
	if s := admin.do("POST", "/api/v1/time-periods/2025-09/close", map[string]any{"force": true}, &er); s != http.StatusConflict || er.Error.Code != "period_closed" {
		t.Fatalf("close twice: %d %+v", s, er)
	}

	// Nothing in September moves; October does.
	if s := admin.do("POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{e3.ID}}, &er); s != http.StatusConflict || er.Error.Code != "period_closed" {
		t.Fatalf("approve in a closed month: %d %+v", s, er)
	}
	admin.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{e2.ID}}, nil)
	if s := dev.do("POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2025-09-28", "hours": 1}, &er); s != http.StatusConflict || er.Error.Code != "period_closed" {
		t.Fatalf("log into a closed month: %d %+v", s, er)
	}
	var sheet struct {
		Closed []bool `json:"closed"`
	}
	dev.must(http.StatusOK, "GET", "/api/v1/timesheet?week=2025-10-01", nil, &sheet)
	if len(sheet.Closed) != 7 || !sheet.Closed[0] || !sheet.Closed[1] || sheet.Closed[2] {
		t.Fatalf("closed days of the week 29.09-05.10: %v", sheet.Closed)
	}
	// The database refuses too (safety net under the service checks).
	owner, err := pgx.Connect(context.Background(), e.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close(context.Background())
	if _, err := owner.Exec(context.Background(), `UPDATE time_entry SET note = 'x' WHERE id = $1`, e3.ID); err == nil {
		t.Fatal("trigger let a closed month change")
	}

	type month struct {
		Month     string  `json:"month"`
		Closed    bool    `json:"closed"`
		Ended     bool    `json:"ended"`
		ClosedBy  *string `json:"closed_by"`
		Auto      bool    `json:"auto"`
		Submitted int     `json:"submitted"`
		Approved  int     `json:"approved"`
		Hours     float64 `json:"hours"`
	}
	var ps struct {
		Year   int `json:"year"`
		Policy struct {
			AutoCloseDay *int `json:"auto_close_day"`
		} `json:"policy"`
		Months []month `json:"months"`
	}
	if s := dev.do("GET", "/api/v1/time-periods?year=2025", nil, nil); s != http.StatusForbidden {
		t.Fatalf("members do not list periods: %d", s)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/time-periods?year=2025", nil, &ps)
	sep := ps.Months[8]
	if len(ps.Months) != 12 || sep.Month != "2025-09" || !sep.Closed || !sep.Ended || sep.Auto || sep.ClosedBy == nil ||
		sep.Approved != 1 || sep.Submitted != 1 || sep.Hours != 5 || ps.Months[9].Closed {
		t.Fatalf("periods: %+v", ps.Months)
	}

	// Reopen: admins only, with a reason; then the approval goes through.
	if s := dev.do("POST", "/api/v1/time-periods/2025-09/reopen", map[string]any{"reason": "fix"}, nil); s != http.StatusForbidden {
		t.Fatalf("members cannot reopen: %d", s)
	}
	if s := admin.do("POST", "/api/v1/time-periods/2025-09/reopen", map[string]any{"reason": " "}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("reopen without a reason: %d", s)
	}
	admin.must(http.StatusNoContent, "POST", "/api/v1/time-periods/2025-09/reopen", map[string]any{"reason": "Late approval"}, nil)
	admin.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{e3.ID}}, nil)

	// Policy: on the 5th the previous month closes by itself, once, and
	// never a month someone already reopened.
	if s := dev.do("PUT", "/api/v1/time-policy", map[string]any{"auto_close_day": 5}, nil); s != http.StatusForbidden {
		t.Fatalf("members cannot change the policy: %d", s)
	}
	if s := admin.do("PUT", "/api/v1/time-policy", map[string]any{"auto_close_day": 29}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("day 29: %d", s)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/time-policy", map[string]any{"auto_close_day": 5}, nil)
	var pol struct {
		AutoCloseDay *int `json:"auto_close_day"`
	}
	dev.must(http.StatusOK, "GET", "/api/v1/time-policy", nil, &pol)
	if pol.AutoCloseDay == nil || *pol.AutoCloseDay != 5 {
		t.Fatalf("policy: %+v", pol)
	}
	svc := &project.Service{Pool: e.pool}
	ctx := context.Background()
	if _, err := svc.RunReminders(ctx, time.Date(2025, 10, 6, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunReminders(ctx, time.Date(2025, 11, 4, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/time-periods?year=2025", nil, &ps)
	if ps.Months[8].Closed || ps.Months[9].Closed {
		t.Fatalf("reopened September stays open; October waits for the 5th: %+v", ps.Months[8:10])
	}
	if _, err := svc.RunReminders(ctx, time.Date(2025, 11, 5, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/time-periods?year=2025", nil, &ps)
	if oct := ps.Months[9]; !oct.Closed || !oct.Auto || oct.ClosedBy != nil || ps.Policy.AutoCloseDay == nil {
		t.Fatalf("October closed by the system: %+v", ps)
	}
}
