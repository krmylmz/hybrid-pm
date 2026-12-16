package project

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Earned value (FR-607, ADR 0014) against a baseline that holds costs:
//
//   - BAC: the baseline's planned cost (sum of each item's own cost).
//   - PV(t): each item's own baselined cost spread evenly over the working
//     days of its baselined dates (project calendar); a milestone's at its date.
//   - EV(t): each baselined item's own cost x its percent complete on day t
//     (percent_complete, else 100 % when the status is done, else 0 %).
//     Today and later use the item's current values; earlier days use the
//     progress history (progress_snapshot, ADR 0041): the last snapshot on
//     or before t, 0 % when there is none yet.
//     Work added after the baseline has no budget, so it earns nothing.
//   - AC(t): approved time entries up to t, at the cost recorded on them
//     (snapshot), converted to the project currency with the manual FX table.
//   - SV = EV - PV, CV = EV - AC, SPI = EV/PV, CPI = EV/AC,
//     EAC = BAC/CPI, ETC = EAC - AC, VAC = BAC - EAC, TCPI = (BAC-EV)/(BAC-AC).
//
// The S-curve (FR-805) has PV over the whole plan and AC and EV up to the
// status date.

// EVItem is one work item's earned value figures.
type EVItem struct {
	ID              string  `json:"id"`
	Key             string  `json:"key"` // "" when the item was deleted
	WBS             string  `json:"wbs"`
	Title           string  `json:"title"`
	InBaseline      bool    `json:"in_baseline"`
	BaselineStart   *string `json:"baseline_start"`
	BaselineFinish  *string `json:"baseline_finish"`
	PercentComplete float64 `json:"percent_complete"` // 0..100, as used
	BAC             float64 `json:"bac"`
	PV              float64 `json:"pv"`
	EV              float64 `json:"ev"`
	AC              float64 `json:"ac"`
}

// EVPoint is one point of the S-curve.
type EVPoint struct {
	Date string   `json:"date"`
	PV   float64  `json:"pv"`
	AC   *float64 `json:"ac"` // up to the status date
	EV   *float64 `json:"ev"` // up to the status date
}

// EarnedValue is a project's earned value analysis on a status date.
type EarnedValue struct {
	ProjectKey string   `json:"project_key"`
	Currency   string   `json:"currency"`
	Baseline   Baseline `json:"baseline"`
	StatusDate string   `json:"status_date"`

	BAC float64  `json:"bac"`
	PV  float64  `json:"pv"`
	EV  float64  `json:"ev"`
	AC  float64  `json:"ac"`
	SV  float64  `json:"sv"`
	CV  float64  `json:"cv"`
	SPI *float64 `json:"spi"` // nil when PV = 0
	CPI *float64 `json:"cpi"` // nil when AC = 0
	EAC *float64 `json:"eac"` // nil without CPI
	ETC *float64 `json:"etc"`
	VAC *float64 `json:"vac"`
	// TCPI: the cost performance needed on the remaining work to finish on budget.
	TCPI *float64 `json:"tcpi"`

	PercentPlanned  float64 `json:"percent_planned"`  // PV / BAC
	PercentComplete float64 `json:"percent_complete"` // EV / BAC

	Items    []EVItem  `json:"items"`
	Series   []EVPoint `json:"series"`
	Warnings []string  `json:"warnings,omitempty"`
}

// evBase is one baselined item.
type evBase struct {
	id, wbs, title string
	start, finish  schedule.Day
	cost           float64 // own (direct) cost
}

// evProgress is one current work item's progress.
type evProgress struct {
	key, wbs, title string
	percent         float64 // 0..1
}

// progSnap is an item's percent complete (0..1) at the end of a day.
type progSnap struct {
	day     schedule.Day
	percent float64
}

// percentAt is the last snapshot on or before t (hist sorted by day).
func percentAt(hist []progSnap, t schedule.Day) float64 {
	v := 0.0
	for _, h := range hist {
		if h.day > t {
			break
		}
		v = h.percent
	}
	return v
}

// acEntry is the cost of approved time on one item and day, project currency.
type acEntry struct {
	itemID string
	day    schedule.Day
	amount float64
}

// plannedShare is the part of an item's plan done by the end of day t.
func plannedShare(cal *schedule.Calendar, start, finish, t schedule.Day) float64 {
	switch {
	case t < start:
		return 0
	case t >= finish:
		return 1
	}
	total := cal.WorkingDaysBetween(start-1, finish)
	if total <= 0 {
		return 0
	}
	return float64(cal.WorkingDaysBetween(start-1, t)) / float64(total)
}

func ratio(a, b float64) *float64 {
	if b == 0 {
		return nil
	}
	v := math4(a / b)
	return &v
}

// math4 rounds an index to 4 decimals.
func math4(v float64) float64 { return math.Round(v*10000) / 10000 }

// computeEV is the pure part of earned value. items holds the current
// progress of every work item of the project (deleted ones too) by id;
// order is the current tree order for rows not in the baseline.
func computeEV(cal *schedule.Calendar, status, today schedule.Day, base []evBase, items map[string]evProgress, order []string, acs []acEntry, hist map[string][]progSnap) EarnedValue {
	out := EarnedValue{StatusDate: status.String(), Items: []EVItem{}, Series: []EVPoint{}}
	// pctOn: an item's percent complete on day t.
	pctOn := func(id string, t schedule.Day) float64 {
		if t >= today {
			return items[id].percent
		}
		return percentAt(hist[id], t)
	}
	acBy := map[string]float64{}
	for _, e := range acs {
		if e.day <= status {
			acBy[e.itemID] += e.amount
		}
	}
	seen := map[string]bool{}
	var first, last schedule.Day
	for i, b := range base {
		seen[b.id] = true
		if i == 0 || b.start < first {
			first = b.start
		}
		last = max(last, b.finish)
		pr := items[b.id]
		bs, bf := b.start.String(), b.finish.String()
		pc := pctOn(b.id, status)
		it := EVItem{ID: b.id, Key: pr.key, WBS: b.wbs, Title: b.title, InBaseline: true,
			BaselineStart: &bs, BaselineFinish: &bf, PercentComplete: round2(pc * 100),
			BAC: b.cost, PV: round2(b.cost * plannedShare(cal, b.start, b.finish, status)),
			EV: round2(b.cost * pc), AC: round2(acBy[b.id])}
		out.BAC += it.BAC
		out.PV += it.PV
		out.EV += it.EV
		out.AC += it.AC
		if it.BAC > 0 || it.AC > 0 {
			out.Items = append(out.Items, it)
		}
	}
	for _, id := range order {
		if seen[id] || acBy[id] == 0 {
			continue
		}
		seen[id] = true
		pr := items[id]
		it := EVItem{ID: id, Key: pr.key, WBS: pr.wbs, Title: pr.title, PercentComplete: round2(pr.percent * 100), AC: round2(acBy[id])}
		out.AC += it.AC
		out.Items = append(out.Items, it)
	}
	for id, v := range acBy { // time on items neither baselined nor live
		if !seen[id] && v != 0 {
			out.AC += round2(v)
			out.Items = append(out.Items, EVItem{ID: id, Title: items[id].title, AC: round2(v)})
		}
	}
	out.BAC, out.PV, out.EV, out.AC = round2(out.BAC), round2(out.PV), round2(out.EV), round2(out.AC)
	out.SV, out.CV = round2(out.EV-out.PV), round2(out.EV-out.AC)
	out.SPI, out.CPI = ratio(out.EV, out.PV), ratio(out.EV, out.AC)
	if out.CPI != nil && *out.CPI > 0 {
		eac := round2(out.BAC / (out.EV / out.AC))
		etc, vac := round2(eac-out.AC), round2(out.BAC-eac)
		out.EAC, out.ETC, out.VAC = &eac, &etc, &vac
	}
	out.TCPI = ratio(out.BAC-out.EV, out.BAC-out.AC)
	if out.BAC > 0 {
		out.PercentPlanned = round2(out.PV / out.BAC * 100)
		out.PercentComplete = round2(out.EV / out.BAC * 100)
	}

	// S-curve: weekly from the baseline start to the later of its finish and
	// the status date, plus the status date itself.
	if len(base) == 0 {
		return out
	}
	end := max(last, status)
	step := schedule.Day(7)
	for (end-first)/step > 200 {
		step *= 2
	}
	pvAt := func(t schedule.Day) float64 {
		v := 0.0
		for _, b := range base {
			v += round2(b.cost * plannedShare(cal, b.start, b.finish, t))
		}
		return round2(v)
	}
	acAt := func(t schedule.Day) *float64 {
		if t > status {
			return nil
		}
		v := 0.0
		for _, e := range acs {
			if e.day <= t {
				v += e.amount
			}
		}
		v = round2(v)
		return &v
	}
	days := []schedule.Day{}
	for t := first - 1; ; t += step {
		if t >= end {
			days = append(days, end)
			break
		}
		days = append(days, t)
	}
	if !slices.Contains(days, status) {
		days = append(days, status)
		slices.Sort(days)
	}
	evAt := func(t schedule.Day) *float64 {
		if t > status {
			return nil
		}
		if t == status {
			v := out.EV
			return &v
		}
		v := 0.0
		for _, b := range base {
			v += round2(b.cost * pctOn(b.id, t))
		}
		v = round2(v)
		return &v
	}
	for _, t := range days {
		out.Series = append(out.Series, EVPoint{Date: t.String(), PV: pvAt(t), AC: acAt(t), EV: evAt(t)})
	}
	return out
}

// EarnedValue analyses the project against a baseline (its newest costed
// one when baselineID is "") on a status date (today when "").
func (s *Service) EarnedValue(ctx context.Context, a Actor, projectKey, baselineID, statusDate string) (EarnedValue, error) {
	status := schedule.Day(time.Now().UTC().Unix() / 86400)
	if statusDate != "" {
		d, err := schedule.ParseDay(statusDate)
		if err != nil {
			return EarnedValue{}, apperr.Invalid("date", "must be a date in YYYY-MM-DD form")
		}
		status = d
	}
	var out EarnedValue
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		if baselineID == "" {
			err := tx.QueryRow(ctx, `SELECT id FROM baseline WHERE project_id = $1 AND currency IS NOT NULL
				ORDER BY created_at DESC, id LIMIT 1`, p.ID).Scan(&baselineID)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.Invalid("baseline", "take a baseline with costs first")
			}
			if err != nil {
				return err
			}
		}
		b, bProject, err := getBaseline(ctx, tx, a, baselineID, AccessRead)
		if err != nil {
			return err
		}
		if bProject != p.ID {
			return apperr.NotFound("baseline")
		}
		if b.Currency == nil {
			return apperr.Invalid("baseline", "this baseline was taken before costs were recorded; take a new one")
		}
		var calendarID *string
		if err := tx.QueryRow(ctx, `SELECT calendar_id FROM project WHERE id = $1`, p.ID).Scan(&calendarID); err != nil {
			return err
		}
		cal, err := loadCalendar(ctx, tx, calendarID)
		if err != nil {
			return err
		}
		base, err := loadEVBase(ctx, tx, b.ID)
		if err != nil {
			return err
		}
		// The project currency may have changed since the baseline (ADR 0034).
		factor, ok, fxWarn, err := baselineFX(ctx, tx, b, p.Currency)
		if err != nil {
			return err
		}
		if !ok {
			return apperr.Invalid("baseline", "%s", fxWarn)
		}
		for i := range base {
			base[i].cost *= factor
		}
		items, order, err := loadProgress(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		acs, warn, err := loadActuals(ctx, tx, p, status)
		if err != nil {
			return err
		}
		hist, err := loadProgressHistory(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		today := schedule.Day(time.Now().UTC().Unix() / 86400)
		out = computeEV(cal, status, today, base, items, order, acs, hist)
		out.ProjectKey, out.Currency, out.Baseline = p.Key, p.Currency, b
		out.Warnings = append(out.Warnings, warn...)
		if fxWarn != "" {
			out.Warnings = append(out.Warnings, fxWarn)
		}
		return nil
	})
	return out, err
}

func loadEVBase(ctx context.Context, tx pgx.Tx, baselineID string) ([]evBase, error) {
	rows, err := tx.Query(ctx, `SELECT work_item_id, wbs, title, to_char(start_date, 'YYYY-MM-DD'),
		to_char(finish_date, 'YYYY-MM-DD'), coalesce(direct_cost, 0)::float8
		FROM baseline_item WHERE baseline_id = $1 ORDER BY start_date, wbs`, baselineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []evBase
	for rows.Next() {
		var b evBase
		var s, f string
		if err := rows.Scan(&b.id, &b.wbs, &b.title, &s, &f, &b.cost); err != nil {
			return nil, err
		}
		if b.start, err = schedule.ParseDay(s); err != nil {
			return nil, err
		}
		if b.finish, err = schedule.ParseDay(f); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// loadProgress reads every work item's progress (deleted ones too, without
// a key) and the live items' tree order.
func loadProgress(ctx context.Context, tx pgx.Tx, projectID string) (map[string]evProgress, []string, error) {
	live, err := loadTree(ctx, tx, projectID)
	if err != nil {
		return nil, nil, err
	}
	out := make(map[string]evProgress, len(live))
	order := make([]string, len(live))
	for i, w := range live {
		order[i] = w.ID
		out[w.ID] = evProgress{key: w.Key, wbs: w.WBS, title: w.Title, percent: percentOf(w.PercentComplete, w.Status)}
	}
	rows, err := tx.Query(ctx, `SELECT id, title, status, percent_complete FROM work_item
		WHERE project_id = $1 AND deleted_at IS NOT NULL`, projectID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title, status string
		var pct *int
		if err := rows.Scan(&id, &title, &status, &pct); err != nil {
			return nil, nil, err
		}
		out[id] = evProgress{title: title, percent: percentOf(pct, status)}
	}
	return out, order, rows.Err()
}

// loadProgressHistory reads the project's progress snapshots by item,
// oldest first (ADR 0041).
func loadProgressHistory(ctx context.Context, tx pgx.Tx, projectID string) (map[string][]progSnap, error) {
	rows, err := tx.Query(ctx, `SELECT s.work_item_id, to_char(s.day, 'YYYY-MM-DD'), s.percent_complete, s.status
		FROM progress_snapshot s JOIN work_item w ON w.id = s.work_item_id
		WHERE w.project_id = $1 ORDER BY s.day`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]progSnap{}
	for rows.Next() {
		var id, day, status string
		var pct *int
		if err := rows.Scan(&id, &day, &pct, &status); err != nil {
			return nil, err
		}
		d, err := schedule.ParseDay(day)
		if err != nil {
			return nil, err
		}
		out[id] = append(out[id], progSnap{day: d, percent: percentOf(pct, status)})
	}
	return out, rows.Err()
}

// percentOf: the reported percent, else 100 % when done, else 0.
func percentOf(pct *int, status string) float64 {
	switch {
	case pct != nil:
		return float64(*pct) / 100
	case status == "done":
		return 1
	}
	return 0
}

// loadActuals reads the cost of approved time up to the status date in the
// project currency. Entries without a recorded cost, or in a currency with
// no FX rate, are left out and reported.
func loadActuals(ctx context.Context, tx pgx.Tx, p Project, status schedule.Day) ([]acEntry, []string, error) {
	fx, err := loadFX(ctx, tx, p.Currency)
	if err != nil {
		return nil, nil, err
	}
	conv := costInputs{fx: fx}
	rows, err := tx.Query(ctx, `SELECT t.work_item_id, to_char(t.entry_date, 'YYYY-MM-DD'), t.cost_amount::float8, t.currency
		FROM time_entry t JOIN work_item w ON w.id = t.work_item_id
		WHERE w.project_id = $1 AND t.status = 'approved' AND t.entry_date <= $2::date
		ORDER BY t.entry_date`, p.ID, status.String())
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []acEntry
	noCost, noFX := 0, map[string]bool{}
	for rows.Next() {
		var id, day string
		var amount *float64
		var cur *string
		if err := rows.Scan(&id, &day, &amount, &cur); err != nil {
			return nil, nil, err
		}
		if amount == nil || cur == nil {
			noCost++
			continue
		}
		rate, ok := conv.fxOn(*cur, p.Currency, day)
		if !ok {
			noFX[*cur+"->"+p.Currency] = true
			continue
		}
		d, err := schedule.ParseDay(day)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, acEntry{itemID: id, day: d, amount: *amount * rate})
	}
	var warn []string
	if noCost > 0 {
		warn = append(warn, strconv.Itoa(noCost)+" approved time entries have no recorded cost and are left out of AC")
	}
	for pair := range noFX {
		warn = append(warn, "no exchange rate "+pair+" for some time entries; they are left out of AC")
	}
	return out, warn, rows.Err()
}
