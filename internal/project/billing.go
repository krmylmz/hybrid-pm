package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Progress billing ("hakediş", ADR 0045). A project has a contract (value,
// planned man-days, target cost per man-day, other planned costs) and a
// billing plan: advance / progress / final billings, each a share of the
// contract on a date. At every billing date, and today, planned and actual
// financials are compared:
//
//   - billed (cumulative share of the contract) vs earned (contract value x
//     percent complete on that date);
//   - actual man-days (approved hours / hours per day) vs planned man-days
//     (linear over the contract period);
//   - actual cost (approved time cost + other cost entries, in the contract
//     currency) vs planned cost to date (planned man-days x target rate +
//     the same share of other planned costs), average cost per man-day vs
//     the target;
//   - margin to date (billed - cost) and forecast margin (value - cost /
//     percent complete).
//
// Approving a billing (admin / PMO, in order) freezes its figures and closes
// the project's time and other costs on or before its date: like a passed
// milestone it is never reopened (database triggers, SQLSTATE HP002).
// Project managers see and plan; contract figures are hidden from others.

type Contract struct {
	ContractValue float64  `json:"contract_value"`
	Currency      string   `json:"currency"`
	ManDays       *float64 `json:"man_days"`
	TargetDayRate *float64 `json:"target_day_rate"`
	OtherCosts    float64  `json:"other_costs"`
	HoursPerDay   float64  `json:"hours_per_day"`
	StartDate     *string  `json:"start_date"`
	EndDate       *string  `json:"end_date"`
	Note          *string  `json:"note"`
	// Derived: planned labor = man-days x target rate; planned cost = labor
	// + other costs; planned margin = value - planned cost.
	PlannedLabor     *float64 `json:"planned_labor"`
	PlannedCost      *float64 `json:"planned_cost"`
	PlannedMargin    *float64 `json:"planned_margin"`
	PlannedMarginPct *float64 `json:"planned_margin_pct"`
}

type ContractInput struct {
	ContractValue *float64 `json:"contract_value"`
	Currency      string   `json:"currency"`
	ManDays       *float64 `json:"man_days"`
	TargetDayRate *float64 `json:"target_day_rate"`
	OtherCosts    *float64 `json:"other_costs"`
	HoursPerDay   *float64 `json:"hours_per_day"`
	StartDate     *string  `json:"start_date"`
	EndDate       *string  `json:"end_date"`
	Note          *string  `json:"note"`
}

// BillingFigures compares plan and actual on a cutoff date.
type BillingFigures struct {
	Cutoff         string   `json:"cutoff"`
	Billed         float64  `json:"billed"`     // cumulative, contract currency
	BilledPct      float64  `json:"billed_pct"` // of the contract value
	CompletePct    *float64 `json:"complete_pct"`
	Earned         *float64 `json:"earned"`      // contract value x complete
	OverBilled     *float64 `json:"over_billed"` // billed - earned (+ = billed ahead of progress)
	PlannedManDays *float64 `json:"planned_man_days"`
	ActualManDays  float64  `json:"actual_man_days"`  // approved time
	PendingManDays float64  `json:"pending_man_days"` // logged, not approved yet
	LaborCost      float64  `json:"labor_cost"`
	OtherCost      float64  `json:"other_cost"`
	Cost           float64  `json:"cost"`
	PlannedCost    *float64 `json:"planned_cost"`  // to date
	CostVariance   *float64 `json:"cost_variance"` // planned - actual (+ = under plan)
	AvgDayRate     *float64 `json:"avg_day_rate"`
	Margin         float64  `json:"margin"` // billed - cost
	ForecastCost   *float64 `json:"forecast_cost"`
	ForecastMargin *float64 `json:"forecast_margin"`
	Warnings       []string `json:"warnings"`
}

type Billing struct {
	ID          string          `json:"id"`
	Seq         int             `json:"seq"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"` // advance, progress, final
	Percent     float64         `json:"percent"`
	Amount      float64         `json:"amount"`
	DueDate     string          `json:"due_date"`
	MilestoneID *string         `json:"milestone_id"`
	Milestone   *string         `json:"milestone"` // key + title
	Note        *string         `json:"note"`
	Status      string          `json:"status"` // planned, approved
	ApprovedAt  *time.Time      `json:"approved_at"`
	ApprovedBy  *string         `json:"approved_by"`
	Figures     *BillingFigures `json:"figures"` // frozen when approved
}

type BillingInput struct {
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Percent   *float64 `json:"percent"`
	DueDate   string   `json:"due_date"`
	Milestone *string  `json:"milestone"` // work item id or key
	Note      *string  `json:"note"`
}

type BillingPatch struct {
	Name      Opt[string]  `json:"name"`
	Kind      Opt[string]  `json:"kind"`
	Percent   Opt[float64] `json:"percent"`
	DueDate   Opt[string]  `json:"due_date"`
	Milestone Opt[string]  `json:"milestone"`
	Note      Opt[string]  `json:"note"`
}

type BillingApprove struct {
	// Force approves although time on or before the date is not approved;
	// it is then closed as it is and stays out of actual cost.
	Force bool `json:"force"`
}

type CostEntry struct {
	ID          string    `json:"id"`
	Date        string    `json:"date"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	Amount      float64   `json:"amount"`
	Currency    string    `json:"currency"`
	CreatedBy   *string   `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	Locked      bool      `json:"locked"` // on or before the last approved billing
}

type CostEntryInput struct {
	Date        string   `json:"date"`
	Category    string   `json:"category"`
	Description string   `json:"description"`
	Amount      *float64 `json:"amount"`
	Currency    string   `json:"currency"` // default: contract, else project currency
}

// ProjectBilling is the "Hakediş" tab.
type ProjectBilling struct {
	ProjectKey  string          `json:"project_key"`
	Contract    *Contract       `json:"contract"`
	Billings    []Billing       `json:"billings"`
	Today       *BillingFigures `json:"today"`
	BilledUntil *string         `json:"billed_until"` // last approved billing date
	PercentSum  float64         `json:"percent_sum"`
	Costs       []CostEntry     `json:"costs"`
	CanManage   bool            `json:"can_manage"`
	CanApprove  bool            `json:"can_approve"`
}

var billingKinds = map[string]bool{"advance": true, "progress": true, "final": true}
var costCategories = map[string]bool{"license": true, "hardware": true, "travel": true, "subcontract": true, "other": true}

// --- pure part ---------------------------------------------------------

type billTime struct {
	day      string
	hours    float64
	approved bool
	cost     *float64
	currency *string
}

type billCost struct {
	day      string
	amount   float64
	currency string
}

type billingInputs struct {
	c        Contract
	times    []billTime
	costs    []billCost
	fx       costInputs
	progress func(day string) *float64
}

// figuresAt computes the comparison on a cutoff day with cum = cumulative
// billed share (percent of the contract).
func figuresAt(in billingInputs, cutoff string, cum float64) BillingFigures {
	c := in.c
	f := BillingFigures{Cutoff: cutoff, Warnings: []string{}}
	f.BilledPct = round2(cum)
	f.Billed = round2(c.ContractValue * cum / 100)
	if p := in.progress(cutoff); p != nil {
		pct := round2(*p * 100)
		f.CompletePct = &pct
		e := round2(c.ContractValue * *p)
		f.Earned = &e
		ob := round2(f.Billed - e)
		f.OverBilled = &ob
	}
	hpd := c.HoursPerDay
	if hpd <= 0 {
		hpd = 8
	}
	approvedHours, pendingHours, noCost := 0.0, 0.0, 0
	noFX := map[string]bool{}
	for _, t := range in.times {
		if t.day > cutoff {
			continue
		}
		if !t.approved {
			pendingHours += t.hours
			continue
		}
		approvedHours += t.hours
		if t.cost == nil || t.currency == nil {
			noCost++
			continue
		}
		if r, ok := in.fx.fxOn(*t.currency, c.Currency, t.day); ok {
			f.LaborCost += *t.cost * r
		} else {
			noFX[*t.currency] = true
		}
	}
	for _, x := range in.costs {
		if x.day > cutoff {
			continue
		}
		if r, ok := in.fx.fxOn(x.currency, c.Currency, x.day); ok {
			f.OtherCost += x.amount * r
		} else {
			noFX[x.currency] = true
		}
	}
	f.ActualManDays = round2(approvedHours / hpd)
	f.PendingManDays = round2(pendingHours / hpd)
	f.LaborCost, f.OtherCost = round2(f.LaborCost), round2(f.OtherCost)
	f.Cost = round2(f.LaborCost + f.OtherCost)
	f.Margin = round2(f.Billed - f.Cost)
	if f.ActualManDays > 0 {
		v := round2(f.LaborCost / f.ActualManDays)
		f.AvgDayRate = &v
	}
	if share := contractShare(c, cutoff); share != nil {
		if c.ManDays != nil {
			md := round2(*c.ManDays * *share)
			f.PlannedManDays = &md
			if c.TargetDayRate != nil {
				pc := round2(md**c.TargetDayRate + c.OtherCosts**share)
				f.PlannedCost = &pc
				cv := round2(pc - f.Cost)
				f.CostVariance = &cv
			}
		}
	}
	if f.CompletePct != nil && *f.CompletePct > 0 && f.Cost > 0 {
		fc := round2(f.Cost / (*f.CompletePct / 100))
		f.ForecastCost = &fc
		fm := round2(c.ContractValue - fc)
		f.ForecastMargin = &fm
	}
	if noCost > 0 {
		f.Warnings = append(f.Warnings, fmt.Sprintf("%d approved time entries have no recorded cost", noCost))
	}
	for _, cur := range sortedKeys(noFX) {
		f.Warnings = append(f.Warnings, "no exchange rate "+cur+"->"+c.Currency+"; some costs are left out")
	}
	if pendingHours > 0 {
		f.Warnings = append(f.Warnings, fmt.Sprintf("%.2f logged hours on or before %s are not approved yet", round2(pendingHours), cutoff))
	}
	return f
}

// contractShare is the planned share (0..1) of the contract work done by a
// day: linear over the contract period in calendar days.
func contractShare(c Contract, day string) *float64 {
	if c.StartDate == nil || c.EndDate == nil {
		return nil
	}
	s, err1 := schedule.ParseDay(*c.StartDate)
	e, err2 := schedule.ParseDay(*c.EndDate)
	d, err3 := schedule.ParseDay(day)
	if err1 != nil || err2 != nil || err3 != nil {
		return nil
	}
	v := float64(d-s+1) / float64(e-s+1)
	v = math.Max(0, math.Min(1, v))
	return &v
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func deriveContract(c *Contract) {
	c.PlannedLabor, c.PlannedCost, c.PlannedMargin, c.PlannedMarginPct = nil, nil, nil, nil
	if c.ManDays == nil || c.TargetDayRate == nil {
		return
	}
	labor := round2(*c.ManDays * *c.TargetDayRate)
	cost := round2(labor + c.OtherCosts)
	margin := round2(c.ContractValue - cost)
	c.PlannedLabor, c.PlannedCost, c.PlannedMargin = &labor, &cost, &margin
	if c.ContractValue > 0 {
		p := round2(margin / c.ContractValue * 100)
		c.PlannedMarginPct = &p
	}
}

// --- loading -----------------------------------------------------------

// billingAccess: managers (project pm, admin, PMO) see and plan; admins and
// the PMO approve.
func billingProject(ctx context.Context, tx pgx.Tx, a Actor, key string) (Project, error) {
	return projectFor(ctx, tx, a, key, AccessManage)
}

func loadContract(ctx context.Context, tx pgx.Tx, projectID string) (*Contract, error) {
	var c Contract
	err := tx.QueryRow(ctx, `SELECT contract_value::float8, currency, man_days::float8, target_day_rate::float8, other_costs::float8,
			hours_per_day::float8, to_char(start_date, 'YYYY-MM-DD'), to_char(end_date, 'YYYY-MM-DD'), note
		FROM project_contract WHERE project_id = $1`, projectID).
		Scan(&c.ContractValue, &c.Currency, &c.ManDays, &c.TargetDayRate, &c.OtherCosts, &c.HoursPerDay, &c.StartDate, &c.EndDate, &c.Note)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	deriveContract(&c)
	return &c, nil
}

const billingCols = `b.id, b.seq, b.name, b.kind, b.percent::float8, to_char(b.due_date, 'YYYY-MM-DD'), b.milestone_id,
	CASE WHEN m.id IS NULL THEN NULL ELSE p.key || '-' || m.seq || ' ' || m.title END, b.note, b.status, b.approved_at, u.display_name, b.snapshot`

const billingFrom = ` FROM billing b JOIN project p ON p.id = b.project_id LEFT JOIN work_item m ON m.id = b.milestone_id AND m.deleted_at IS NULL
	LEFT JOIN app_user u ON u.id = b.approved_by`

func scanBilling(row pgx.Row) (Billing, error) {
	var b Billing
	var snap []byte
	err := row.Scan(&b.ID, &b.Seq, &b.Name, &b.Kind, &b.Percent, &b.DueDate, &b.MilestoneID, &b.Milestone, &b.Note, &b.Status,
		&b.ApprovedAt, &b.ApprovedBy, &snap)
	if err == nil && snap != nil {
		var f BillingFigures
		if err := json.Unmarshal(snap, &f); err != nil {
			return b, err
		}
		b.Figures = &f
	}
	return b, err
}

func loadBillings(ctx context.Context, tx pgx.Tx, projectID string) ([]Billing, error) {
	rows, err := tx.Query(ctx, `SELECT `+billingCols+billingFrom+` WHERE b.project_id = $1 ORDER BY b.due_date, b.seq`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Billing{}
	for rows.Next() {
		b, err := scanBilling(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func loadBillingInputs(ctx context.Context, tx pgx.Tx, projectID string, c Contract) (billingInputs, error) {
	in := billingInputs{c: c}
	rows, err := tx.Query(ctx, `SELECT to_char(t.entry_date, 'YYYY-MM-DD'), t.hours::float8, t.status = 'approved', t.cost_amount::float8, t.currency
		FROM time_entry t JOIN work_item w ON w.id = t.work_item_id WHERE w.project_id = $1`, projectID)
	if err != nil {
		return in, err
	}
	for rows.Next() {
		var t billTime
		if err := rows.Scan(&t.day, &t.hours, &t.approved, &t.cost, &t.currency); err != nil {
			rows.Close()
			return in, err
		}
		in.times = append(in.times, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return in, err
	}
	rows, err = tx.Query(ctx, `SELECT to_char(entry_date, 'YYYY-MM-DD'), amount::float8, currency FROM cost_entry WHERE project_id = $1`, projectID)
	if err != nil {
		return in, err
	}
	for rows.Next() {
		var x billCost
		if err := rows.Scan(&x.day, &x.amount, &x.currency); err != nil {
			rows.Close()
			return in, err
		}
		in.costs = append(in.costs, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return in, err
	}
	if in.fx.fx, err = loadFX(ctx, tx, c.Currency); err != nil {
		return in, err
	}
	leaves, _, hist, err := progressInputs(ctx, tx, projectID)
	if err != nil {
		return in, err
	}
	today := schedule.Day(time.Now().UTC().Unix() / 86400)
	in.progress = func(day string) *float64 {
		d, err := schedule.ParseDay(day)
		if err != nil {
			return nil
		}
		return progressOn(leaves, hist, d, today)
	}
	return in, nil
}

func loadCostEntries(ctx context.Context, tx pgx.Tx, projectID string) ([]CostEntry, error) {
	rows, err := tx.Query(ctx, `SELECT c.id, to_char(c.entry_date, 'YYYY-MM-DD'), c.category, c.description, c.amount::float8, c.currency,
			u.display_name, c.created_at, coalesce(c.entry_date <= app.billed_until(c.project_id), false)
		FROM cost_entry c LEFT JOIN app_user u ON u.id = c.created_by WHERE c.project_id = $1 ORDER BY c.entry_date DESC, c.created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CostEntry{}
	for rows.Next() {
		var c CostEntry
		if err := rows.Scan(&c.ID, &c.Date, &c.Category, &c.Description, &c.Amount, &c.Currency, &c.CreatedBy, &c.CreatedAt, &c.Locked); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ProjectBillingOf returns the contract, the billing plan with live figures
// (frozen for approved billings), today's figures and the other costs.
func (s *Service) ProjectBillingOf(ctx context.Context, a Actor, key string) (ProjectBilling, error) {
	out := ProjectBilling{Billings: []Billing{}, Costs: []CostEntry{}}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		// Managers, and whoever approves the project's billings (ADR 0055).
		p, err := getProject(ctx, tx, key)
		if err != nil {
			return err
		}
		if out.CanApprove, err = canDecide(ctx, tx, a, p.ID, StepBilling); err != nil {
			return err
		}
		acc, err := projectAccess(ctx, tx, a, p.ID)
		if err != nil {
			return err
		}
		if acc < AccessManage && !out.CanApprove {
			if _, err := require(ctx, tx, a, p.ID, AccessManage); err != nil {
				return err
			}
		}
		out.ProjectKey, out.CanManage, out.CanApprove = p.Key, acc == AccessManage && p.ArchivedAt == nil, out.CanApprove && p.ArchivedAt == nil
		if out.Contract, err = loadContract(ctx, tx, p.ID); err != nil {
			return err
		}
		if out.Billings, err = loadBillings(ctx, tx, p.ID); err != nil {
			return err
		}
		if out.Costs, err = loadCostEntries(ctx, tx, p.ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT to_char(app.billed_until($1), 'YYYY-MM-DD')`, p.ID).Scan(&out.BilledUntil); err != nil {
			return err
		}
		if out.Contract == nil {
			for _, b := range out.Billings {
				out.PercentSum += b.Percent
			}
			out.PercentSum = round2(out.PercentSum)
			return nil
		}
		in, err := loadBillingInputs(ctx, tx, p.ID, *out.Contract)
		if err != nil {
			return err
		}
		today := time.Now().UTC().Format(time.DateOnly)
		cum, billedToday := 0.0, 0.0
		for i := range out.Billings {
			b := &out.Billings[i]
			cum += b.Percent
			b.Amount = round2(out.Contract.ContractValue * b.Percent / 100)
			if b.DueDate <= today {
				billedToday = cum
			}
			if b.Status != "approved" {
				f := figuresAt(in, b.DueDate, cum)
				b.Figures = &f
			}
		}
		out.PercentSum = round2(cum)
		t := figuresAt(in, today, billedToday)
		out.Today = &t
		return nil
	})
	return out, err
}

// --- writes -------------------------------------------------------------

func checkCurrency(field, cur string) (string, error) {
	cur = strings.ToUpper(strings.TrimSpace(cur))
	if len(cur) != 3 || strings.Trim(cur, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return "", apperr.Invalid(field, "a 3-letter ISO currency code")
	}
	return cur, nil
}

// SetContract creates or replaces a project's contract (project managers).
func (s *Service) SetContract(ctx context.Context, a Actor, key string, in ContractInput) (Contract, error) {
	var out Contract
	if in.ContractValue == nil {
		return out, apperr.Invalid("contract_value", "required")
	}
	if err := validAmount("contract_value", *in.ContractValue); err != nil {
		return out, err
	}
	if in.ManDays != nil && (*in.ManDays <= 0 || *in.ManDays > 9999999999) {
		return out, apperr.Invalid("man_days", "more than 0")
	}
	if in.TargetDayRate != nil {
		if err := validAmount("target_day_rate", *in.TargetDayRate); err != nil {
			return out, err
		}
	}
	other := 0.0
	if in.OtherCosts != nil {
		if err := validAmount("other_costs", *in.OtherCosts); err != nil {
			return out, err
		}
		other = *in.OtherCosts
	}
	hpd := 8.0
	if in.HoursPerDay != nil {
		if *in.HoursPerDay <= 0 || *in.HoursPerDay > 24 {
			return out, apperr.Invalid("hours_per_day", "more than 0 and at most 24")
		}
		hpd = *in.HoursPerDay
	}
	start, end := blankNil(in.StartDate), blankNil(in.EndDate)
	if err := checkDate("start_date", start); err != nil {
		return out, err
	}
	if err := checkDate("end_date", end); err != nil {
		return out, err
	}
	if start != nil && end != nil && *end < *start {
		return out, apperr.Invalid("end_date", "on or after the start date")
	}
	if in.Note != nil && len(*in.Note) > 2000 {
		return out, apperr.Invalid("note", "at most 2000 characters")
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := billingProject(ctx, tx, a, key)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		cur := p.Currency
		if strings.TrimSpace(in.Currency) != "" {
			if cur, err = checkCurrency("currency", in.Currency); err != nil {
				return err
			}
		}
		before, err := loadContract(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		if before != nil && before.Currency != cur {
			var approved bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM billing WHERE project_id = $1 AND status = 'approved')`, p.ID).Scan(&approved); err != nil {
				return err
			}
			if approved {
				return apperr.Conflict("billing_approved", "the contract currency cannot change after a billing is approved")
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO project_contract (project_id, tenant_id, contract_value, currency, man_days, target_day_rate,
				other_costs, hours_per_day, start_date, end_date, note, updated_at, updated_by)
			VALUES ($1, app.current_tenant(), $2, $3, $4, $5, $6, $7, $8::date, $9::date, nullif(trim($10), ''), now(), $11)
			ON CONFLICT (project_id) DO UPDATE SET contract_value = $2, currency = $3, man_days = $4, target_day_rate = $5,
				other_costs = $6, hours_per_day = $7, start_date = $8::date, end_date = $9::date, note = nullif(trim($10), ''),
				updated_at = now(), updated_by = $11`,
			p.ID, *in.ContractValue, cur, in.ManDays, in.TargetDayRate, other, hpd, start, end, in.Note, nilIfEmpty(a.UserID)); err != nil {
			return mapDBError(err)
		}
		c, err := loadContract(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		out = *c
		return audit(ctx, tx, a, "project_contract", p.ID, "set", before, out)
	})
	return out, err
}

func checkBillingFields(name, kind string, percent *float64, due string) error {
	if strings.TrimSpace(name) == "" || len(name) > 200 {
		return apperr.Invalid("name", "1 to 200 characters")
	}
	if !billingKinds[kind] {
		return apperr.Invalid("kind", "advance, progress or final")
	}
	if percent == nil || *percent <= 0 || *percent > 100 || !inHundredths(*percent) {
		return apperr.Invalid("percent", "more than 0 and at most 100, in hundredths")
	}
	if _, err := time.Parse(time.DateOnly, due); err != nil {
		return apperr.Invalid("due_date", "a date in YYYY-MM-DD form")
	}
	return nil
}

// checkBillingPlan: shares add up to at most 100 % and nothing is planned
// on or before the last approved billing.
func checkBillingPlan(ctx context.Context, tx pgx.Tx, projectID, exceptID string, percent float64, due string) error {
	var sum float64
	var until *string
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(percent), 0)::float8, to_char(app.billed_until($1), 'YYYY-MM-DD')
		FROM billing WHERE project_id = $1 AND id::text <> $2`, projectID, exceptID).Scan(&sum, &until); err != nil {
		return err
	}
	if round2(sum+percent) > 100 {
		return apperr.Invalid("percent", "the billings would add up to %.2f %% of the contract (at most 100 %%)", round2(sum+percent))
	}
	if until != nil && due <= *until {
		return apperr.Invalid("due_date", "after the last approved billing (%s)", *until)
	}
	return nil
}

func billingMilestone(ctx context.Context, tx pgx.Tx, projectID string, ref *string) (*string, error) {
	if ref == nil || strings.TrimSpace(*ref) == "" {
		return nil, nil
	}
	w, err := getItem(ctx, tx, *ref, false)
	if err != nil || w.projectID != projectID {
		return nil, apperr.Invalid("milestone", "no such work item in this project")
	}
	return &w.ID, nil
}

// CreateBilling adds a billing to the plan (project managers).
func (s *Service) CreateBilling(ctx context.Context, a Actor, key string, in BillingInput) (Billing, error) {
	var out Billing
	in.Name = strings.TrimSpace(in.Name)
	if err := checkBillingFields(in.Name, in.Kind, in.Percent, in.DueDate); err != nil {
		return out, err
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := billingProject(ctx, tx, a, key)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		if err := checkBillingPlan(ctx, tx, p.ID, "", *in.Percent, in.DueDate); err != nil {
			return err
		}
		ms, err := billingMilestone(ctx, tx, p.ID, in.Milestone)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO billing (tenant_id, project_id, seq, name, kind, percent, due_date, milestone_id, note)
			VALUES (app.current_tenant(), $1, (SELECT coalesce(max(seq), 0) + 1 FROM billing WHERE project_id = $1), $2, $3, $4, $5::date, $6, nullif(trim($7), ''))
			RETURNING id`, p.ID, in.Name, in.Kind, *in.Percent, in.DueDate, ms, in.Note).Scan(&id); err != nil {
			return mapDBError(err)
		}
		if out, err = scanBilling(tx.QueryRow(ctx, `SELECT `+billingCols+billingFrom+` WHERE b.id = $1`, id)); err != nil {
			return err
		}
		return audit(ctx, tx, a, "billing", id, "create", nil, out)
	})
	return out, err
}

// billingFor loads a billing and checks the caller manages its project.
func billingFor(ctx context.Context, tx pgx.Tx, a Actor, id string) (Billing, string, error) {
	b, projectID, err := getBilling(ctx, tx, id)
	if err != nil {
		return b, "", err
	}
	if err := requireFor(ctx, tx, a, projectID, AccessManage, "billing"); err != nil {
		return Billing{}, "", err
	}
	return b, projectID, nil
}

// getBilling loads and locks a billing and tells its project.
func getBilling(ctx context.Context, tx pgx.Tx, id string) (Billing, string, error) {
	if !uuidRe.MatchString(id) {
		return Billing{}, "", apperr.NotFound("billing")
	}
	var projectID string
	if err := tx.QueryRow(ctx, `SELECT project_id FROM billing WHERE id = $1`, id).Scan(&projectID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Billing{}, "", apperr.NotFound("billing")
		}
		return Billing{}, "", err
	}
	b, err := scanBilling(tx.QueryRow(ctx, `SELECT `+billingCols+billingFrom+` WHERE b.id = $1 FOR UPDATE OF b`, id))
	return b, projectID, err
}

// UpdateBilling changes a planned billing (project managers).
func (s *Service) UpdateBilling(ctx context.Context, a Actor, id string, in BillingPatch) (Billing, error) {
	var out Billing
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		b, projectID, err := billingFor(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if b.Status == "approved" {
			return apperr.Conflict("billing_approved", "an approved billing does not change")
		}
		if err := writableProject(ctx, tx, projectID); err != nil {
			return err
		}
		name, kind, pct, due := b.Name, b.Kind, b.Percent, b.DueDate
		if in.Name.Set {
			name = strings.TrimSpace(in.Name.V)
		}
		if in.Kind.Set {
			kind = in.Kind.V
		}
		if in.Percent.Set {
			if !in.Percent.Valid {
				return apperr.Invalid("percent", "required")
			}
			pct = in.Percent.V
		}
		if in.DueDate.Set {
			due = in.DueDate.V
		}
		if err := checkBillingFields(name, kind, &pct, due); err != nil {
			return err
		}
		if err := checkBillingPlan(ctx, tx, projectID, b.ID, pct, due); err != nil {
			return err
		}
		ms := b.MilestoneID
		if in.Milestone.Set {
			if ms, err = billingMilestone(ctx, tx, projectID, ptrOf(in.Milestone)); err != nil {
				return err
			}
		}
		note := b.Note
		if in.Note.Set {
			note = blankNil(ptrOf(in.Note))
		}
		if _, err := tx.Exec(ctx, `UPDATE billing SET name = $2, kind = $3, percent = $4, due_date = $5::date, milestone_id = $6, note = $7 WHERE id = $1`,
			b.ID, name, kind, pct, due, ms, note); err != nil {
			return mapDBError(err)
		}
		if out, err = scanBilling(tx.QueryRow(ctx, `SELECT `+billingCols+billingFrom+` WHERE b.id = $1`, b.ID)); err != nil {
			return err
		}
		return audit(ctx, tx, a, "billing", b.ID, "update", b, out)
	})
	return out, err
}

// DeleteBilling removes a planned billing (project managers).
func (s *Service) DeleteBilling(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		b, projectID, err := billingFor(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if b.Status == "approved" {
			return apperr.Conflict("billing_approved", "an approved billing does not go away")
		}
		if err := writableProject(ctx, tx, projectID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM billing WHERE id = $1`, b.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "billing", b.ID, "delete", b, nil)
	})
}

// ApproveBilling freezes a billing's figures and closes the project's time
// and other costs on or before its date (the project's billing approvers, ADR
// 0055, earliest first). Its
// date must have come; without force, time on or before it must be approved.
func (s *Service) ApproveBilling(ctx context.Context, a Actor, id string, in BillingApprove) (Billing, error) {
	var out Billing
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		b, projectID, err := getBilling(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := requireDecide(ctx, tx, a, projectID, StepBilling, "billing"); err != nil {
			return err
		}
		if b.Status == "approved" {
			return apperr.Conflict("billing_approved", "this billing is already approved")
		}
		if err := writableProject(ctx, tx, projectID); err != nil {
			return err
		}
		if b.DueDate > time.Now().UTC().Format(time.DateOnly) {
			return apperr.Invalid("due_date", "a billing is approved on or after its date (%s)", b.DueDate)
		}
		var earlier int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM billing WHERE project_id = $1 AND status = 'planned' AND id <> $2
			AND (due_date < $3::date OR (due_date = $3::date AND seq < $4))`, projectID, b.ID, b.DueDate, b.Seq).Scan(&earlier); err != nil {
			return err
		}
		if earlier > 0 {
			return apperr.Conflict("billing_order", "approve the earlier billings first")
		}
		c, err := loadContract(ctx, tx, projectID)
		if err != nil {
			return err
		}
		if c == nil {
			return apperr.Conflict("no_contract", "enter the project's contract first")
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM time_entry t JOIN work_item w ON w.id = t.work_item_id
			WHERE w.project_id = $1 AND t.entry_date <= $2::date AND t.status <> 'approved'`, projectID, b.DueDate).Scan(&open); err != nil {
			return err
		}
		if open > 0 && !in.Force {
			return apperr.Conflict("billing_has_open_time", fmt.Sprintf("%d time entries on or before %s are not approved yet; approve with force to close them as they are", open, b.DueDate))
		}
		inputs, err := loadBillingInputs(ctx, tx, projectID, *c)
		if err != nil {
			return err
		}
		var cum float64
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(percent), 0)::float8 FROM billing WHERE project_id = $1
			AND (due_date < $2::date OR (due_date = $2::date AND seq <= $3))`, projectID, b.DueDate, b.Seq).Scan(&cum); err != nil {
			return err
		}
		f := figuresAt(inputs, b.DueDate, cum)
		snap, err := json.Marshal(f)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE billing SET status = 'approved', approved_at = now(), approved_by = $2, snapshot = $3 WHERE id = $1`,
			b.ID, nilIfEmpty(a.UserID), snap); err != nil {
			return err
		}
		if out, err = scanBilling(tx.QueryRow(ctx, `SELECT `+billingCols+billingFrom+` WHERE b.id = $1`, b.ID)); err != nil {
			return err
		}
		out.Amount = round2(c.ContractValue * out.Percent / 100)
		return audit(ctx, tx, a, "billing", b.ID, "approve", b, map[string]any{"figures": f, "open_time_entries": open})
	})
	return out, err
}

// CreateCostEntry records another actual cost of a project (managers).
func (s *Service) CreateCostEntry(ctx context.Context, a Actor, key string, in CostEntryInput) (CostEntry, error) {
	var out CostEntry
	if _, err := time.Parse(time.DateOnly, in.Date); err != nil {
		return out, apperr.Invalid("date", "a date in YYYY-MM-DD form")
	}
	if !costCategories[in.Category] {
		return out, apperr.Invalid("category", "license, hardware, travel, subcontract or other")
	}
	in.Description = strings.TrimSpace(in.Description)
	if in.Description == "" || len(in.Description) > 500 {
		return out, apperr.Invalid("description", "1 to 500 characters")
	}
	if in.Amount == nil || *in.Amount <= 0 {
		return out, apperr.Invalid("amount", "more than 0")
	}
	if err := validAmount("amount", *in.Amount); err != nil {
		return out, err
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := billingProject(ctx, tx, a, key)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		cur := p.Currency
		if strings.TrimSpace(in.Currency) != "" {
			if cur, err = checkCurrency("currency", in.Currency); err != nil {
				return err
			}
		} else if c, err := loadContract(ctx, tx, p.ID); err != nil {
			return err
		} else if c != nil {
			cur = c.Currency
		}
		if err := checkUnbilled(ctx, tx, p.ID, in.Date); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO cost_entry (tenant_id, project_id, entry_date, category, description, amount, currency, created_by)
			VALUES (app.current_tenant(), $1, $2::date, $3, $4, $5, $6, $7) RETURNING id`,
			p.ID, in.Date, in.Category, in.Description, *in.Amount, cur, nilIfEmpty(a.UserID)).Scan(&id); err != nil {
			return mapDBError(err)
		}
		cs, err := loadCostEntries(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		for _, c := range cs {
			if c.ID == id {
				out = c
			}
		}
		return audit(ctx, tx, a, "cost_entry", id, "create", nil, out)
	})
	return out, err
}

// DeleteCostEntry removes another cost of a project that is not billed yet.
func (s *Service) DeleteCostEntry(ctx context.Context, a Actor, id string) error {
	if !uuidRe.MatchString(id) {
		return apperr.NotFound("cost entry")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var projectID, day string
		if err := tx.QueryRow(ctx, `SELECT project_id, to_char(entry_date, 'YYYY-MM-DD') FROM cost_entry WHERE id = $1`, id).Scan(&projectID, &day); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("cost entry")
			}
			return err
		}
		if err := requireFor(ctx, tx, a, projectID, AccessManage, "cost entry"); err != nil {
			return err
		}
		if err := writableProject(ctx, tx, projectID); err != nil {
			return err
		}
		if err := checkUnbilled(ctx, tx, projectID, day); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cost_entry WHERE id = $1`, id); err != nil {
			return err
		}
		return audit(ctx, tx, a, "cost_entry", id, "delete", map[string]any{"date": day}, nil)
	})
}

// checkUnbilled fails with billing_closed when a project's day is on or
// before its last approved billing.
func checkUnbilled(ctx context.Context, tx pgx.Tx, projectID, day string) error {
	var until *string
	if err := tx.QueryRow(ctx, `SELECT to_char(app.billed_until($1), 'YYYY-MM-DD')`, projectID).Scan(&until); err != nil {
		return err
	}
	if until != nil && day <= *until {
		return apperr.Conflict("billing_closed", "time and costs up to "+*until+" are billed")
	}
	return nil
}

// blankNil is nil for nil or blank text, else the trimmed text.
func blankNil(v *string) *string {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil
	}
	t := strings.TrimSpace(*v)
	return &t
}
