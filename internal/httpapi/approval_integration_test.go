package httpapi

import (
	"net/http"
	"slices"
	"testing"
	"time"
)

type ruleResp struct {
	Items []struct {
		Step      string   `json:"step"`
		Levels    []string `json:"levels"`
		Inherited bool     `json:"inherited"`
		Approvers []string `json:"approvers"`
		Fallback  bool     `json:"fallback"`
		CanDecide bool     `json:"can_decide"`
	} `json:"items"`
	CanEdit bool    `json:"can_edit"`
	Program *string `json:"program_manager"`
	Locked  bool    `json:"portfolio_locked"`
}

type changeResp struct {
	ID        string `json:"id"`
	Step      string `json:"step"`
	Status    string `json:"status"`
	CanDecide bool   `json:"can_decide"`
	After     *struct {
		Amount float64 `json:"amount"`
	} `json:"after"`
}

func (c *client) kinds() []string {
	c.e.t.Helper()
	var n struct {
		Items []struct {
			Kind string `json:"kind"`
		} `json:"items"`
	}
	c.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &n)
	var out []string
	for _, x := range n.Items {
		out = append(out, x.Kind)
	}
	return out
}

func rules(kv ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return map[string]any{"rules": m}
}

// approvalWorld: portfolio "P" (manager folio) > program "G" (manager prog) >
// project HPM (manager pm, member dev), and project OTHER of the admin.
type approvalWorld struct {
	e                           *env
	admin, folio, prog, pm, dev *client
	portfolio, program          string
	task                        item
}

func newApprovalWorld(t *testing.T) approvalWorld {
	t.Helper()
	box := make(outbox, 20)
	w := approvalWorld{e: newEnv(t, withOutbox(box))}
	w.admin = w.e.client()
	w.admin.signup("acme")
	var folioID, progID, pmID, devID string
	w.folio, folioID = w.admin.invitee(box, "folio@acme.test", "member")
	w.prog, progID = w.admin.invitee(box, "prog@acme.test", "member")
	w.pm, pmID = w.admin.invitee(box, "pm@acme.test", "pm")
	w.dev, devID = w.admin.invitee(box, "dev@acme.test", "member")
	var f struct{ ID string }
	w.admin.must(http.StatusCreated, "POST", "/api/v1/portfolios", map[string]any{"kind": "portfolio", "name": "P", "owner_id": folioID}, &f)
	w.portfolio = f.ID
	w.admin.must(http.StatusCreated, "POST", "/api/v1/portfolios", map[string]any{"kind": "program", "name": "G", "parent_id": f.ID, "owner_id": progID}, &f)
	w.program = f.ID
	w.admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2026-01-05", "portfolio_id": w.program}, nil)
	w.admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "OTHER", "name": "y"}, nil)
	w.admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+pmID, map[string]any{"role": "pm"}, nil)
	w.admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)
	w.admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A"}, &w.task)
	return w
}

// Program and portfolio managers edit the projects under them, and no others;
// a project manager changes only the projects they are assigned to.
func TestManagersSeeTheirProjects(t *testing.T) {
	w := newApprovalWorld(t)
	for name, c := range map[string]*client{"program": w.prog, "portfolio": w.folio} {
		var l struct {
			Items []struct{ Key, Access string }
		}
		c.must(http.StatusOK, "GET", "/api/v1/projects", nil, &l)
		if len(l.Items) != 1 || l.Items[0].Key != "HPM" || l.Items[0].Access != "manage" {
			t.Fatalf("%s manager's projects: %+v", name, l.Items)
		}
		c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/budget", nil, nil)
		// Budgets are left to the pm by default: their change does not wait.
		c.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"category": "expense", "label": name, "amount": 10}, nil)
		c.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM", map[string]any{"name": name}, nil)
		c.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+w.task.Key, map[string]any{"title": name}, nil)
		var picker struct{ Items []struct{ Key string } }
		c.must(http.StatusOK, "GET", "/api/v1/timesheet/items?q=", nil, &picker)
		if len(picker.Items) != 1 || picker.Items[0].Key != w.task.Key {
			t.Fatalf("%s manager's loggable items: %+v", name, picker.Items)
		}
		if s := c.do("PATCH", "/api/v1/projects/OTHER", map[string]any{"name": "z"}, nil); s != http.StatusNotFound {
			t.Fatalf("%s manager edits another project: %d", name, s)
		}
		if s := c.do("GET", "/api/v1/projects/OTHER", nil, nil); s != http.StatusNotFound {
			t.Fatalf("%s manager sees another project: %d", name, s)
		}
	}
	w.pm.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM", map[string]any{"name": "pm's"}, nil)
	// The pm cannot shut out the manager above them.
	var pf struct {
		Items []struct {
			OwnerID string `json:"owner_id"`
		}
	}
	w.pm.must(http.StatusOK, "GET", "/api/v1/portfolios", nil, &pf)
	for _, p := range pf.Items {
		if s := w.pm.do("PUT", "/api/v1/projects/HPM/blocks/"+p.OwnerID, map[string]any{}, nil); s != http.StatusForbidden {
			t.Fatalf("pm blocks the manager above: %d", s)
		}
	}
	if s := w.pm.do("PATCH", "/api/v1/projects/OTHER", map[string]any{"name": "z"}, nil); s != http.StatusNotFound {
		t.Fatalf("pm edits a project they are not assigned to: %d", s)
	}
	// Only portfolio definers name managers.
	if s := w.pm.do("PATCH", "/api/v1/portfolios/"+w.program, map[string]any{"owner_id": nil}, nil); s != http.StatusForbidden {
		t.Fatalf("pm changes a program manager: %d", s)
	}
	w.admin.must(http.StatusOK, "PATCH", "/api/v1/portfolios/"+w.program, map[string]any{"owner_id": nil}, nil)
	if s := w.prog.do("GET", "/api/v1/projects/HPM", nil, nil); s != http.StatusNotFound {
		t.Fatalf("former program manager still sees the project: %d", s)
	}
}

func TestApprovalRules(t *testing.T) {
	w := newApprovalWorld(t)
	var r ruleResp
	w.pm.must(http.StatusOK, "GET", "/api/v1/projects/HPM/approval-rules", nil, &r)
	if len(r.Items) != 7 || r.CanEdit || r.Locked || r.Program == nil || !r.Items[0].Inherited || !slices.Equal(r.Items[0].Levels, []string{"pm"}) || !r.Items[0].CanDecide {
		t.Fatalf("built-in rules: %+v", r)
	}
	if s := w.pm.do("PUT", "/api/v1/projects/HPM/approval-rules", rules("time", []string{"pm"}), nil); s != http.StatusForbidden {
		t.Fatalf("pm sets rules: %d", s)
	}
	for _, bad := range []map[string]any{rules("lunch", []string{"pm"}), rules("time", []string{}), rules("time", []string{"boss"}), rules("time", []string{"pm", "pm"})} {
		if s := w.admin.do("PUT", "/api/v1/approval-rules", bad, nil); s != http.StatusUnprocessableEntity {
			t.Fatalf("rule %v: %d", bad, s)
		}
	}
	// Default, then the project's own rule, then back to the default.
	w.admin.must(http.StatusOK, "PUT", "/api/v1/approval-rules", rules("time", []string{"portfolio"}), &r)
	w.admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/approval-rules", rules("time", []string{"program"}), &r)
	if r.Items[0].Inherited || !slices.Equal(r.Items[0].Approvers, []string{"prog@acme.test"}) || r.Items[0].Fallback || !r.Locked {
		t.Fatalf("project rule: %+v", r.Items[0])
	}
	// The pm cannot pick another approver by moving the project.
	if s := w.pm.do("PATCH", "/api/v1/projects/HPM", map[string]any{"portfolio_id": w.portfolio}, nil); s != http.StatusForbidden {
		t.Fatalf("pm moves a project whose program manager approves: %d", s)
	}
	w.pm.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM", map[string]any{"portfolio_id": w.program, "name": "same place"}, nil)
	w.admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/approval-rules", rules("time", nil), &r)
	if !r.Items[0].Inherited || !slices.Equal(r.Items[0].Approvers, []string{"folio@acme.test"}) {
		t.Fatalf("back to the default: %+v", r.Items[0])
	}
	// No program manager: the permission holders decide.
	w.admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/approval-rules", rules("time", []string{"program"}), nil)
	w.admin.must(http.StatusOK, "PATCH", "/api/v1/portfolios/"+w.program, map[string]any{"owner_id": nil}, nil)
	w.admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/approval-rules", nil, &r)
	if !r.Items[0].Fallback || len(r.Items[0].Approvers) != 1 {
		t.Fatalf("fallback: %+v", r.Items[0])
	}
}

// Time goes to the program manager, overtime to the permission holders, who
// are told and can approve without managing the project.
func TestApprovalRulesTime(t *testing.T) {
	w := newApprovalWorld(t)
	w.admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/approval-rules", rules("time", []string{"program"}, "overtime", []string{"pmo"}), nil)
	var normal, over struct{ ID string }
	w.dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": w.task.ID, "date": "2026-02-03", "hours": 8}, &normal)
	w.dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": w.task.ID, "date": "2026-02-04", "hours": 10}, &over)
	var sub struct {
		Approvers []struct {
			Step  string
			Names []string
		}
	}
	w.dev.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2026-02-03"}, &sub)
	if len(sub.Approvers) != 2 {
		t.Fatalf("submit: %+v", sub)
	}
	if k := w.prog.kinds(); !slices.Contains(k, "time_submitted") {
		t.Fatalf("program manager not told: %v", k)
	}
	if k := w.pm.kinds(); slices.Contains(k, "time_submitted") {
		t.Fatalf("pm told about time they cannot approve: %v", k)
	}
	if k := w.admin.kinds(); !slices.Contains(k, "time_submitted") {
		t.Fatalf("overtime approver not told: %v", k)
	}
	pending := func(c *client) int {
		var l struct{ Items []any }
		c.must(http.StatusOK, "GET", "/api/v1/time-approvals", nil, &l)
		return len(l.Items)
	}
	if a, b, c := pending(w.prog), pending(w.pm), pending(w.admin); a != 1 || b != 0 || c != 2 {
		t.Fatalf("pending: prog %d pm %d admin %d", a, b, c)
	}
	approve := func(c *client, id string) int {
		return c.do("POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{id}}, nil)
	}
	if s := approve(w.pm, normal.ID); s != http.StatusForbidden {
		t.Fatalf("pm approves: %d", s)
	}
	if s := approve(w.prog, over.ID); s != http.StatusForbidden {
		t.Fatalf("program manager approves overtime: %d", s)
	}
	if s := approve(w.prog, normal.ID); s != http.StatusOK {
		t.Fatalf("program manager approves: %d", s)
	}
}

// A custom role with only the approval permission works in every project
// (it used to need "all projects" as well).
func TestApprovalPermissionAlone(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x"}, nil)
	var a item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A"}, &a)
	var role roleResp
	admin.must(http.StatusCreated, "POST", "/api/v1/roles", map[string]any{"name": "Onaycı",
		"permissions": []string{"screen.my_work", "data.write", "time.approve_all", "billing.approve", "tab.billing"}}, &role)
	fin, _ := admin.invitee(box, "fin@acme.test", role.Key)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/approval-rules", rules("time", []string{"pmo"}), nil)
	dev, devID := admin.invitee(box, "dev@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)
	var en struct{ ID string }
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.ID, "date": "2026-02-03", "hours": 8}, &en)
	dev.must(http.StatusOK, "POST", "/api/v1/timesheet/submit", map[string]any{"week": "2026-02-03"}, nil)
	if k := fin.kinds(); !slices.Contains(k, "time_submitted") {
		t.Fatalf("permission holder not told: %v", k)
	}
	fin.must(http.StatusOK, "POST", "/api/v1/time-approvals", map[string]any{"action": "approve", "ids": []string{en.ID}}, nil)

	due := time.Now().UTC().Format(time.DateOnly)
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/contract", map[string]any{"contract_value": 1000, "currency": "TRY"}, nil)
	var b struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/billings", map[string]any{"name": "Avans", "kind": "advance", "percent": 10, "due_date": due}, &b)
	var l struct {
		Items []struct {
			ID     string
			Amount float64
		}
	}
	fin.must(http.StatusOK, "GET", "/api/v1/billing-approvals", nil, &l)
	if len(l.Items) != 1 || l.Items[0].ID != b.ID || l.Items[0].Amount != 100 {
		t.Fatalf("due billings: %+v", l)
	}
	var pb struct {
		CanManage  bool `json:"can_manage"`
		CanApprove bool `json:"can_approve"`
	}
	fin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/billing", nil, &pb)
	if pb.CanManage || !pb.CanApprove {
		t.Fatalf("billing for its approver: %+v", pb)
	}
	if s := fin.do("DELETE", "/api/v1/billings/"+b.ID, nil, nil); s != http.StatusNotFound {
		t.Fatalf("approver deletes a billing: %d", s)
	}
	if s := dev.do("GET", "/api/v1/projects/HPM/billing", nil, nil); s != http.StatusForbidden {
		t.Fatalf("member reads billing: %d", s)
	}
	if s := dev.do("POST", "/api/v1/billings/"+b.ID+"/approve", map[string]any{}, nil); s != http.StatusForbidden {
		t.Fatalf("member approves a billing: %d", s)
	}
	fin.must(http.StatusOK, "POST", "/api/v1/billings/"+b.ID+"/approve", map[string]any{}, nil)
}

func TestBudgetChanges(t *testing.T) {
	w := newApprovalWorld(t)
	var line struct{ ID string }
	// Built-in rule: the pm changes the budget directly.
	w.pm.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"category": "expense", "label": "Lisans", "amount": 100}, &line)
	path := "/api/v1/budget-lines/" + line.ID
	w.admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/approval-rules",
		rules("budget_define", []string{"program"}, "budget_increase", []string{"portfolio"}, "budget_decrease", []string{"pm"}), nil)

	amount := func() float64 {
		var b budgetResp
		w.pm.must(http.StatusOK, "GET", "/api/v1/projects/HPM/budget", nil, &b)
		return b.Total.Budget
	}
	var c changeResp
	w.pm.must(http.StatusOK, "PATCH", path, map[string]any{"label": "Lisanslar"}, nil) // no approval for a label
	w.pm.must(http.StatusOK, "PATCH", path, map[string]any{"amount": 90}, nil)         // the pm lowers
	w.pm.must(http.StatusAccepted, "PATCH", path, map[string]any{"amount": 250.5}, &c)
	if c.Step != "budget_increase" || c.Status != "pending" || c.CanDecide || c.After.Amount != 250.5 || amount() != 90 {
		t.Fatalf("raise: %+v, budget %v", c, amount())
	}
	var er errResp
	if s := w.pm.do("PATCH", path, map[string]any{"amount": 80}, &er); s != http.StatusConflict || er.Error.Code != "budget_change_pending" {
		t.Fatalf("second change: %d %+v", s, er)
	}
	if k := w.folio.kinds(); !slices.Contains(k, "budget_requested") {
		t.Fatalf("portfolio manager not told: %v", k)
	}
	decide := "/api/v1/budget-changes/" + c.ID + "/decide"
	for _, x := range []*client{w.pm, w.prog} {
		if s := x.do("POST", decide, map[string]any{"action": "approve"}, nil); s != http.StatusForbidden {
			t.Fatalf("wrong approver: %d", s)
		}
	}
	if s := w.folio.do("POST", decide, map[string]any{"action": "reject"}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("reject without a reason: %d", s)
	}
	var inbox struct{ Items []changeResp }
	w.folio.must(http.StatusOK, "GET", "/api/v1/budget-changes", nil, &inbox)
	if len(inbox.Items) != 1 || !inbox.Items[0].CanDecide {
		t.Fatalf("inbox: %+v", inbox)
	}
	w.folio.must(http.StatusOK, "POST", decide, map[string]any{"action": "approve"}, &c)
	if c.Status != "approved" || amount() != 250.5 {
		t.Fatalf("approved: %+v, budget %v", c, amount())
	}
	if s := w.folio.do("POST", decide, map[string]any{"action": "approve"}, nil); s != http.StatusConflict {
		t.Fatalf("twice: %d", s)
	}
	if k := w.pm.kinds(); !slices.Contains(k, "budget_approved") {
		t.Fatalf("requester not told: %v", k)
	}

	// A new line: invalid input is refused at once, a valid one waits.
	if s := w.pm.do("POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"category": "expense", "label": "", "amount": 5}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("invalid new line: %d", s)
	}
	w.pm.must(http.StatusAccepted, "POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"category": "labor", "label": "Geliştirme", "amount": 1000, "hours": 10, "work_item": w.task.Key}, &c)
	w.prog.must(http.StatusOK, "POST", "/api/v1/budget-changes/"+c.ID+"/decide", map[string]any{"action": "reject", "note": "önce teklif"}, &c)
	if c.Status != "rejected" || amount() != 250.5 {
		t.Fatalf("rejected: %+v", c)
	}
	w.pm.must(http.StatusAccepted, "POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"category": "labor", "label": "Geliştirme", "amount": 1000, "hours": 10, "work_item": w.task.Key}, &c)
	w.pm.must(http.StatusNoContent, "POST", "/api/v1/budget-changes/"+c.ID+"/withdraw", nil, nil)
	w.pm.must(http.StatusAccepted, "POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"category": "labor", "label": "Geliştirme", "amount": 1000, "hours": 10, "work_item": w.task.Key}, &c)
	w.prog.must(http.StatusOK, "POST", "/api/v1/budget-changes/"+c.ID+"/decide", map[string]any{"action": "approve"}, nil)
	if amount() != 1250.5 {
		t.Fatalf("new line approved: %v", amount())
	}
	// Permission holders change directly; removing a line is lowering.
	w.admin.must(http.StatusOK, "PATCH", path, map[string]any{"amount": 300}, nil)
	w.admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/approval-rules", rules("budget_decrease", []string{"program"}), nil)
	w.pm.must(http.StatusAccepted, "DELETE", path, nil, &c)
	if c.Step != "budget_decrease" || c.After != nil {
		t.Fatalf("delete: %+v", c)
	}
	w.prog.must(http.StatusOK, "POST", "/api/v1/budget-changes/"+c.ID+"/decide", map[string]any{"action": "approve"}, nil)
	if amount() != 1000 {
		t.Fatalf("line removed: %v", amount())
	}
	// Other tenants see nothing.
	other := w.e.client()
	other.signup("globex")
	if s := other.do("POST", "/api/v1/budget-changes/"+c.ID+"/withdraw", nil, nil); s != http.StatusNotFound {
		t.Fatalf("other tenant: %d", s)
	}
}

func TestProjectPeriods(t *testing.T) {
	w := newApprovalWorld(t)
	var other item
	w.admin.must(http.StatusCreated, "POST", "/api/v1/projects/OTHER/work-items", map[string]any{"type": "task", "title": "B"}, &other)
	entry := func(c *client, it item, day string, want int) string {
		t.Helper()
		var e struct{ ID string }
		c.must(want, "POST", "/api/v1/time-entries", map[string]any{"work_item": it.ID, "date": day, "hours": 6}, &e)
		return e.ID
	}
	open := entry(w.admin, w.task, "2026-02-03", http.StatusCreated)
	const closePath, reopenPath = "/api/v1/projects/HPM/time-periods/2026-02/close", "/api/v1/projects/HPM/time-periods/2026-02/reopen"
	if s := w.pm.do("POST", closePath, map[string]any{}, nil); s != http.StatusForbidden {
		t.Fatalf("pm closes under the built-in rule: %d", s)
	}
	w.admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/approval-rules", rules("period", []string{"pm"}), nil)
	var er errResp
	if s := w.pm.do("POST", closePath, map[string]any{}, &er); s != http.StatusConflict || er.Error.Code != "period_has_open_time" {
		t.Fatalf("open time: %d %+v", s, er)
	}
	if s := w.prog.do("POST", closePath, map[string]any{"force": true}, nil); s != http.StatusForbidden {
		t.Fatalf("program manager closes: %d", s)
	}
	w.pm.must(http.StatusNoContent, "POST", closePath, map[string]any{"force": true}, nil)
	if s := w.dev.do("POST", "/api/v1/time-entries", map[string]any{"work_item": w.task.ID, "date": "2026-02-10", "hours": 1}, &er); s != http.StatusConflict || er.Error.Code != "period_closed" {
		t.Fatalf("time in the closed month: %d %+v", s, er)
	}
	if s := w.admin.do("DELETE", "/api/v1/time-entries/"+open, nil, &er); s != http.StatusConflict {
		t.Fatalf("delete in the closed month: %d", s)
	}
	// The other project stays open, also on a day whose closed-project draft
	// would otherwise be split again (6 + 6 hours: overtime).
	entry(w.admin, other, "2026-02-03", http.StatusCreated)
	entry(w.dev, w.task, "2026-03-03", http.StatusCreated)

	var pp struct {
		CanClose bool `json:"can_close"`
		Months   []struct {
			Month     string
			Closed    bool
			OrgClosed bool `json:"org_closed"`
			Draft     int
		}
	}
	w.prog.must(http.StatusOK, "GET", "/api/v1/projects/HPM/time-periods?year=2026", nil, &pp)
	if pp.CanClose || len(pp.Months) != 12 || !pp.Months[1].Closed || pp.Months[1].Draft != 1 || pp.Months[2].Closed {
		t.Fatalf("months: %+v", pp)
	}
	var org struct {
		Months []struct {
			Projects       int
			ProjectsClosed int `json:"projects_closed"`
			Closed         bool
		}
	}
	w.admin.must(http.StatusOK, "GET", "/api/v1/time-periods?year=2026", nil, &org)
	if m := org.Months[1]; m.Projects != 2 || m.ProjectsClosed != 1 || m.Closed {
		t.Fatalf("organization month: %+v", m)
	}
	var sheet struct {
		Closed []bool
		Rows   []struct {
			ProjectKey string `json:"project_key"`
			Closed     []bool
		}
	}
	w.admin.must(http.StatusOK, "GET", "/api/v1/timesheet?week=2026-02-03", nil, &sheet)
	for _, r := range sheet.Rows {
		if r.Closed[1] != (r.ProjectKey == "HPM") {
			t.Fatalf("row %s closed: %v", r.ProjectKey, r.Closed)
		}
	}
	if sheet.Closed[1] {
		t.Fatal("the organization's month is open")
	}
	if s := w.pm.do("POST", reopenPath, map[string]any{"reason": "x"}, nil); s != http.StatusForbidden {
		t.Fatalf("pm reopens: %d", s)
	}
	w.admin.must(http.StatusNoContent, "POST", reopenPath, map[string]any{"reason": "eksik kayıt"}, nil)
	entry(w.dev, w.task, "2026-02-10", http.StatusCreated)
}
