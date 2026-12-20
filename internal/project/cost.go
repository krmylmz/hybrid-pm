package project

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Planned cost (FR-603, ADR 0013): planned effort x rate.
//
//   - Planned effort is the assignments' planned hours (resource x item).
//     An item's estimate_hours alone has no cost: nobody is assigned, so
//     there is no rate; the item gets an "unassigned" warning.
//   - The rate is the resource's own cost rate valid on the item's planned
//     start (the computed plan, as the Gantt shows it), else the rate of the
//     resource's role valid on that day.
//   - A rate in another currency is converted to the project currency with
//     the manual FX table: the latest rate on or before that day, either
//     direction (ADR 0005). With no rate or no FX rate the assignment has no
//     cost; it is reported, never counted as zero silently.
//   - Summaries roll up: their cost is their own assignments plus their
//     subtree's.

// Assignment is a resource planned on a work item.
type Assignment struct {
	ID           string  `json:"id"`
	WorkItemID   string  `json:"work_item_id"`
	ResourceID   string  `json:"resource_id"`
	Resource     string  `json:"resource"` // display name
	RoleName     *string `json:"role_name"`
	PlannedHours float64 `json:"planned_hours"`
}

// CostLine is one assignment's planned cost in the project currency.
type CostLine struct {
	ResourceID string   `json:"resource_id"`
	Resource   string   `json:"resource"`
	Hours      float64  `json:"planned_hours"`
	Rate       *float64 `json:"rate"`          // in RateCurrency, per hour
	RateCur    *string  `json:"rate_currency"` // nil: no rate
	Cost       *float64 `json:"cost"`          // nil: no rate or no FX rate
}

// CostItem is one work item's planned effort and cost.
type CostItem struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	WBS     string `json:"wbs"`
	Title   string `json:"title"`
	Type    string `json:"type"`
	Summary bool   `json:"summary"`
	// RateDate: the day whose rates apply (the item's planned start).
	RateDate string `json:"rate_date"`
	// Planned*: with the subtree; Direct*: own assignments only.
	PlannedHours float64    `json:"planned_hours"`
	PlannedCost  float64    `json:"planned_cost"`
	DirectHours  float64    `json:"direct_hours"`
	DirectCost   float64    `json:"direct_cost"`
	Assignments  []CostLine `json:"assignments"`
	// Complete is false when an assignment here or below has no cost.
	Complete bool     `json:"complete"`
	Warnings []string `json:"warnings,omitempty"`
}

// ProjectCosts is the planned cost of a project's plan.
type ProjectCosts struct {
	ProjectKey   string     `json:"project_key"`
	Currency     string     `json:"currency"`
	PlannedHours float64    `json:"planned_hours"`
	PlannedCost  float64    `json:"planned_cost"`
	Complete     bool       `json:"complete"`
	Items        []CostItem `json:"items"`
}

// costInputs is what a cost computation reads from the database.
type costInputs struct {
	assignments []Assignment
	resources   map[string]Resource
	rates       []rateRow
	fx          []fxRow // sorted by date
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// inHundredths reports whether v has at most two decimals. v*100 is not
// exact in binary (16.67*100 = 1667.0000000000002), so compare with a
// tolerance far below a hundredth.
func inHundredths(v float64) bool { return math.Abs(v*100-math.Round(v*100)) < 1e-6 }

// rateOn finds the cost rate of a resource on a day: its own, else its role's.
func (in *costInputs) rateOn(r Resource, day string) *rateRow {
	match := func(want func(rateRow) bool) *rateRow {
		for i := range in.rates {
			rr := &in.rates[i]
			if want(*rr) && rr.from <= day && (rr.to == "" || day <= rr.to) {
				return rr
			}
		}
		return nil
	}
	if rr := match(func(x rateRow) bool { return x.resourceID == r.ID }); rr != nil {
		return rr
	}
	if r.RoleName != nil {
		return match(func(x rateRow) bool { return x.resourceID == "" && x.role == *r.RoleName })
	}
	return nil
}

// fxOn returns how many units of to one unit of from is worth on a day:
// the latest manual rate on or before it, direct or inverse (ADR 0005).
func (in *costInputs) fxOn(from, to, day string) (float64, bool) {
	if from == to {
		return 1, true
	}
	best, bestDate := 0.0, ""
	for _, f := range in.fx {
		if f.date > day || f.rate <= 0 {
			continue
		}
		var v float64
		direct := f.base == from && f.quote == to
		switch {
		case direct:
			v = f.rate
		case f.base == to && f.quote == from:
			v = 1 / f.rate
		default:
			continue
		}
		// The latest day wins; on the same day a direct rate wins.
		if f.date > bestDate || (f.date == bestDate && direct) {
			best, bestDate = v, f.date
		}
	}
	return best, bestDate != ""
}

// computeCosts is the pure part of planned cost. items are in tree order;
// starts maps item id to the day whose rates apply.
func computeCosts(p Project, items []WorkItem, starts map[string]string, in costInputs) ProjectCosts {
	out := ProjectCosts{ProjectKey: p.Key, Currency: p.Currency, Complete: true, Items: make([]CostItem, len(items))}
	idx := make(map[string]int, len(items))
	hasKids := map[string]bool{}
	for i, w := range items {
		idx[w.ID] = i
		if w.ParentID != nil {
			hasKids[*w.ParentID] = true
		}
	}
	for i, w := range items {
		out.Items[i] = CostItem{ID: w.ID, Key: w.Key, WBS: w.WBS, Title: w.Title, Type: w.Type,
			Summary: hasKids[w.ID], RateDate: starts[w.ID], Assignments: []CostLine{}, Complete: true}
	}
	for _, as := range in.assignments {
		i, ok := idx[as.WorkItemID]
		if !ok {
			continue
		}
		it := &out.Items[i]
		line := CostLine{ResourceID: as.ResourceID, Resource: as.Resource, Hours: as.PlannedHours}
		it.DirectHours += as.PlannedHours
		rr := in.rateOn(in.resources[as.ResourceID], it.RateDate)
		switch {
		case rr == nil:
			it.Warnings = append(it.Warnings, "no cost rate for "+as.Resource+" on "+it.RateDate)
		default:
			rate, cur := rr.cost, rr.currency
			line.Rate, line.RateCur = &rate, &cur
			if fx, ok := in.fxOn(cur, p.Currency, it.RateDate); ok {
				c := round2(as.PlannedHours * rate * fx)
				line.Cost = &c
				it.DirectCost += c
			} else {
				it.Warnings = append(it.Warnings, "no exchange rate "+cur+"->"+p.Currency+" on or before "+it.RateDate)
			}
		}
		if line.Cost == nil {
			it.Complete = false
		}
		it.Assignments = append(it.Assignments, line)
	}
	for i, w := range items {
		it := &out.Items[i]
		it.DirectCost = round2(it.DirectCost)
		it.PlannedHours, it.PlannedCost = it.DirectHours, it.DirectCost
		if !it.Summary && len(it.Assignments) == 0 && w.EstimateHours != nil && *w.EstimateHours > 0 {
			it.Warnings = append(it.Warnings, "estimated but nobody is assigned: no planned cost")
		}
	}
	// Roll up: tree order puts children after parents, so walk backwards.
	for i := len(items) - 1; i >= 0; i-- {
		it := &out.Items[i]
		it.PlannedCost = round2(it.PlannedCost)
		if items[i].ParentID == nil {
			out.PlannedHours += it.PlannedHours
			out.PlannedCost += it.PlannedCost
			out.Complete = out.Complete && it.Complete
			continue
		}
		if j, ok := idx[*items[i].ParentID]; ok {
			par := &out.Items[j]
			par.PlannedHours += it.PlannedHours
			par.PlannedCost += it.PlannedCost
			par.Complete = par.Complete && it.Complete
		}
	}
	out.PlannedCost = round2(out.PlannedCost)
	return out
}

// loadCostInputs reads the project's assignments and the rates and FX rates
// they may need.
func loadCostInputs(ctx context.Context, tx pgx.Tx, projectID, currency string) (costInputs, error) {
	in := costInputs{resources: map[string]Resource{}}
	rows, err := tx.Query(ctx, `
		SELECT a.id, a.work_item_id, a.resource_id, r.display_name, r.role_name, a.planned_hours::float8
		FROM assignment a JOIN work_item w ON w.id = a.work_item_id JOIN resource r ON r.id = a.resource_id
		WHERE w.project_id = $1 AND w.deleted_at IS NULL ORDER BY lower(r.display_name), a.id`, projectID)
	if err != nil {
		return in, err
	}
	for rows.Next() {
		var as Assignment
		if err := rows.Scan(&as.ID, &as.WorkItemID, &as.ResourceID, &as.Resource, &as.RoleName, &as.PlannedHours); err != nil {
			rows.Close()
			return in, err
		}
		in.assignments = append(in.assignments, as)
		in.resources[as.ResourceID] = Resource{ID: as.ResourceID, DisplayName: as.Resource, RoleName: as.RoleName}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(in.assignments) == 0 {
		return in, err
	}
	ids := make([]string, 0, len(in.resources))
	var roles []string
	for id, r := range in.resources {
		ids = append(ids, id)
		if r.RoleName != nil {
			roles = append(roles, *r.RoleName)
		}
	}
	rows, err = tx.Query(ctx, `
		SELECT coalesce(resource_id::text, ''), coalesce(role_name, ''), to_char(lower(valid_during), 'YYYY-MM-DD'),
			coalesce(to_char(upper(valid_during) - 1, 'YYYY-MM-DD'), ''), cost_rate::float8, currency
		FROM rate_card WHERE resource_id = ANY($1::uuid[]) OR role_name = ANY($2::text[])`, ids, roles)
	if err != nil {
		return in, err
	}
	for rows.Next() {
		var r rateRow
		if err := rows.Scan(&r.resourceID, &r.role, &r.from, &r.to, &r.cost, &r.currency); err != nil {
			rows.Close()
			return in, err
		}
		in.rates = append(in.rates, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return in, err
	}
	in.fx, err = loadFX(ctx, tx, currency)
	return in, err
}

// loadFX reads the manual exchange rates to or from a currency, by date.
func loadFX(ctx context.Context, tx pgx.Tx, currency string) ([]fxRow, error) {
	rows, err := tx.Query(ctx, `SELECT base, quote, to_char(rate_date, 'YYYY-MM-DD'), rate::float8
		FROM fx_rate WHERE base = $1 OR quote = $1 ORDER BY rate_date`, currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []fxRow
	for rows.Next() {
		var f fxRow
		if err := rows.Scan(&f.base, &f.quote, &f.date, &f.rate); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// costsOf computes the planned cost of a project's current plan. Rates apply
// on each item's planned start; without a project start date (no plan) the
// item's own start date, else today.
func costsOf(ctx context.Context, tx pgx.Tx, p Project) (ProjectCosts, error) {
	var items []WorkItem
	starts := map[string]string{}
	if p.StartDate != nil {
		plan, _, its, err := planOf(ctx, tx, p)
		if err != nil {
			return ProjectCosts{}, err
		}
		items, starts = its, startsOf(plan)
	} else {
		var err error
		if items, err = loadTree(ctx, tx, p.ID); err != nil {
			return ProjectCosts{}, err
		}
		today := time.Now().UTC().Format(time.DateOnly)
		for _, w := range items {
			starts[w.ID] = today
			if w.StartDate != nil {
				starts[w.ID] = *w.StartDate
			}
		}
	}
	return costsFor(ctx, tx, p, items, starts)
}

func costsFor(ctx context.Context, tx pgx.Tx, p Project, items []WorkItem, starts map[string]string) (ProjectCosts, error) {
	in, err := loadCostInputs(ctx, tx, p.ID, p.Currency)
	if err != nil {
		return ProjectCosts{}, err
	}
	return computeCosts(p, items, starts, in), nil
}

// ProjectCosts returns the planned cost of the project's plan.
func (s *Service) ProjectCosts(ctx context.Context, a Actor, projectKey string) (ProjectCosts, error) {
	var out ProjectCosts
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		out, err = costsOf(ctx, tx, p)
		return err
	})
	return out, err
}

const assignmentSelect = `SELECT a.id, a.work_item_id, a.resource_id, r.display_name, r.role_name, a.planned_hours::float8
	FROM assignment a JOIN resource r ON r.id = a.resource_id`

func scanAssignment(row pgx.Row) (Assignment, error) {
	var as Assignment
	err := row.Scan(&as.ID, &as.WorkItemID, &as.ResourceID, &as.Resource, &as.RoleName, &as.PlannedHours)
	return as, err
}

// ListAssignments returns the resources planned on a work item.
func (s *Service) ListAssignments(ctx context.Context, a Actor, ref string) ([]Assignment, error) {
	out := []Assignment{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := getItem(ctx, tx, ref, false)
		if err != nil {
			return err
		}
		if err := requireFor(ctx, tx, a, w.projectID, AccessRead, "work item"); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, assignmentSelect+` WHERE a.work_item_id = $1 ORDER BY lower(r.display_name), a.id`, w.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			as, err := scanAssignment(rows)
			if err != nil {
				return err
			}
			out = append(out, as)
		}
		return rows.Err()
	})
	return out, err
}

// SetAssignment plans a resource on a work item with planned hours
// (creates or replaces). Needs write access to the project.
func (s *Service) SetAssignment(ctx context.Context, a Actor, ref, resourceID string, hours *float64) (Assignment, error) {
	if hours == nil {
		return Assignment{}, apperr.Invalid("planned_hours", "required")
	}
	if *hours < 0 || *hours > 99999999 {
		return Assignment{}, apperr.Invalid("planned_hours", "must be between 0 and 99999999")
	}
	var as Assignment
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := getItem(ctx, tx, ref, true)
		if err != nil {
			return err
		}
		if err := requireFor(ctx, tx, a, w.projectID, AccessWrite, "work item"); err != nil {
			return err
		}
		if err := writableProject(ctx, tx, w.projectID); err != nil {
			return err
		}
		r, err := getResource(ctx, tx, resourceID)
		if err != nil {
			return err
		}
		before, err := scanAssignment(tx.QueryRow(ctx, assignmentSelect+` WHERE a.work_item_id = $1 AND a.resource_id = $2`, w.ID, r.ID))
		var prev any
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		default:
			prev = before
		}
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO assignment (tenant_id, work_item_id, resource_id, planned_hours)
			VALUES (app.current_tenant(), $1, $2, round($3::numeric, 2))
			ON CONFLICT (work_item_id, resource_id) DO UPDATE SET planned_hours = excluded.planned_hours
			RETURNING id`, w.ID, r.ID, *hours).Scan(&id); err != nil {
			return mapDBError(err)
		}
		if as, err = scanAssignment(tx.QueryRow(ctx, assignmentSelect+` WHERE a.id = $1`, id)); err != nil {
			return err
		}
		action := "create"
		if prev != nil {
			action = "update"
		}
		return audit(ctx, tx, a, "assignment", as.ID, action, prev, as)
	})
	return as, err
}

// RemoveAssignment takes a resource off a work item.
func (s *Service) RemoveAssignment(ctx context.Context, a Actor, ref, resourceID string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := getItem(ctx, tx, ref, true)
		if err != nil {
			return err
		}
		if err := requireFor(ctx, tx, a, w.projectID, AccessWrite, "work item"); err != nil {
			return err
		}
		if err := writableProject(ctx, tx, w.projectID); err != nil {
			return err
		}
		if !uuidRe.MatchString(resourceID) {
			return apperr.NotFound("assignment")
		}
		as, err := scanAssignment(tx.QueryRow(ctx, assignmentSelect+` WHERE a.work_item_id = $1 AND a.resource_id = $2`, w.ID, resourceID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("assignment")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM assignment WHERE id = $1`, as.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "assignment", as.ID, "delete", as, nil)
	})
}
