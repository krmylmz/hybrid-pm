package project

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Budgets (FR-602) and budget vs planned vs actual (FR-604), ADR 0018.
//
//   - A budget line belongs to the project or to one of its work items
//     (usually a phase). Lines add up: a work item's budget is its own lines
//     plus those of its subtree; the project's budget is every line.
//   - Labor lines have an amount and optionally hours; expense lines
//     (travel, licences, subcontracting) have an amount only.
//   - Planned = planned labor cost and hours of the current plan (FR-603).
//   - Actual = approved time: hours, and the cost snapshotted on each entry.
//     Actual expense = the project's other actual costs (cost_entry, ADR
//     0045 and 0050); a travel cost of a trip on a work item counts there.
//   - Everything is shown in the project currency. A line in another
//     currency is converted with the manual FX rate on or before the "as of"
//     day (today); time at the rate on or before its entry day. A missing FX
//     rate leaves the amount out, adds a warning and marks the figures
//     incomplete, never counted as 0 silently.
//   - Thresholds (percent of budget, per project): planned or actual labor
//     cost or hours at or above warn_pct is amber, at or above alert_pct red.

// BudgetLine is one budget line, as entered.
type BudgetLine struct {
	ID            string    `json:"id"`
	WorkItemID    *string   `json:"work_item_id"` // nil: the whole project
	WorkItemKey   *string   `json:"work_item_key"`
	WorkItemTitle *string   `json:"work_item_title"`
	Category      string    `json:"category"`    // labor, expense
	TravelKind    *string   `json:"travel_kind"` // expense lines of the travel budget (TravelKinds)
	Label         string    `json:"label"`
	Amount        float64   `json:"amount"`
	Hours         *float64  `json:"hours"` // labor only
	Currency      string    `json:"currency"`
	Note          *string   `json:"note"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type BudgetLineCreate struct {
	WorkItem   *string  `json:"work_item"` // id or key; nil = project level
	Category   string   `json:"category"`
	TravelKind *string  `json:"travel_kind"`
	Label      string   `json:"label"`
	Amount     *float64 `json:"amount"`
	Hours      *float64 `json:"hours"`
	Currency   string   `json:"currency"` // default: the project currency
	Note       *string  `json:"note"`
}

type BudgetLinePatch struct {
	WorkItem   Opt[string]  `json:"work_item"`
	Category   Opt[string]  `json:"category"`
	TravelKind Opt[string]  `json:"travel_kind"`
	Label      Opt[string]  `json:"label"`
	Amount     Opt[float64] `json:"amount"`
	Hours      Opt[float64] `json:"hours"`
	Currency   Opt[string]  `json:"currency"`
	Note       Opt[string]  `json:"note"`
}

// BudgetSettings are a project's variance thresholds in percent of budget.
type BudgetSettings struct {
	WarnPct  *int `json:"warn_pct"`
	AlertPct *int `json:"alert_pct"`
}

// BudgetFigures compares a budget with the plan and with actual time.
// Amounts are in the project currency.
type BudgetFigures struct {
	LaborBudget      float64  `json:"labor_budget"`
	LaborBudgetHours float64  `json:"labor_budget_hours"`
	ExpenseBudget    float64  `json:"expense_budget"`
	Budget           float64  `json:"budget"` // labor + expense
	PlannedCost      float64  `json:"planned_cost"`
	PlannedHours     float64  `json:"planned_hours"`
	ActualCost       float64  `json:"actual_cost"`
	ActualHours      float64  `json:"actual_hours"`
	ActualExpense    float64  `json:"actual_expense"` // other actual costs (cost_entry)
	Remaining        float64  `json:"remaining"`      // budget - actual
	PlanVariance     float64  `json:"plan_variance"`  // budget - planned (negative: over budget)
	PlannedPct       *float64 `json:"planned_pct"`    // planned labor cost / labor budget
	ActualPct        *float64 `json:"actual_pct"`     // actual labor cost / labor budget
	PlannedHoursPct  *float64 `json:"planned_hours_pct"`
	ActualHoursPct   *float64 `json:"actual_hours_pct"`
	// Level: none (no budget), green, amber (warn threshold), red (alert).
	Level    string   `json:"level"`
	Warnings []string `json:"warnings,omitempty"`
}

// BudgetRow is the comparison for one work item that has budget lines on
// it or below it.
type BudgetRow struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	WBS   string `json:"wbs"`
	Title string `json:"title"`
	Type  string `json:"type"`
	BudgetFigures
}

// ProjectBudget is a project's budget lines and the comparison.
type ProjectBudget struct {
	ProjectKey string         `json:"project_key"`
	Currency   string         `json:"currency"`
	AsOf       string         `json:"as_of"`
	WarnPct    int            `json:"warn_pct"`
	AlertPct   int            `json:"alert_pct"`
	Lines      []BudgetLine   `json:"lines"`
	Total      BudgetFigures  `json:"total"`
	Items      []BudgetRow    `json:"items"`
	Travel     *TravelSummary `json:"travel"` // nil: no travel budget, trips or costs
	// Complete is false when an amount was left out for a missing FX rate
	// or a cost rate (planned or actual).
	Complete bool     `json:"complete"`
	Warnings []string `json:"warnings,omitempty"`
}

// budgetLineIn is a line converted to the project currency.
type budgetLineIn struct {
	itemID   string // "" = project level
	category string
	amount   float64
	hours    float64
}

// actualIn is approved time or another actual cost on one item ("" =
// project level), project currency.
type actualIn struct {
	itemID  string
	hours   float64
	cost    float64
	expense float64
}

func pct(a, b float64) *float64 {
	if b <= 0 {
		return nil
	}
	v := math.Round(a/b*1000) / 10
	return &v
}

// finish derives the remaining figures, percentages and threshold level.
func (f *BudgetFigures) finish(warn, alert int) {
	for _, v := range []*float64{&f.LaborBudget, &f.LaborBudgetHours, &f.ExpenseBudget, &f.PlannedCost,
		&f.PlannedHours, &f.ActualCost, &f.ActualHours, &f.ActualExpense} {
		*v = round2(*v)
	}
	f.Budget = round2(f.LaborBudget + f.ExpenseBudget)
	f.Remaining = round2(f.Budget - f.ActualCost - f.ActualExpense)
	f.PlanVariance = round2(f.Budget - f.PlannedCost)
	f.PlannedPct, f.ActualPct = pct(f.PlannedCost, f.LaborBudget), pct(f.ActualCost, f.LaborBudget)
	f.PlannedHoursPct, f.ActualHoursPct = pct(f.PlannedHours, f.LaborBudgetHours), pct(f.ActualHours, f.LaborBudgetHours)
	if f.Budget <= 0 && f.LaborBudgetHours <= 0 {
		f.Level = "none"
		if f.PlannedCost > 0 || f.ActualCost > 0 {
			f.Warnings = append(f.Warnings, "labor cost is planned or spent but there is no budget")
		}
		return
	}
	worst := 0.0
	for _, p := range []*float64{f.PlannedPct, f.ActualPct, f.PlannedHoursPct, f.ActualHoursPct} {
		if p != nil && *p > worst {
			worst = *p
		}
	}
	if f.LaborBudget <= 0 && (f.PlannedCost > 0 || f.ActualCost > 0) {
		f.Warnings = append(f.Warnings, "labor cost is planned or spent but there is no labor budget")
		worst = math.Inf(1)
	}
	switch {
	case worst >= float64(alert):
		f.Level = "red"
	case worst >= float64(warn):
		f.Level = "amber"
	default:
		f.Level = "green"
	}
	if f.PlannedPct != nil && *f.PlannedPct >= float64(warn) {
		f.Warnings = append(f.Warnings, "planned labor cost is at "+fmtPct(*f.PlannedPct)+" of the labor budget")
	}
	if f.ActualPct != nil && *f.ActualPct >= float64(warn) {
		f.Warnings = append(f.Warnings, "actual labor cost is at "+fmtPct(*f.ActualPct)+" of the labor budget")
	}
	if f.PlannedHoursPct != nil && *f.PlannedHoursPct >= float64(warn) {
		f.Warnings = append(f.Warnings, "planned hours are at "+fmtPct(*f.PlannedHoursPct)+" of the budgeted hours")
	}
	if f.ActualHoursPct != nil && *f.ActualHoursPct >= float64(warn) {
		f.Warnings = append(f.Warnings, "actual hours are at "+fmtPct(*f.ActualHoursPct)+" of the budgeted hours")
	}
}

func fmtPct(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + " %" }

// computeBudget is the pure part of the comparison. items are the live work
// items in tree order; costs is the planned cost of the same plan. Lines and
// actuals on items not in items (deleted) count at project level only.
func computeBudget(items []WorkItem, costs ProjectCosts, lines []budgetLineIn, actuals []actualIn, warn, alert int) (BudgetFigures, []BudgetRow) {
	idx := make(map[string]int, len(items))
	for i, w := range items {
		idx[w.ID] = i
	}
	figs := make([]BudgetFigures, len(items))
	budgeted := make([]bool, len(items))
	var total BudgetFigures
	for _, l := range lines {
		add := func(f *BudgetFigures) {
			if l.category == "labor" {
				f.LaborBudget += l.amount
				f.LaborBudgetHours += l.hours
			} else {
				f.ExpenseBudget += l.amount
			}
		}
		add(&total)
		if i, ok := idx[l.itemID]; ok {
			add(&figs[i])
			budgeted[i] = true
		}
	}
	for _, ac := range actuals {
		total.ActualHours += ac.hours
		total.ActualCost += ac.cost
		total.ActualExpense += ac.expense
		if i, ok := idx[ac.itemID]; ok {
			figs[i].ActualHours += ac.hours
			figs[i].ActualCost += ac.cost
			figs[i].ActualExpense += ac.expense
		}
	}
	// Planned figures already include the subtree.
	byID := make(map[string]CostItem, len(costs.Items))
	for _, c := range costs.Items {
		byID[c.ID] = c
	}
	total.PlannedCost, total.PlannedHours = costs.PlannedCost, costs.PlannedHours
	// Roll budgets and actuals up: children come after parents in tree order.
	for i := len(items) - 1; i >= 0; i-- {
		if p := items[i].ParentID; p != nil {
			if j, ok := idx[*p]; ok {
				f, pf := &figs[i], &figs[j]
				pf.LaborBudget += f.LaborBudget
				pf.LaborBudgetHours += f.LaborBudgetHours
				pf.ExpenseBudget += f.ExpenseBudget
				pf.ActualHours += f.ActualHours
				pf.ActualCost += f.ActualCost
				pf.ActualExpense += f.ActualExpense
				budgeted[j] = budgeted[j] || budgeted[i]
			}
		}
	}
	rows := []BudgetRow{}
	for i, w := range items {
		if !budgeted[i] {
			continue
		}
		f := figs[i]
		c := byID[w.ID]
		f.PlannedCost, f.PlannedHours = c.PlannedCost, c.PlannedHours
		f.finish(warn, alert)
		rows = append(rows, BudgetRow{ID: w.ID, Key: w.Key, WBS: w.WBS, Title: w.Title, Type: w.Type, BudgetFigures: f})
	}
	total.finish(warn, alert)
	return total, rows
}

const budgetLineCols = `b.id, b.work_item_id, CASE WHEN w.id IS NULL THEN NULL ELSE p.key || '-' || w.seq END, w.title,
	b.category, b.travel_kind, b.label, b.amount::float8, b.hours::float8, b.currency, b.note, b.updated_at`

const budgetLineFrom = ` FROM budget_line b JOIN project p ON p.id = b.project_id
	LEFT JOIN work_item w ON w.id = b.work_item_id AND w.deleted_at IS NULL`

func scanBudgetLine(row pgx.Row) (BudgetLine, error) {
	var l BudgetLine
	err := row.Scan(&l.ID, &l.WorkItemID, &l.WorkItemKey, &l.WorkItemTitle, &l.Category, &l.TravelKind, &l.Label,
		&l.Amount, &l.Hours, &l.Currency, &l.Note, &l.UpdatedAt)
	return l, err
}

// getBudgetLine loads a line and its project id.
func getBudgetLine(ctx context.Context, tx pgx.Tx, id string, forUpdate bool) (BudgetLine, string, error) {
	if !uuidRe.MatchString(id) {
		return BudgetLine{}, "", apperr.NotFound("budget line")
	}
	q := `SELECT ` + budgetLineCols + `, b.project_id` + budgetLineFrom + ` WHERE b.id = $1`
	if forUpdate {
		q += ` FOR UPDATE OF b`
	}
	var l BudgetLine
	var projectID string
	err := tx.QueryRow(ctx, q, id).Scan(&l.ID, &l.WorkItemID, &l.WorkItemKey, &l.WorkItemTitle, &l.Category, &l.TravelKind, &l.Label,
		&l.Amount, &l.Hours, &l.Currency, &l.Note, &l.UpdatedAt, &projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, "", apperr.NotFound("budget line")
	}
	return l, projectID, err
}

func loadBudgetLines(ctx context.Context, tx pgx.Tx, projectID string) ([]BudgetLine, error) {
	rows, err := tx.Query(ctx, `SELECT `+budgetLineCols+budgetLineFrom+` WHERE b.project_id = $1
		ORDER BY b.work_item_id IS NOT NULL, w.path, b.category DESC, lower(b.label), b.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BudgetLine{}
	for rows.Next() {
		l, err := scanBudgetLine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// budgetItem resolves a work item reference to an item of the project.
func budgetItem(ctx context.Context, tx pgx.Tx, projectID, ref string) (string, error) {
	w, err := getItem(ctx, tx, ref, false)
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound || err == nil && w.projectID != projectID {
		return "", apperr.Invalid("work_item", "not a work item of this project")
	}
	if err != nil {
		return "", err
	}
	return w.ID, nil
}

func validBudgetLabel(s string) (string, error) {
	s = trimmed(s)
	if s == "" || len(s) > 200 {
		return "", apperr.Invalid("label", "required, at most 200 characters")
	}
	return s, nil
}

func validAmount(field string, v float64) error {
	if v < 0 || v > 999999999999 || math.IsNaN(v) {
		return apperr.Invalid(field, "must be between 0 and 999999999999")
	}
	return nil
}

// manageBudget loads a project the actor manages and that is not archived.
func manageBudget(ctx context.Context, tx pgx.Tx, a Actor, projectID string) error {
	if err := requireFor(ctx, tx, a, projectID, AccessManage, "budget line"); err != nil {
		return err
	}
	return writableProject(ctx, tx, projectID)
}

// ProjectBudget returns the budget lines and the budget vs planned vs actual
// comparison for the project and its budgeted work items.
func (s *Service) ProjectBudget(ctx context.Context, a Actor, projectKey string) (ProjectBudget, error) {
	asOf := time.Now().UTC().Format(time.DateOnly)
	var out ProjectBudget
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		out = ProjectBudget{ProjectKey: p.Key, Currency: p.Currency, AsOf: asOf, Complete: true}
		if err := tx.QueryRow(ctx, `SELECT budget_warn_pct, budget_alert_pct FROM project WHERE id = $1`, p.ID).
			Scan(&out.WarnPct, &out.AlertPct); err != nil {
			return err
		}
		if out.Lines, err = loadBudgetLines(ctx, tx, p.ID); err != nil {
			return err
		}
		fx, err := loadFX(ctx, tx, p.Currency)
		if err != nil {
			return err
		}
		conv := costInputs{fx: fx}
		var lines []budgetLineIn
		for _, l := range out.Lines {
			rate, ok := conv.fxOn(l.Currency, p.Currency, asOf)
			if !ok {
				out.Complete = false
				out.Warnings = append(out.Warnings, "no exchange rate "+l.Currency+"->"+p.Currency+" on or before "+asOf+
					"; budget line \""+l.Label+"\" is left out")
				continue
			}
			in := budgetLineIn{category: l.Category, amount: l.Amount * rate}
			if l.Hours != nil {
				in.hours = *l.Hours
			}
			if l.WorkItemID != nil {
				in.itemID = *l.WorkItemID
				if l.WorkItemKey == nil {
					out.Warnings = append(out.Warnings, "budget line \""+l.Label+"\" is on a deleted work item; it counts for the project only")
				}
			}
			lines = append(lines, in)
		}
		costs, err := costsOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if !costs.Complete {
			out.Complete = false
			out.Warnings = append(out.Warnings, "some planned labor has no cost rate or FX rate; planned cost is incomplete (see the cost tab)")
		}
		actuals, warn, err := loadBudgetActuals(ctx, tx, p, conv)
		if err != nil {
			return err
		}
		if len(warn) > 0 {
			out.Complete = false
			out.Warnings = append(out.Warnings, warn...)
		}
		tr, err := loadTravel(ctx, tx, p, conv, out.Lines, asOf, out.WarnPct, out.AlertPct)
		if err != nil {
			return err
		}
		actuals = append(actuals, tr.expenses...)
		if len(tr.costWarnings) > 0 {
			out.Complete = false
			out.Warnings = append(out.Warnings, tr.costWarnings...)
		}
		if tr.used() {
			out.Travel = &tr.TravelSummary
		}
		items, err := loadTree(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		out.Total, out.Items = computeBudget(items, costs, lines, actuals, out.WarnPct, out.AlertPct)
		return nil
	})
	return out, err
}

// loadBudgetActuals reads approved time of the project (all dates) in the
// project currency. Hours always count; cost only when it was recorded and
// can be converted.
func loadBudgetActuals(ctx context.Context, tx pgx.Tx, p Project, conv costInputs) ([]actualIn, []string, error) {
	rows, err := tx.Query(ctx, `SELECT t.work_item_id, to_char(t.entry_date, 'YYYY-MM-DD'), t.hours::float8,
			t.cost_amount::float8, t.currency
		FROM time_entry t JOIN work_item w ON w.id = t.work_item_id
		WHERE w.project_id = $1 AND t.status = 'approved'`, p.ID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []actualIn
	noCost, noFX := 0, map[string]bool{}
	for rows.Next() {
		var id, day string
		var hours float64
		var amount *float64
		var cur *string
		if err := rows.Scan(&id, &day, &hours, &amount, &cur); err != nil {
			return nil, nil, err
		}
		ac := actualIn{itemID: id, hours: hours}
		switch {
		case amount == nil || cur == nil:
			noCost++
		default:
			if rate, ok := conv.fxOn(*cur, p.Currency, day); ok {
				ac.cost = *amount * rate
			} else {
				noFX[*cur+"->"+p.Currency] = true
			}
		}
		out = append(out, ac)
	}
	var warn []string
	if noCost > 0 {
		warn = append(warn, strconv.Itoa(noCost)+" approved time entries have no recorded cost; their hours count, their cost does not")
	}
	for pair := range noFX {
		warn = append(warn, "no exchange rate "+pair+" for some approved time; its cost is left out")
	}
	return out, warn, rows.Err()
}

// checked validates a new line.
func (in BudgetLineCreate) checked() (BudgetLineCreate, error) {
	if in.Category != "labor" && in.Category != "expense" {
		return in, apperr.Invalid("category", "labor or expense")
	}
	label, err := validBudgetLabel(in.Label)
	if err != nil {
		return in, err
	}
	in.Label = label
	if in.Amount == nil {
		return in, apperr.Invalid("amount", "required")
	}
	if err := validAmount("amount", *in.Amount); err != nil {
		return in, err
	}
	if in.Hours != nil {
		if in.Category != "labor" {
			return in, apperr.Invalid("hours", "only labor lines have hours")
		}
		if err := validAmount("hours", *in.Hours); err != nil {
			return in, err
		}
	}
	if in.TravelKind != nil {
		if err := checkLineTravel(in.Category, *in.TravelKind); err != nil {
			return in, err
		}
	}
	if in.Currency != "" && !currencyRe.MatchString(in.Currency) {
		return in, apperr.Invalid("currency", "must be an ISO 4217 code such as EUR")
	}
	return in, nil
}

// CreateBudgetLine adds a budget line to a project (project managers), or
// files the request when the step is someone else's to approve.
func (s *Service) CreateBudgetLine(ctx context.Context, a Actor, projectKey string, in BudgetLineCreate) (*BudgetLine, *BudgetChange, error) {
	in, err := in.checked()
	if err != nil {
		return nil, nil, err
	}
	var l *BudgetLine
	var c *BudgetChange
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := getProject(ctx, tx, projectKey)
		if err != nil {
			return err
		}
		if err := manageBudget(ctx, tx, a, p.ID); err != nil {
			return err
		}
		l, c, err = changeBudget(ctx, tx, a, p.ID, nil, func(tx pgx.Tx) (*BudgetLine, error) {
			l, err := createBudgetLineTx(ctx, tx, a, p.ID, in)
			return &l, err
		})
		return err
	})
	return l, c, err
}

func createBudgetLineTx(ctx context.Context, tx pgx.Tx, a Actor, projectID string, in BudgetLineCreate) (BudgetLine, error) {
	var l BudgetLine
	var itemID *string
	if in.WorkItem != nil && *in.WorkItem != "" {
		id, err := budgetItem(ctx, tx, projectID, *in.WorkItem)
		if err != nil {
			return l, err
		}
		itemID = &id
	}
	cur := in.Currency
	if cur == "" {
		if err := tx.QueryRow(ctx, `SELECT currency FROM project WHERE id = $1`, projectID).Scan(&cur); err != nil {
			return l, err
		}
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO budget_line (tenant_id, project_id, work_item_id, category, label,
			amount, hours, currency, note, travel_kind)
		VALUES (app.current_tenant(), $1, $2, $3, $4, round($5::numeric, 2), round($6::numeric, 2), $7, $8, $9) RETURNING id`,
		projectID, itemID, in.Category, in.Label, *in.Amount, in.Hours, cur, nullIfBlank(in.Note), in.TravelKind).Scan(&id); err != nil {
		return l, mapDBError(err)
	}
	l, _, err := getBudgetLine(ctx, tx, id, false)
	if err != nil {
		return l, err
	}
	return l, audit(ctx, tx, a, "budget_line", l.ID, "create", nil, l)
}

// UpdateBudgetLine changes a budget line (project managers), or files the
// request when the step is someone else's to approve.
func (s *Service) UpdateBudgetLine(ctx context.Context, a Actor, id string, in BudgetLinePatch) (*BudgetLine, *BudgetChange, error) {
	var l *BudgetLine
	var c *BudgetChange
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, projectID, err := getBudgetLine(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := manageBudget(ctx, tx, a, projectID); err != nil {
			return err
		}
		l, c, err = changeBudget(ctx, tx, a, projectID, &before, func(tx pgx.Tx) (*BudgetLine, error) {
			l, err := updateBudgetLineTx(ctx, tx, a, before, projectID, in)
			return &l, err
		})
		return err
	})
	return l, c, err
}

func updateBudgetLineTx(ctx context.Context, tx pgx.Tx, a Actor, before BudgetLine, projectID string, in BudgetLinePatch) (BudgetLine, error) {
	u := &update{}
	category := before.Category
	if in.Category.Set {
		if !in.Category.Valid || (in.Category.V != "labor" && in.Category.V != "expense") {
			return before, apperr.Invalid("category", "labor or expense")
		}
		category = in.Category.V
		u.set("category", "", category)
	}
	if in.TravelKind.Set && in.TravelKind.Valid {
		if err := checkLineTravel(category, in.TravelKind.V); err != nil {
			return before, err
		}
		u.set("travel_kind", "", in.TravelKind.V)
	} else if in.TravelKind.Set || category != "expense" {
		u.set("travel_kind", "::text", nil)
	}
	if in.Label.Set {
		label, err := validBudgetLabel(in.Label.V)
		if err != nil || !in.Label.Valid {
			return before, apperr.Invalid("label", "required, at most 200 characters")
		}
		u.set("label", "", label)
	}
	if in.Amount.Set {
		if !in.Amount.Valid {
			return before, apperr.Invalid("amount", "required")
		}
		if err := validAmount("amount", in.Amount.V); err != nil {
			return before, err
		}
		u.set("amount", "", round2(in.Amount.V))
	}
	hours := before.Hours
	if in.Hours.Set {
		hours = ptrOf(in.Hours)
		if hours != nil {
			if err := validAmount("hours", *hours); err != nil {
				return before, err
			}
			v := round2(*hours)
			hours = &v
		}
		u.set("hours", "::numeric", in.Hours.arg())
	}
	if category != "labor" && hours != nil {
		if in.Hours.Set {
			return before, apperr.Invalid("hours", "only labor lines have hours")
		}
		u.set("hours", "::numeric", nil) // an expense line drops its hours
	}
	if in.Currency.Set {
		if !in.Currency.Valid || !currencyRe.MatchString(in.Currency.V) {
			return before, apperr.Invalid("currency", "must be an ISO 4217 code such as EUR")
		}
		u.set("currency", "", in.Currency.V)
	}
	if in.Note.Set {
		u.set("note", "", nullIfBlank(ptrOf(in.Note)))
	}
	if in.WorkItem.Set {
		var itemID any
		if in.WorkItem.Valid && in.WorkItem.V != "" {
			id, err := budgetItem(ctx, tx, projectID, in.WorkItem.V)
			if err != nil {
				return before, err
			}
			itemID = id
		}
		u.set("work_item_id", "::uuid", itemID)
	}
	if len(u.sets) > 0 {
		u.sets = append(u.sets, "updated_at = now()")
		if _, err := tx.Exec(ctx, `UPDATE budget_line SET `+u.clause()+` WHERE id = `+u.bind(before.ID), u.args...); err != nil {
			return before, mapDBError(err)
		}
	}
	l, _, err := getBudgetLine(ctx, tx, before.ID, false)
	if err != nil {
		return before, err
	}
	return l, audit(ctx, tx, a, "budget_line", l.ID, "update", before, l)
}

// DeleteBudgetLine removes a budget line (project managers), or files the
// request when lowering a budget is someone else's to approve.
func (s *Service) DeleteBudgetLine(ctx context.Context, a Actor, id string) (*BudgetChange, error) {
	var c *BudgetChange
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		l, projectID, err := getBudgetLine(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := manageBudget(ctx, tx, a, projectID); err != nil {
			return err
		}
		_, c, err = changeBudget(ctx, tx, a, projectID, &l, func(tx pgx.Tx) (*BudgetLine, error) {
			return nil, deleteBudgetLineTx(ctx, tx, a, l)
		})
		return err
	})
	return c, err
}

func deleteBudgetLineTx(ctx context.Context, tx pgx.Tx, a Actor, l BudgetLine) error {
	if _, err := tx.Exec(ctx, `DELETE FROM budget_line WHERE id = $1`, l.ID); err != nil {
		return err
	}
	return audit(ctx, tx, a, "budget_line", l.ID, "delete", l, nil)
}

// SetBudgetSettings changes a project's variance thresholds (project managers).
func (s *Service) SetBudgetSettings(ctx context.Context, a Actor, projectKey string, in BudgetSettings) (BudgetSettings, error) {
	var out BudgetSettings
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessManage)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		var before BudgetSettings
		if err := tx.QueryRow(ctx, `SELECT budget_warn_pct, budget_alert_pct FROM project WHERE id = $1`, p.ID).
			Scan(&before.WarnPct, &before.AlertPct); err != nil {
			return err
		}
		warn, alert := *before.WarnPct, *before.AlertPct
		if in.WarnPct != nil {
			warn = *in.WarnPct
		}
		if in.AlertPct != nil {
			alert = *in.AlertPct
		}
		if warn <= 0 || warn > alert || alert > 1000 {
			return apperr.Invalid("warn_pct", "need 0 < warn_pct <= alert_pct <= 1000")
		}
		if _, err := tx.Exec(ctx, `UPDATE project SET budget_warn_pct = $1, budget_alert_pct = $2 WHERE id = $3`,
			warn, alert, p.ID); err != nil {
			return mapDBError(err)
		}
		out = BudgetSettings{WarnPct: &warn, AlertPct: &alert}
		return audit(ctx, tx, a, "project_budget_settings", p.ID, "update", before, out)
	})
	return out, err
}
