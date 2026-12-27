package project

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Baselines (FR-405): named, frozen copies of a project's plan. Taking one
// copies the current plan as the schedule preview computes it (the dates
// the Gantt shows), plus each item's duration, effort and story points.
// A project keeps any number of them and compares its plan to any one.
// Since migration 0006 a baseline also freezes each item's planned hours
// and planned cost in the project currency (FR-603, ADR 0013).

// Baseline is one saved copy of a project's plan.
type Baseline struct {
	ID         string  `json:"id"`
	ProjectKey string  `json:"project_key"`
	Name       string  `json:"name"`
	Note       *string `json:"note"`
	StartDate  string  `json:"start_date"`
	FinishDate string  `json:"finish_date"`
	// Currency of the frozen costs; nil for baselines taken before costs.
	Currency *string `json:"currency"`
	// PlannedCost: the project's planned cost when taken; nil without costs.
	PlannedCost *float64  `json:"planned_cost"`
	Items       int       `json:"items"`
	CreatedBy   *string   `json:"created_by"` // display name
	CreatedAt   time.Time `json:"created_at"`
}

type BaselineCreate struct {
	Name string  `json:"name"`
	Note *string `json:"note"`
}

type BaselinePatch struct {
	Name Opt[string] `json:"name"`
	Note Opt[string] `json:"note"`
}

// BaselineRow compares one item's plan with the baseline. Variances are in
// working days of the project calendar; positive = later than the baseline.
type BaselineRow struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	WBS     string `json:"wbs"`
	Title   string `json:"title"`
	Type    string `json:"type"`
	Summary bool   `json:"summary"`
	// State: unchanged, changed, added (not in the baseline) or removed
	// (in the baseline, deleted since).
	State string `json:"state"`

	BaselineStart    *string  `json:"baseline_start"`
	BaselineFinish   *string  `json:"baseline_finish"`
	BaselineDuration *int     `json:"baseline_duration_days"`
	BaselineEstimate *float64 `json:"baseline_estimate_hours"`
	Start            *string  `json:"start_date"`
	Finish           *string  `json:"finish_date"`
	Duration         *int     `json:"duration_days"`
	Estimate         *float64 `json:"estimate_hours"`
	StartVariance    *int     `json:"start_variance_days"`
	FinishVariance   *int     `json:"finish_variance_days"`
	DurationVariance *int     `json:"duration_variance_days"`
	EstimateVariance *float64 `json:"estimate_variance_hours"`
	// Planned cost (with the subtree) in the project currency. The
	// baseline side is nil for baselines taken before costs existed.
	BaselineCost *float64 `json:"baseline_cost"`
	Cost         *float64 `json:"planned_cost"`
	CostVariance *float64 `json:"cost_variance"` // positive = more expensive
}

// BaselineComparison is the plan against one baseline.
type BaselineComparison struct {
	Baseline       Baseline      `json:"baseline"`
	FinishDate     string        `json:"finish_date"`          // current plan
	FinishVariance int           `json:"finish_variance_days"` // project finish, working days
	PlannedCost    float64       `json:"planned_cost"`         // current plan, project currency
	CostVariance   *float64      `json:"cost_variance"`        // nil when the baseline has no costs
	Items          []BaselineRow `json:"items"`
	// Warnings: e.g. baseline costs in another currency that could not be converted.
	Warnings []string `json:"warnings,omitempty"`
}

// baselineFX converts a baseline's frozen costs to the project currency
// after the project currency changed (ADR 0034): the manual FX rate on or
// before the day the baseline was taken. ok is false, with a warning, when
// no such rate exists; factor is 1 when the currencies are the same.
func baselineFX(ctx context.Context, tx pgx.Tx, b Baseline, projectCurrency string) (factor float64, ok bool, warning string, err error) {
	if b.Currency == nil || *b.Currency == projectCurrency {
		return 1, true, "", nil
	}
	fx, err := loadFX(ctx, tx, projectCurrency)
	if err != nil {
		return 0, false, "", err
	}
	conv := costInputs{fx: fx}
	day := b.CreatedAt.UTC().Format(time.DateOnly)
	rate, ok := conv.fxOn(*b.Currency, projectCurrency, day)
	if !ok {
		return 0, false, "baseline costs are in " + *b.Currency + "; no exchange rate " + *b.Currency + "->" + projectCurrency + //servertext
			" on or before " + day + ", so they are not compared (add the rate or take a new baseline)", nil
	}
	return rate, true, "baseline costs converted from " + *b.Currency + " with the rate of " + day, nil //servertext
}

const baselineCols = `b.id, p.key, b.name, b.note, to_char(b.start_date, 'YYYY-MM-DD'), to_char(b.finish_date, 'YYYY-MM-DD'),
	b.currency, CASE WHEN b.currency IS NOT NULL THEN (SELECT coalesce(sum(i.direct_cost), 0)::float8 FROM baseline_item i WHERE i.baseline_id = b.id) END,
	(SELECT count(*) FROM baseline_item i WHERE i.baseline_id = b.id), u.display_name, b.created_at`

const baselineFrom = ` FROM baseline b JOIN project p ON p.id = b.project_id LEFT JOIN app_user u ON u.id = b.created_by`

func scanBaseline(row pgx.Row, extra ...any) (Baseline, error) {
	var b Baseline
	err := row.Scan(append([]any{&b.ID, &b.ProjectKey, &b.Name, &b.Note, &b.StartDate, &b.FinishDate,
		&b.Currency, &b.PlannedCost, &b.Items, &b.CreatedBy, &b.CreatedAt}, extra...)...)
	return b, err
}

// getBaseline loads a baseline and checks the actor's access to its project.
func getBaseline(ctx context.Context, tx pgx.Tx, a Actor, id string, need Access) (Baseline, string, error) {
	if !uuidRe.MatchString(id) {
		return Baseline{}, "", apperr.NotFound("baseline")
	}
	var projectID string
	b, err := scanBaseline(tx.QueryRow(ctx, `SELECT `+baselineCols+`, b.project_id`+baselineFrom+` WHERE b.id = $1`, id), &projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, "", apperr.NotFound("baseline")
	}
	if err != nil {
		return b, "", err
	}
	return b, projectID, requireFor(ctx, tx, a, projectID, need, "baseline")
}

func validBaselineName(n string) (string, error) {
	n = trimmed(n)
	if n == "" || len(n) > 100 {
		return "", apperr.Invalid("name", "required, at most 100 characters")
	}
	return n, nil
}

// ListBaselines returns the project's baselines, newest first.
func (s *Service) ListBaselines(ctx context.Context, a Actor, projectKey string) ([]Baseline, error) {
	out := []Baseline{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+baselineCols+baselineFrom+` WHERE b.project_id = $1 ORDER BY b.created_at DESC, b.name`, p.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			b, err := scanBaseline(rows)
			if err != nil {
				return err
			}
			out = append(out, b)
		}
		return rows.Err()
	})
	return out, err
}

// CreateBaseline takes a baseline of the project's current plan. Project
// managers only; the project must not be archived.
func (s *Service) CreateBaseline(ctx context.Context, a Actor, projectKey string, in BaselineCreate) (Baseline, error) {
	name, err := validBaselineName(in.Name)
	if err != nil {
		return Baseline{}, err
	}
	var b Baseline
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessManage)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		plan, _, items, err := planOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return apperr.Invalid("project", "the project has no work items to baseline")
		}
		costs, err := costsFor(ctx, tx, p, items, startsOf(plan))
		if err != nil {
			return err
		}
		costByID := make(map[string]CostItem, len(costs.Items))
		for _, c := range costs.Items {
			costByID[c.ID] = c
		}
		var id string
		err = tx.QueryRow(ctx, `
			INSERT INTO baseline (tenant_id, project_id, name, note, start_date, finish_date, created_by, currency)
			VALUES (app.current_tenant(), $1, $2, nullif(trim($3), ''), $4::date, $5::date, $6, $7) RETURNING id`,
			p.ID, name, in.Note, plan.StartDate, plan.FinishDate, nilIfEmpty(a.UserID), p.Currency).Scan(&id)
		if isUnique(err) {
			return apperr.Conflict("baseline_name_taken", "the project already has a baseline with this name")
		}
		if err != nil {
			return err
		}
		byID := make(map[string]WorkItem, len(items))
		for _, w := range items {
			byID[w.ID] = w
		}
		n := len(plan.Items)
		ids, wbs, titles, types := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
		summaries := make([]bool, n)
		startDays, finishes := make([]string, n), make([]string, n)
		durations := make([]int, n)
		estimates, points := make([]*float64, n), make([]*float64, n)
		hours, cost, direct := make([]float64, n), make([]float64, n), make([]float64, n)
		for i, it := range plan.Items {
			w, c := byID[it.ID], costByID[it.ID]
			ids[i], wbs[i], titles[i], types[i], summaries[i] = it.ID, it.WBS, it.Title, it.Type, it.Summary
			startDays[i], finishes[i], durations[i] = it.StartDate, it.FinishDate, it.Duration
			estimates[i], points[i] = w.EstimateHours, w.StoryPoints
			hours[i], cost[i], direct[i] = c.PlannedHours, c.PlannedCost, c.DirectCost
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO baseline_item (tenant_id, baseline_id, work_item_id, wbs, title, item_type, is_summary,
				start_date, finish_date, duration_days, estimate_hours, story_points, planned_hours, planned_cost, direct_cost)
			SELECT app.current_tenant(), $1, v.id, v.wbs, v.title, v.typ, v.summary, v.s, v.f, v.d, v.e, v.sp, v.h, v.c, v.dc
			FROM unnest($2::uuid[], $3::text[], $4::text[], $5::text[], $6::bool[], $7::date[], $8::date[],
				$9::int[], $10::numeric[], $11::numeric[], $12::numeric[], $13::numeric[], $14::numeric[])
				AS v(id, wbs, title, typ, summary, s, f, d, e, sp, h, c, dc)`,
			id, ids, wbs, titles, types, summaries, startDays, finishes, durations, estimates, points, hours, cost, direct); err != nil {
			return err
		}
		if b, _, err = getBaseline(ctx, tx, a, id, AccessRead); err != nil {
			return err
		}
		return audit(ctx, tx, a, "baseline", b.ID, "create", nil, b)
	})
	return b, err
}

// UpdateBaseline renames a baseline or changes its note; its items never change.
func (s *Service) UpdateBaseline(ctx context.Context, a Actor, id string, in BaselinePatch) (Baseline, error) {
	var b Baseline
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, _, err := getBaseline(ctx, tx, a, id, AccessManage)
		if err != nil {
			return err
		}
		name := before.Name
		if in.Name.Set {
			if name, err = validBaselineName(in.Name.V); err != nil || !in.Name.Valid {
				return apperr.Invalid("name", "required, at most 100 characters")
			}
		}
		note := before.Note
		if in.Note.Set {
			note = ptrOf(in.Note)
		}
		_, err = tx.Exec(ctx, `UPDATE baseline SET name = $2, note = nullif(trim($3), '') WHERE id = $1`, before.ID, name, note)
		if isUnique(err) {
			return apperr.Conflict("baseline_name_taken", "the project already has a baseline with this name")
		}
		if err != nil {
			return err
		}
		if b, _, err = getBaseline(ctx, tx, a, id, AccessRead); err != nil {
			return err
		}
		return audit(ctx, tx, a, "baseline", b.ID, "update", before, b)
	})
	return b, err
}

// DeleteBaseline removes a baseline with its items.
func (s *Service) DeleteBaseline(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		b, _, err := getBaseline(ctx, tx, a, id, AccessManage)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM baseline WHERE id = $1`, b.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "baseline", b.ID, "delete", b, nil)
	})
}

type baselineItem struct {
	wbs, title, typ  string
	summary          bool
	start, finish    string
	duration         int
	estimate, points *float64
	cost             *float64 // with the subtree; nil before 0006
}

// CompareBaseline compares the project's current plan with a baseline.
func (s *Service) CompareBaseline(ctx context.Context, a Actor, id string) (BaselineComparison, error) {
	var out BaselineComparison
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		b, projectID, err := getBaseline(ctx, tx, a, id, AccessRead)
		if err != nil {
			return err
		}
		out.Baseline = b
		var key string
		if err := tx.QueryRow(ctx, `SELECT key FROM project WHERE id = $1`, projectID).Scan(&key); err != nil {
			return err
		}
		p, err := getProject(ctx, tx, key)
		if err != nil {
			return err
		}
		plan, cal, items, err := planOf(ctx, tx, p)
		if err != nil {
			return err
		}
		base := map[string]baselineItem{}
		var order []string
		rows, err := tx.Query(ctx, `SELECT work_item_id, wbs, title, item_type, is_summary,
			to_char(start_date, 'YYYY-MM-DD'), to_char(finish_date, 'YYYY-MM-DD'), duration_days,
			estimate_hours::float8, story_points::float8, planned_cost::float8
			FROM baseline_item WHERE baseline_id = $1`, b.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			var bi baselineItem
			if err := rows.Scan(&id, &bi.wbs, &bi.title, &bi.typ, &bi.summary, &bi.start, &bi.finish,
				&bi.duration, &bi.estimate, &bi.points, &bi.cost); err != nil {
				rows.Close()
				return err
			}
			base[id] = bi
			order = append(order, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		costs, err := costsFor(ctx, tx, p, items, startsOf(plan))
		if err != nil {
			return err
		}
		factor, ok, warn, err := baselineFX(ctx, tx, b, p.Currency)
		if err != nil {
			return err
		}
		if factor != 1 || !ok {
			for id, bi := range base {
				if bi.cost != nil {
					if ok {
						v := round2(*bi.cost * factor)
						bi.cost = &v
					} else {
						bi.cost = nil
					}
					base[id] = bi
				}
			}
			if b.PlannedCost != nil {
				if ok {
					v := round2(*b.PlannedCost * factor)
					b.PlannedCost = &v
				} else {
					b.PlannedCost = nil
				}
			}
		}
		out = compareBaseline(b, plan, items, base, order, cal, costs)
		if warn != "" {
			out.Warnings = append(out.Warnings, warn)
		}
		return nil
	})
	return out, err
}

// compareBaseline is the pure part of CompareBaseline. Rows follow the
// current plan's tree order; removed items come last in baseline order.
func compareBaseline(b Baseline, plan ScheduleResult, items []WorkItem, base map[string]baselineItem, order []string, cal *schedule.Calendar, costs ProjectCosts) BaselineComparison {
	out := BaselineComparison{Baseline: b, FinishDate: plan.FinishDate, PlannedCost: costs.PlannedCost, Items: []BaselineRow{}}
	if b.PlannedCost != nil {
		v := round2(costs.PlannedCost - *b.PlannedCost)
		out.CostVariance = &v
	}
	costOf := make(map[string]float64, len(costs.Items))
	for _, c := range costs.Items {
		costOf[c.ID] = c.PlannedCost
	}
	days := func(from, to string) *int {
		f, err1 := schedule.ParseDay(from)
		t, err2 := schedule.ParseDay(to)
		if err1 != nil || err2 != nil {
			return nil
		}
		v := cal.WorkingDaysBetween(f, t)
		return &v
	}
	if v := days(b.FinishDate, plan.FinishDate); v != nil {
		out.FinishVariance = *v
	}
	estimates := make(map[string]*float64, len(items))
	for _, w := range items {
		estimates[w.ID] = w.EstimateHours
	}
	seen := map[string]bool{}
	for _, it := range plan.Items {
		seen[it.ID] = true
		start, finish, dur := it.StartDate, it.FinishDate, it.Duration
		cost := costOf[it.ID]
		r := BaselineRow{ID: it.ID, Key: it.Key, WBS: it.WBS, Title: it.Title, Type: it.Type, Summary: it.Summary,
			Start: &start, Finish: &finish, Duration: &dur, Estimate: estimates[it.ID], Cost: &cost, State: "added"}
		if bi, ok := base[it.ID]; ok {
			bs, bf, bd := bi.start, bi.finish, bi.duration
			r.BaselineStart, r.BaselineFinish, r.BaselineDuration, r.BaselineEstimate = &bs, &bf, &bd, bi.estimate
			r.StartVariance, r.FinishVariance = days(bs, start), days(bf, finish)
			dv := dur - bd
			r.DurationVariance = &dv
			if r.Estimate != nil && bi.estimate != nil {
				ev := *r.Estimate - *bi.estimate
				r.EstimateVariance = &ev
			}
			r.BaselineCost = bi.cost
			if bi.cost != nil {
				cv := round2(cost - *bi.cost)
				r.CostVariance = &cv
			}
			r.State = "unchanged"
			if bs != start || bf != finish || bd != dur || !sameFloat(r.Estimate, bi.estimate) || (bi.cost != nil && *bi.cost != cost) {
				r.State = "changed"
			}
		}
		out.Items = append(out.Items, r)
	}
	for _, id := range order {
		if seen[id] {
			continue
		}
		bi := base[id]
		bs, bf, bd := bi.start, bi.finish, bi.duration
		out.Items = append(out.Items, BaselineRow{ID: id, WBS: bi.wbs, Title: bi.title, Type: bi.typ, Summary: bi.summary,
			State: "removed", BaselineStart: &bs, BaselineFinish: &bf, BaselineDuration: &bd, BaselineEstimate: bi.estimate,
			BaselineCost: bi.cost})
	}
	return out
}

func sameFloat(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// startsOf maps each item of a plan to its planned start.
func startsOf(plan ScheduleResult) map[string]string {
	m := make(map[string]string, len(plan.Items))
	for _, it := range plan.Items {
		m[it.ID] = it.StartDate
	}
	return m
}
