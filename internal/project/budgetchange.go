package project

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Budget changes (ADR 0055). Defining, raising and lowering a budget are
// approval steps. A project manager who may decide the step changes the line
// at once; otherwise the change waits as a request, the line stays as it
// was, and the approvers are told. A label or a note needs no approval.

// BudgetChange is a requested change of one budget line.
type BudgetChange struct {
	ID          string      `json:"id"`
	ProjectKey  string      `json:"project_key"`
	ProjectName string      `json:"project_name"`
	LineID      *string     `json:"budget_line_id"`
	Step        string      `json:"step"`   // budget_define, budget_increase, budget_decrease
	Before      *BudgetLine `json:"before"` // nil: a new line
	After       *BudgetLine `json:"after"`  // nil: the line goes away
	Status      string      `json:"status"` // pending, approved, rejected, withdrawn
	RequestedBy *string     `json:"requested_by"`
	RequestedAt time.Time   `json:"requested_at"`
	DecidedBy   *string     `json:"decided_by"`
	DecidedAt   *time.Time  `json:"decided_at"`
	Note        *string     `json:"decision_note"`
	CanDecide   bool        `json:"can_decide"`
	CanWithdraw bool        `json:"can_withdraw"`
	Approvers   []string    `json:"approvers"` // names, while pending
	projectID   string
	requesterID *string
}

type BudgetDecision struct {
	Action string `json:"action"` // approve, reject
	Note   string `json:"note"`   // required to reject
}

// budgetStep tells which approval step a change is; "" = none needed.
func budgetStep(before, after *BudgetLine) string {
	hours := func(l *BudgetLine) float64 {
		if l.Hours == nil {
			return 0
		}
		return *l.Hours
	}
	same := func(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	switch {
	case before == nil:
		return StepBudgetDefine
	case after == nil:
		return StepBudgetDecrease
	case after.Currency != before.Currency:
		return StepBudgetIncrease // the amounts do not compare: the stricter one
	case after.Amount > before.Amount, after.Amount == before.Amount && hours(after) > hours(before):
		return StepBudgetIncrease
	case after.Amount < before.Amount, hours(after) < hours(before):
		return StepBudgetDecrease
	case after.Category != before.Category, !same(after.TravelKind, before.TravelKind), !same(after.WorkItemID, before.WorkItemID):
		return StepBudgetDefine
	}
	return ""
}

// changeBudget runs apply, a change of one line, when the actor may decide
// its step; else it undoes the change and files it as a request. before and
// the line apply returns are nil when the line is new / goes away.
func changeBudget(ctx context.Context, tx pgx.Tx, a Actor, projectID string, before *BudgetLine,
	apply func(tx pgx.Tx) (*BudgetLine, error)) (*BudgetLine, *BudgetChange, error) {
	if before != nil {
		var busy bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM budget_change WHERE budget_line_id = $1 AND status = 'pending')`, before.ID).Scan(&busy); err != nil {
			return nil, nil, err
		}
		if busy {
			return nil, nil, apperr.Conflict("budget_change_pending", "a change of this line is waiting for approval; withdraw or decide it first")
		}
	}
	// The change runs in a savepoint: checked by the same code as a direct
	// one, then kept or rolled back.
	sp, err := tx.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = sp.Rollback(ctx) }()
	after, err := apply(sp)
	if err != nil {
		return nil, nil, err
	}
	step := budgetStep(before, after)
	ok := step == ""
	if !ok {
		// The actor manages the project (callers check). A step left to the
		// project manager needs nobody else, so it does not wait either when a
		// program or portfolio manager makes the change.
		if err := tx.QueryRow(ctx, `SELECT app.can_decide($1, $2, $3) OR 'pm' = ANY (app.approval_levels($1, $3))`,
			projectID, nilIfEmpty(a.UserID), step).Scan(&ok); err != nil {
			return nil, nil, err
		}
	}
	if ok {
		return after, nil, sp.Commit(ctx)
	}
	if err := sp.Rollback(ctx); err != nil {
		return nil, nil, err
	}
	var lineID *string
	if before != nil {
		lineID = &before.ID
	}
	enc := func(l *BudgetLine) (any, error) {
		if l == nil {
			return nil, nil
		}
		return json.Marshal(l)
	}
	b, err := enc(before)
	if err != nil {
		return nil, nil, err
	}
	af, err := enc(after)
	if err != nil {
		return nil, nil, err
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO budget_change (tenant_id, project_id, budget_line_id, step, before, after, requested_by)
		VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $6) RETURNING id`, projectID, lineID, step, b, af, nilIfEmpty(a.UserID)).Scan(&id); err != nil {
		return nil, nil, mapDBError(err)
	}
	c, err := getBudgetChange(ctx, tx, a, id, false)
	if err != nil {
		return nil, nil, err
	}
	if err := audit(ctx, tx, a, "budget_change", id, "request", before, after); err != nil {
		return nil, nil, err
	}
	ap, err := approversOf(ctx, tx, a, projectID, step)
	if err != nil {
		return nil, nil, err
	}
	n := budgetNote("budget_requested", c)
	n.approver = true
	return nil, &c, notify(ctx, tx, a, ap.userIDs, n)
}

// budgetNote words a budget change notification (ADR 0042).
func budgetNote(kind string, c BudgetChange) note {
	l := c.After
	if l == nil {
		l = c.Before
	}
	p := map[string]any{"step": c.Step, "currency": l.Currency}
	if c.Before != nil {
		p["from"], p["from_currency"] = c.Before.Amount, c.Before.Currency
	}
	if c.After != nil {
		p["to"] = c.After.Amount
	}
	n := note{kind: kind, title: clip(c.ProjectKey+" · "+l.Label, 300), projectID: c.projectID, params: p}
	_, n.body = renderNote("tr", kind, n.title, nil, p)
	return n
}

const budgetChangeSelect = `SELECT c.id, p.key, p.name, c.budget_line_id, c.step, c.before, c.after, c.status, ru.display_name, c.requested_at,
		du.display_name, c.decided_at, c.decision_note, c.project_id, c.requested_by,
		c.status = 'pending' AND app.can_decide(c.project_id, $1, c.step)
	FROM budget_change c JOIN project p ON p.id = c.project_id
	LEFT JOIN app_user ru ON ru.id = c.requested_by LEFT JOIN app_user du ON du.id = c.decided_by`

func scanBudgetChange(row pgx.Row) (BudgetChange, error) {
	c := BudgetChange{Approvers: []string{}}
	var before, after []byte
	if err := row.Scan(&c.ID, &c.ProjectKey, &c.ProjectName, &c.LineID, &c.Step, &before, &after, &c.Status, &c.RequestedBy, &c.RequestedAt,
		&c.DecidedBy, &c.DecidedAt, &c.Note, &c.projectID, &c.requesterID, &c.CanDecide); err != nil {
		return c, err
	}
	for _, x := range []struct {
		raw []byte
		to  **BudgetLine
	}{{before, &c.Before}, {after, &c.After}} {
		if x.raw == nil {
			continue
		}
		var l BudgetLine
		if err := json.Unmarshal(x.raw, &l); err != nil {
			return c, err
		}
		*x.to = &l
	}
	return c, nil
}

func getBudgetChange(ctx context.Context, tx pgx.Tx, a Actor, id string, forUpdate bool) (BudgetChange, error) {
	if !uuidRe.MatchString(id) {
		return BudgetChange{}, apperr.NotFound("budget change")
	}
	q := budgetChangeSelect + ` WHERE c.id = $2`
	if forUpdate {
		q += ` FOR UPDATE OF c`
	}
	c, err := scanBudgetChange(tx.QueryRow(ctx, q, nilIfEmpty(a.UserID), id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperr.NotFound("budget change")
	}
	return c, err
}

func queryBudgetChanges(ctx context.Context, tx pgx.Tx, a Actor, where string, args ...any) ([]BudgetChange, error) {
	rows, err := tx.Query(ctx, budgetChangeSelect+where, append([]any{nilIfEmpty(a.UserID)}, args...)...)
	if err != nil {
		return nil, err
	}
	out := []BudgetChange{}
	for rows.Next() {
		c, err := scanBudgetChange(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	rows.Close()
	return out, rows.Err()
}

// ProjectBudgetChanges lists a project's changes: waiting ones first, then
// the latest decided.
func (s *Service) ProjectBudgetChanges(ctx context.Context, a Actor, key string) ([]BudgetChange, error) {
	var out []BudgetChange
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessRead)
		if err != nil {
			return err
		}
		if out, err = queryBudgetChanges(ctx, tx, a, ` WHERE c.project_id = $2
			ORDER BY (c.status = 'pending') DESC, coalesce(c.decided_at, c.requested_at) DESC LIMIT 100`, p.ID); err != nil {
			return err
		}
		names := map[string][]string{}
		for i := range out {
			c := &out[i]
			if c.Status != "pending" {
				continue
			}
			if names[c.Step] == nil {
				ap, err := approversOf(ctx, tx, a, p.ID, c.Step)
				if err != nil {
					return err
				}
				names[c.Step] = ap.Names
			}
			c.Approvers = names[c.Step]
			c.CanWithdraw = p.Access == AccessManage || c.requesterID != nil && *c.requesterID == a.UserID
		}
		return nil
	})
	return out, err
}

// PendingBudgetChanges lists the waiting changes the caller may decide.
func (s *Service) PendingBudgetChanges(ctx context.Context, a Actor) ([]BudgetChange, error) {
	var out []BudgetChange
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		out, err = queryBudgetChanges(ctx, tx, a, ` WHERE c.status = 'pending' AND p.archived_at IS NULL
			AND app.can_decide(c.project_id, $1, c.step) ORDER BY c.requested_at LIMIT 500`)
		return err
	})
	return out, err
}

// DecideBudgetChange approves a change (and makes it) or rejects it.
func (s *Service) DecideBudgetChange(ctx context.Context, a Actor, id string, in BudgetDecision) (BudgetChange, error) {
	reason := trimmed(in.Note)
	status, kind := "approved", "budget_approved"
	switch in.Action {
	case "approve":
	case "reject":
		status, kind = "rejected", "budget_rejected"
		if reason == "" {
			return BudgetChange{}, apperr.Invalid("note", "say why the change is rejected")
		}
	default:
		return BudgetChange{}, apperr.Invalid("action", "approve or reject")
	}
	if len([]rune(reason)) > 2000 {
		return BudgetChange{}, apperr.Invalid("note", "at most 2000 characters")
	}
	var out BudgetChange
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		c, err := getBudgetChange(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		if err := requireDecide(ctx, tx, a, c.projectID, c.Step, "budget change"); err != nil {
			return err
		}
		if c.Status != "pending" {
			return apperr.Conflict("budget_change_decided", "this change is "+c.Status+" already")
		}
		if err := writableProject(ctx, tx, c.projectID); err != nil {
			return err
		}
		lineID := c.LineID
		if in.Action == "approve" {
			switch {
			case c.Before == nil:
				l, err := createBudgetLineTx(ctx, tx, a, c.projectID, c.After.create())
				if err != nil {
					return err
				}
				lineID = &l.ID
			case c.LineID == nil:
				return apperr.Conflict("budget_line_gone", "the budget line no longer exists; reject the change")
			default:
				before, _, err := getBudgetLine(ctx, tx, *c.LineID, true)
				if err != nil {
					return err
				}
				if c.After == nil {
					err = deleteBudgetLineTx(ctx, tx, a, before)
					lineID = nil
				} else {
					_, err = updateBudgetLineTx(ctx, tx, a, before, c.projectID, c.After.patch())
				}
				if err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE budget_change SET status = $2, decided_by = $3, decided_at = now(), decision_note = $4, budget_line_id = $5
			WHERE id = $1`, c.ID, status, nilIfEmpty(a.UserID), nullIfBlank(&reason), lineID); err != nil {
			return err
		}
		if out, err = getBudgetChange(ctx, tx, a, c.ID, false); err != nil {
			return err
		}
		if err := audit(ctx, tx, a, "budget_change", c.ID, in.Action, c, out); err != nil {
			return err
		}
		if c.requesterID == nil {
			return nil
		}
		n := budgetNote(kind, c)
		if in.Action == "reject" {
			n.body = &reason
			n.params["reason"] = reason
		}
		return notify(ctx, tx, a, []string{*c.requesterID}, n)
	})
	return out, err
}

// WithdrawBudgetChange takes a waiting change back (its requester or a
// project manager).
func (s *Service) WithdrawBudgetChange(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		c, err := getBudgetChange(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		need := AccessManage
		if c.requesterID != nil && *c.requesterID == a.UserID {
			need = AccessRead
		}
		if err := requireFor(ctx, tx, a, c.projectID, need, "budget change"); err != nil {
			return err
		}
		if c.Status != "pending" {
			return apperr.Conflict("budget_change_decided", "this change is "+c.Status+" already")
		}
		if _, err := tx.Exec(ctx, `UPDATE budget_change SET status = 'withdrawn', decided_by = $2, decided_at = now() WHERE id = $1`,
			c.ID, nilIfEmpty(a.UserID)); err != nil {
			return err
		}
		return audit(ctx, tx, a, "budget_change", c.ID, "withdraw", c, nil)
	})
}

// create and patch turn a requested line back into the input that makes it.
func (l BudgetLine) create() BudgetLineCreate {
	return BudgetLineCreate{WorkItem: l.WorkItemID, Category: l.Category, TravelKind: l.TravelKind, Label: l.Label,
		Amount: &l.Amount, Hours: l.Hours, Currency: l.Currency, Note: l.Note}
}

func (l BudgetLine) patch() BudgetLinePatch {
	return BudgetLinePatch{WorkItem: optOf(l.WorkItemID), Category: optOf(&l.Category), TravelKind: optOf(l.TravelKind), Label: optOf(&l.Label),
		Amount: optOf(&l.Amount), Hours: optOf(l.Hours), Currency: optOf(&l.Currency), Note: optOf(l.Note)}
}

func optOf[T any](v *T) Opt[T] {
	o := Opt[T]{Set: true}
	if v != nil {
		o.Valid, o.V = true, *v
	}
	return o
}
