package project

import (
	"context"
	"errors"
	"math"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Business trips (ADR 0052).
//
//   - A trip belongs to a project; each traveller on it has their own dates,
//     estimated costs, answer and status: draft → pending (sent to the
//     person) → accepted → active → done. A declined plan goes back to draft
//     with the reason; cancelled ends it. Managers plan and activate, only
//     the traveller answers.
//   - Changing the dates or the destination of an answered plan asks the
//     traveller again (and releases what was reserved).
//   - Actual costs are cost_entry rows (ADR 0045) with a travel heading, so
//     the hakediş comparison and its locks see them too.
//   - Figures per heading: see computeTravel.

// TravelKinds are the headings of the travel budget, in display order.
var TravelKinds = []string{"ticket", "accommodation", "per_diem", "vehicle", "visa", "other"}

var countryRe = regexp.MustCompile(`^[A-Z]{2}$`)

// TravelFigures is one heading of the travel budget (project currency).
type TravelFigures struct {
	Kind      string  `json:"kind"` // "" = total
	Budget    float64 `json:"budget"`
	Actual    float64 `json:"actual"`
	Reserved  float64 `json:"reserved"`  // active trips: estimate not spent yet
	Queued    float64 `json:"queued"`    // pending and accepted trips: estimate not spent yet
	Remaining float64 `json:"remaining"` // budget - actual - reserved
	Level     string  `json:"level"`     // none, green, amber, red
}

// TravelDays counts person-days (calendar days, both ends included).
type TravelDays struct {
	Budget    *int `json:"budget"` // nil: not limited
	Used      int  `json:"used"`
	Reserved  int  `json:"reserved"`
	Queued    int  `json:"queued"`
	Remaining *int `json:"remaining"`
}

type TravelSummary struct {
	Currency string          `json:"currency"`
	AsOf     string          `json:"as_of"`
	Kinds    []TravelFigures `json:"kinds"`
	Total    TravelFigures   `json:"total"`
	Days     TravelDays      `json:"days"`
	// MissingFX lists currency pairs ("USD->TRY") without a rate; amounts in
	// them are left out.
	MissingFX []string `json:"missing_fx"`
}

type TripCost struct {
	Kind       string  `json:"kind"`
	Quantity   float64 `json:"quantity"`
	UnitAmount float64 `json:"unit_amount"`
	Currency   string  `json:"currency"`
	// FromTable: a per diem that follows the country's rate until the trip
	// is activated (ADR 0054); amount and currency then come from the table.
	FromTable bool `json:"from_table"`
}

type TripExpense struct {
	ID          string  `json:"id"`
	Date        string  `json:"date"`
	Kind        string  `json:"kind"`
	Description string  `json:"description"`
	Amount      float64 `json:"amount"`
	Currency    string  `json:"currency"`
	Locked      bool    `json:"locked"` // on or before the last approved billing
}

// TripConflict is another absence of the traveller on the same days. What
// kind of leave, or where the other trip goes, is not told.
type TripConflict struct {
	Kind      string `json:"kind"` // leave, trip
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

type TripTraveller struct {
	ID            string         `json:"id"`
	ResourceID    string         `json:"resource_id"`
	UserID        *string        `json:"user_id"`
	Name          string         `json:"name"`
	StartDate     string         `json:"start_date"`
	EndDate       string         `json:"end_date"`
	Days          int            `json:"days"`
	Status        string         `json:"status"`
	DeclineReason *string        `json:"decline_reason"`
	RespondedAt   *time.Time     `json:"responded_at"`
	ActivatedAt   *time.Time     `json:"activated_at"`
	Costs         []TripCost     `json:"costs"`
	Expenses      []TripExpense  `json:"expenses"`
	Estimate      float64        `json:"estimate"` // project currency
	Actual        float64        `json:"actual"`   // project currency
	Conflicts     []TripConflict `json:"conflicts"`
	// OverBudget lists the headings whose remaining budget does not cover
	// this person's plan (not active yet): a warning, never a block.
	OverBudget []string `json:"over_budget"`
	// VisaRequired: set by the planner, seen by managers and the traveller.
	VisaRequired bool `json:"visa_required"`
	// Documents: reads only, for managers (verdict) and the traveller.
	Documents *TripDocuments `json:"documents,omitempty"`
}

type Trip struct {
	ID            string          `json:"id"`
	ProjectKey    string          `json:"project_key"`
	ProjectName   string          `json:"project_name"`
	Currency      string          `json:"currency"` // of the project
	WorkItemID    *string         `json:"work_item_id"`
	WorkItemKey   *string         `json:"work_item_key"`
	WorkItemTitle *string         `json:"work_item_title"`
	Purpose       string          `json:"purpose"`
	City          string          `json:"city"`
	Country       string          `json:"country"`
	Note          *string         `json:"note"`
	CreatedBy     *string         `json:"created_by"`
	Travellers    []TripTraveller `json:"travellers"`

	projectID, createdByID string
}

// ProjectTravel is a project's Seyahat tab.
type ProjectTravel struct {
	ProjectKey string `json:"project_key"`
	TravelSummary
	Trips []Trip `json:"trips"`
}

type TravellerInput struct {
	UserID    string     `json:"user_id"`
	StartDate string     `json:"start_date"`
	EndDate   string     `json:"end_date"`
	Costs     []TripCost `json:"costs"`
	Visa      bool       `json:"visa_required"`
}

type TripInput struct {
	Purpose    string           `json:"purpose"`
	City       string           `json:"city"`
	Country    string           `json:"country"`
	WorkItem   *string          `json:"work_item"`
	Note       *string          `json:"note"`
	Travellers []TravellerInput `json:"travellers"`
}

type TripPatch struct {
	Purpose  Opt[string] `json:"purpose"`
	City     Opt[string] `json:"city"`
	Country  Opt[string] `json:"country"`
	WorkItem Opt[string] `json:"work_item"`
	Note     Opt[string] `json:"note"`
}

type TravellerPatch struct {
	StartDate Opt[string]     `json:"start_date"`
	EndDate   Opt[string]     `json:"end_date"`
	Costs     Opt[[]TripCost] `json:"costs"`
	Visa      Opt[bool]       `json:"visa_required"`
}

type TripAnswer struct {
	Reason string `json:"reason"`
}

type TripExpenseInput struct {
	Date        string   `json:"date"`
	Kind        string   `json:"kind"`
	Description string   `json:"description"`
	Amount      *float64 `json:"amount"`
	Currency    string   `json:"currency"`
}

type TravelSettings struct {
	Days *int `json:"days"` // null = not limited
}

func checkLineTravel(category, kind string) error {
	if category != "expense" {
		return apperr.Invalid("travel_kind", "only expense lines have a travel heading")
	}
	return checkTravelKind("travel_kind", kind)
}

func checkTravelKind(field, kind string) error {
	if !slices.Contains(TravelKinds, kind) {
		return apperr.Invalid(field, "must be ticket, accommodation, per_diem, vehicle, visa or other")
	}
	return nil
}

// ---------------------------------------------------------------- figures

// travelAmount is a budget line, or one traveller's estimate or actual cost
// under a heading, in the project currency.
type travelAmount struct {
	traveller string // "" = a budget line, or a cost without a trip
	kind      string
	amount    float64
}

// computeTravel compares the travel budget with trips, per heading.
//
//	reserved = what active travellers' estimates exceed their actual costs by
//	queued   = the same for pending and accepted ones
//	remaining = budget - actual - reserved
//
// The part of an estimate that is already spent is counted once, as actual;
// done and cancelled trips reserve nothing, drafts count nowhere.
func computeTravel(budget, estimates, actuals []travelAmount, status map[string]string, warn, alert int) ([]TravelFigures, TravelFigures) {
	type key struct{ traveller, kind string }
	figs := make([]TravelFigures, len(TravelKinds))
	at := func(kind string) *TravelFigures {
		i := slices.Index(TravelKinds, kind)
		if i < 0 {
			i = len(TravelKinds) - 1
		}
		return &figs[i]
	}
	for i, k := range TravelKinds {
		figs[i].Kind = k
	}
	for _, b := range budget {
		at(b.kind).Budget += b.amount
	}
	open := map[key]float64{}
	for _, e := range estimates {
		open[key{e.traveller, e.kind}] += e.amount
	}
	for _, a := range actuals {
		at(a.kind).Actual += a.amount
		if a.traveller != "" {
			open[key{a.traveller, a.kind}] -= a.amount
		}
	}
	for k, v := range open {
		if v <= 0 {
			continue
		}
		switch status[k.traveller] {
		case "active":
			at(k.kind).Reserved += v
		case "pending", "accepted":
			at(k.kind).Queued += v
		}
	}
	var total TravelFigures
	for i := range figs {
		f := &figs[i]
		total.Budget += f.Budget
		total.Actual += f.Actual
		total.Reserved += f.Reserved
		total.Queued += f.Queued
		f.finish(warn, alert)
	}
	total.finish(warn, alert)
	return figs, total
}

// overBudget finds, for travellers who are not active yet, the headings
// where activating them would need more than what remains.
func overBudget(figs []TravelFigures, estimates, actuals []travelAmount, status map[string]string) map[string][]string {
	open := map[string]map[string]float64{}
	for _, e := range estimates {
		if st := status[e.traveller]; st != "draft" && st != "pending" && st != "accepted" {
			continue
		}
		if open[e.traveller] == nil {
			open[e.traveller] = map[string]float64{}
		}
		open[e.traveller][e.kind] += e.amount
	}
	for _, a := range actuals {
		if m := open[a.traveller]; m != nil {
			m[a.kind] -= a.amount
		}
	}
	out := map[string][]string{}
	for id, m := range open {
		for _, f := range figs { // in display order
			if v := round2(m[f.Kind]); v > 0 && v > f.Remaining {
				out[id] = append(out[id], f.Kind)
			}
		}
	}
	return out
}

func (f *TravelFigures) finish(warn, alert int) {
	f.Budget, f.Actual, f.Reserved, f.Queued = round2(f.Budget), round2(f.Actual), round2(f.Reserved), round2(f.Queued)
	f.Remaining = round2(f.Budget - f.Actual - f.Reserved)
	used := f.Actual + f.Reserved
	switch {
	case f.Budget <= 0 && used <= 0:
		f.Level = "none"
	case f.Budget <= 0 || used*100 > f.Budget*float64(alert):
		f.Level = "red"
	case used*100 >= f.Budget*float64(warn):
		f.Level = "amber"
	default:
		f.Level = "green"
	}
}

func tripDays(start, end string) int {
	s, err1 := time.Parse(time.DateOnly, start)
	e, err2 := time.Parse(time.DateOnly, end)
	if err1 != nil || err2 != nil || e.Before(s) {
		return 0
	}
	return int(e.Sub(s)/(24*time.Hour)) + 1
}

// computeTravelDays: a done trip used all its days, an active one those up
// to today; the rest of the active ones are reserved.
func computeTravelDays(budget *int, ts []TripTraveller, today string) TravelDays {
	d := TravelDays{Budget: budget}
	for _, t := range ts {
		switch t.Status {
		case "done":
			d.Used += t.Days
		case "active":
			used := min(t.Days, tripDays(t.StartDate, today))
			d.Used += used
			d.Reserved += t.Days - used
		case "pending", "accepted":
			d.Queued += t.Days
		}
	}
	if budget != nil {
		r := *budget - d.Used - d.Reserved
		d.Remaining = &r
	}
	return d
}

// ---------------------------------------------------------------- loading

const tripCols = `t.id, p.key, p.name, p.currency, w.id, CASE WHEN w.id IS NULL THEN NULL ELSE p.key || '-' || w.seq END, w.title,
	t.purpose, t.city, t.country, t.note, cu.display_name, t.project_id, coalesce(t.created_by::text, '')`
const tripFrom = ` FROM trip t JOIN project p ON p.id = t.project_id
	LEFT JOIN work_item w ON w.id = t.work_item_id AND w.deleted_at IS NULL LEFT JOIN app_user cu ON cu.id = t.created_by`

// loadTrips reads the trips of a project, one trip, or (userID) the trips
// a user is on with only their own traveller row. Amounts converted to the
// project currency are filled in by loadTravel.
func loadTrips(ctx context.Context, tx pgx.Tx, projectID, tripID, userID string) ([]Trip, error) {
	rows, err := tx.Query(ctx, `SELECT `+tripCols+tripFrom+`
		WHERE ($1::uuid IS NULL OR t.project_id = $1) AND ($2::uuid IS NULL OR t.id = $2)
		  AND ($3::uuid IS NULL OR (app.project_visible(t.project_id, $3) AND EXISTS (SELECT 1 FROM trip_traveller x
		       JOIN resource r ON r.id = x.resource_id WHERE x.trip_id = t.id AND r.user_id = $3)))
		ORDER BY (SELECT min(x.start_date) FROM trip_traveller x WHERE x.trip_id = t.id) DESC NULLS FIRST, t.created_at DESC`,
		nilIfEmpty(projectID), nilIfEmpty(tripID), nilIfEmpty(userID))
	if err != nil {
		return nil, err
	}
	out := []Trip{}
	idx := map[string]int{}
	var ids []string
	for rows.Next() {
		t := Trip{Travellers: []TripTraveller{}}
		if err := rows.Scan(&t.ID, &t.ProjectKey, &t.ProjectName, &t.Currency, &t.WorkItemID, &t.WorkItemKey, &t.WorkItemTitle,
			&t.Purpose, &t.City, &t.Country, &t.Note, &t.CreatedBy, &t.projectID, &t.createdByID); err != nil {
			rows.Close()
			return nil, err
		}
		idx[t.ID] = len(out)
		ids = append(ids, t.ID)
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return out, err
	}

	type pos struct{ trip, traveller int }
	where := map[string]pos{}
	rows, err = tx.Query(ctx, `SELECT x.trip_id, x.id, x.resource_id, r.user_id, r.display_name, to_char(x.start_date, 'YYYY-MM-DD'),
			to_char(x.end_date, 'YYYY-MM-DD'), x.status, x.decline_reason, x.responded_at, x.activated_at, x.visa_required
		FROM trip_traveller x JOIN resource r ON r.id = x.resource_id
		WHERE x.trip_id = ANY($1::uuid[]) AND ($2::uuid IS NULL OR r.user_id = $2)
		ORDER BY x.start_date, lower(r.display_name), x.id`, ids, nilIfEmpty(userID))
	if err != nil {
		return nil, err
	}
	var tids []string
	for rows.Next() {
		var trip string
		v := TripTraveller{Costs: []TripCost{}, Expenses: []TripExpense{}, Conflicts: []TripConflict{}, OverBudget: []string{}}
		if err := rows.Scan(&trip, &v.ID, &v.ResourceID, &v.UserID, &v.Name, &v.StartDate, &v.EndDate, &v.Status,
			&v.DeclineReason, &v.RespondedAt, &v.ActivatedAt, &v.VisaRequired); err != nil {
			rows.Close()
			return nil, err
		}
		v.Days = tripDays(v.StartDate, v.EndDate)
		t := &out[idx[trip]]
		where[v.ID] = pos{idx[trip], len(t.Travellers)}
		t.Travellers = append(t.Travellers, v)
		tids = append(tids, v.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(tids) == 0 {
		return out, err
	}
	at := func(id string) *TripTraveller { p := where[id]; return &out[p.trip].Travellers[p.traveller] }

	each := func(q string, scan func(pgx.Rows) error) error {
		rows, err := tx.Query(ctx, q, tids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	if err := each(`SELECT c.traveller_id, c.kind, c.quantity::float8, coalesce(r.amount, c.unit_amount)::float8, coalesce(r.currency, c.currency), c.from_table
		FROM trip_cost c JOIN trip_traveller x ON x.id = c.traveller_id JOIN trip t ON t.id = x.trip_id
		LEFT JOIN per_diem_rate r ON c.from_table AND r.country = t.country AND x.status IN ('draft','pending','accepted')
		WHERE c.traveller_id = ANY($1::uuid[]) ORDER BY array_position(ARRAY['ticket','accommodation','per_diem','vehicle','visa','other'], c.kind), c.id`,
		func(r pgx.Rows) error {
			var id string
			var c TripCost
			if err := r.Scan(&id, &c.Kind, &c.Quantity, &c.UnitAmount, &c.Currency, &c.FromTable); err != nil {
				return err
			}
			at(id).Costs = append(at(id).Costs, c)
			return nil
		}); err != nil {
		return nil, err
	}
	if err := each(`SELECT trip_traveller_id, id, to_char(entry_date, 'YYYY-MM-DD'), coalesce(travel_kind, 'other'), description,
			amount::float8, currency, coalesce(entry_date <= app.billed_until(project_id), false)
		FROM cost_entry WHERE trip_traveller_id = ANY($1::uuid[]) ORDER BY entry_date, created_at`,
		func(r pgx.Rows) error {
			var id string
			var e TripExpense
			if err := r.Scan(&id, &e.ID, &e.Date, &e.Kind, &e.Description, &e.Amount, &e.Currency, &e.Locked); err != nil {
				return err
			}
			at(id).Expenses = append(at(id).Expenses, e)
			return nil
		}); err != nil {
		return nil, err
	}
	err = each(`SELECT x.id, 'leave', to_char(l.start_date, 'YYYY-MM-DD'), to_char(l.end_date, 'YYYY-MM-DD')
		FROM trip_traveller x JOIN resource_leave l ON l.resource_id = x.resource_id AND l.start_date <= x.end_date AND l.end_date >= x.start_date
		WHERE x.id = ANY($1::uuid[]) AND x.status IN ('draft','pending','accepted','active')
		UNION ALL
		SELECT x.id, 'trip', to_char(o.start_date, 'YYYY-MM-DD'), to_char(o.end_date, 'YYYY-MM-DD')
		FROM trip_traveller x JOIN trip_traveller o ON o.resource_id = x.resource_id AND o.id <> x.id
			AND o.start_date <= x.end_date AND o.end_date >= x.start_date
		WHERE x.id = ANY($1::uuid[]) AND x.status IN ('draft','pending','accepted','active') AND o.status IN ('pending','accepted','active','done')
		ORDER BY 1, 3`, func(r pgx.Rows) error {
		var id string
		var c TripConflict
		if err := r.Scan(&id, &c.Kind, &c.StartDate, &c.EndDate); err != nil {
			return err
		}
		at(id).Conflicts = append(at(id).Conflicts, c)
		return nil
	})
	return out, err
}

// travelData is everything about a project's travel and other actual costs.
type travelData struct {
	TravelSummary
	trips []Trip
	// expenses: every cost_entry of the project (also non-travel), for the
	// budget comparison; costWarnings: those that could not be converted.
	expenses     []actualIn
	costWarnings []string
}

func (d *travelData) used() bool {
	return len(d.trips) > 0 || d.Days.Budget != nil || d.Total.Budget > 0 || d.Total.Actual > 0
}

// loadTravel computes a project's travel figures. Budget lines and estimates
// convert at today's rate, actual costs at the rate of their day.
func loadTravel(ctx context.Context, tx pgx.Tx, p Project, conv costInputs, lines []BudgetLine, asOf string, warn, alert int) (travelData, error) {
	d := travelData{TravelSummary: TravelSummary{Currency: p.Currency, AsOf: asOf, MissingFX: []string{}}}
	var err error
	if d.trips, err = loadTrips(ctx, tx, p.ID, "", ""); err != nil {
		return d, err
	}
	missing := func(cur string) {
		if pair := cur + "->" + p.Currency; !slices.Contains(d.MissingFX, pair) {
			d.MissingFX = append(d.MissingFX, pair)
		}
	}
	var budget, estimates, actuals []travelAmount
	for _, l := range lines {
		if l.TravelKind == nil {
			continue
		}
		if rate, ok := conv.fxOn(l.Currency, p.Currency, asOf); ok {
			budget = append(budget, travelAmount{kind: *l.TravelKind, amount: l.Amount * rate})
		} else {
			missing(l.Currency)
		}
	}
	status := map[string]string{}
	itemOf := map[string]string{}
	byID := map[string]*TripTraveller{}
	var all []TripTraveller
	for i := range d.trips {
		t := &d.trips[i]
		for j := range t.Travellers {
			v := &t.Travellers[j]
			status[v.ID] = v.Status
			byID[v.ID] = v
			if t.WorkItemID != nil {
				itemOf[v.ID] = *t.WorkItemID
			}
			for _, c := range v.Costs {
				rate, ok := conv.fxOn(c.Currency, p.Currency, asOf)
				if !ok {
					missing(c.Currency)
					continue
				}
				amount := c.Quantity * c.UnitAmount * rate
				v.Estimate += amount
				estimates = append(estimates, travelAmount{traveller: v.ID, kind: c.Kind, amount: amount})
			}
			v.Estimate = round2(v.Estimate)
			all = append(all, *v)
		}
	}
	rows, err := tx.Query(ctx, `SELECT category, coalesce(travel_kind, 'other'), coalesce(trip_traveller_id::text, ''),
		to_char(entry_date, 'YYYY-MM-DD'), amount::float8, currency FROM cost_entry WHERE project_id = $1`, p.ID)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	noFX := map[string]bool{}
	for rows.Next() {
		var category, kind, traveller, day, cur string
		var amount float64
		if err := rows.Scan(&category, &kind, &traveller, &day, &amount, &cur); err != nil {
			return d, err
		}
		rate, ok := conv.fxOn(cur, p.Currency, day)
		if !ok {
			if category == "travel" {
				missing(cur)
			}
			if pair := cur + "->" + p.Currency; !noFX[pair] {
				noFX[pair] = true
				d.costWarnings = append(d.costWarnings, "no exchange rate "+pair+" for some other actual costs; they are left out")
			}
			continue
		}
		amount *= rate
		d.expenses = append(d.expenses, actualIn{itemID: itemOf[traveller], expense: amount})
		if category == "travel" {
			actuals = append(actuals, travelAmount{traveller: traveller, kind: kind, amount: amount})
			if v := byID[traveller]; v != nil {
				v.Actual = round2(v.Actual + amount)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	d.Kinds, d.Total = computeTravel(budget, estimates, actuals, status, warn, alert)
	for id, kinds := range overBudget(d.Kinds, estimates, actuals, status) {
		byID[id].OverBudget = kinds
	}
	var days *int
	if err := tx.QueryRow(ctx, `SELECT travel_days FROM project WHERE id = $1`, p.ID).Scan(&days); err != nil {
		return d, err
	}
	d.Days = computeTravelDays(days, all, asOf)
	return d, nil
}

// travelOf loads a project's travel with its own budget lines and rates.
func travelOf(ctx context.Context, tx pgx.Tx, p Project, asOf string) (travelData, error) {
	var warn, alert int
	if err := tx.QueryRow(ctx, `SELECT budget_warn_pct, budget_alert_pct FROM project WHERE id = $1`, p.ID).Scan(&warn, &alert); err != nil {
		return travelData{}, err
	}
	lines, err := loadBudgetLines(ctx, tx, p.ID)
	if err != nil {
		return travelData{}, err
	}
	fx, err := loadFX(ctx, tx, p.Currency)
	if err != nil {
		return travelData{}, err
	}
	d, err := loadTravel(ctx, tx, p, costInputs{fx: fx}, lines, asOf, warn, alert)
	if err != nil {
		return d, err
	}
	if p.Access < AccessManage { // a draft is the managers' business until it is sent
		d.trips = withoutDrafts(d.trips)
		for _, t := range d.trips {
			for i := range t.Travellers {
				t.Travellers[i].VisaRequired = false
			}
		}
		return d, nil
	}
	return d, addVerdicts(ctx, tx, d.trips, false)
}

func withoutDrafts(ts []Trip) []Trip {
	out := []Trip{}
	for _, t := range ts {
		t.Travellers = slices.DeleteFunc(slices.Clone(t.Travellers), func(v TripTraveller) bool { return v.Status == "draft" })
		if len(t.Travellers) > 0 {
			out = append(out, t)
		}
	}
	return out
}

// ProjectTravelOf returns a project's trips and travel budget.
func (s *Service) ProjectTravelOf(ctx context.Context, a Actor, key string) (ProjectTravel, error) {
	var out ProjectTravel
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessRead)
		if err != nil {
			return err
		}
		d, err := travelOf(ctx, tx, p, time.Now().UTC().Format(time.DateOnly))
		out = ProjectTravel{ProjectKey: p.Key, TravelSummary: d.TravelSummary, Trips: d.trips}
		return err
	})
	return out, err
}

// MyTrips are the caller's own trips that were sent to them.
func (s *Service) MyTrips(ctx context.Context, a Actor) ([]Trip, error) {
	out := []Trip{}
	if a.UserID == "" {
		return out, nil
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		ts, err := loadTrips(ctx, tx, "", "", a.UserID)
		if err != nil {
			return err
		}
		out = withoutDrafts(ts)
		return addVerdicts(ctx, tx, out, true)
	})
	return out, err
}

// ---------------------------------------------------------------- writing

func checkTripText(field, v string, limit int) (string, error) {
	v = trimmed(v)
	if v == "" || len([]rune(v)) > limit {
		return "", apperr.Invalid(field, "required, at most %d characters", limit)
	}
	return v, nil
}

func checkTripCountry(v string) error {
	if !countryRe.MatchString(v) {
		return apperr.Invalid("country", "must be an ISO 3166 two-letter code such as KR")
	}
	return nil
}

func checkTripDates(start, end string) error {
	if start == "" || checkDate("start_date", &start) != nil {
		return apperr.Invalid("start_date", "must be a date in YYYY-MM-DD form")
	}
	if end == "" || checkDate("end_date", &end) != nil {
		return apperr.Invalid("end_date", "must be a date in YYYY-MM-DD form")
	}
	if n := tripDays(start, end); n == 0 || n > 367 {
		return apperr.Invalid("end_date", "must be on or after the start date, at most a year later")
	}
	return nil
}

// fixed is the per diem an active trip keeps, nil = take the table's.
func setTripCosts(ctx context.Context, tx pgx.Tx, travellerID, country, currency string, fixed *TripCost, costs []TripCost) error {
	if len(costs) > 50 {
		return apperr.Invalid("costs", "at most 50 lines")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM trip_cost WHERE traveller_id = $1`, travellerID); err != nil {
		return err
	}
	for _, c := range costs {
		if err := checkTravelKind("costs", c.Kind); err != nil {
			return err
		}
		if !(c.Quantity >= 0.01 && c.Quantity <= 9999) {
			return apperr.Invalid("costs", "quantity must be between 0.01 and 9999")
		}
		if c.FromTable {
			if c.Kind != "per_diem" {
				return apperr.Invalid("costs", "only the per diem can follow the table")
			}
			if fixed != nil {
				c.UnitAmount, c.Currency = fixed.UnitAmount, fixed.Currency
			} else {
				r, err := perDiemOf(ctx, tx, country)
				if err != nil {
					return err
				}
				if r == nil {
					return apperr.Invalid("costs", "there is no per diem rate for this country")
				}
				c.UnitAmount, c.Currency = r.Amount, r.Currency
			}
		}
		if err := validAmount("costs", c.UnitAmount); err != nil {
			return err
		}
		cur := currency
		if trimmed(c.Currency) != "" {
			var err error
			if cur, err = checkCurrency("costs", c.Currency); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO trip_cost (tenant_id, traveller_id, kind, quantity, unit_amount, currency, from_table)
			VALUES (app.current_tenant(), $1, $2, round($3::numeric, 2), round($4::numeric, 2), $5, $6)`,
			travellerID, c.Kind, c.Quantity, c.UnitAmount, cur, c.FromTable); err != nil {
			return mapDBError(err)
		}
	}
	return nil
}

// tripResource is the resource of a user who can see the project, created
// when they have none yet (as with their first time entry, ADR 0017).
func tripResource(ctx context.Context, tx pgx.Tx, a Actor, projectID, userID string) (string, error) {
	if !uuidRe.MatchString(userID) {
		return "", apperr.Invalid("user_id", "must be a user id")
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_user WHERE id = $1 AND status <> 'disabled' AND kind = 'human')
		AND app.project_visible($2, $1)`, userID, projectID).Scan(&ok); err != nil {
		return "", err
	}
	if !ok {
		return "", apperr.Invalid("user_id", "must be someone on the project's team")
	}
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM resource WHERE user_id = $1`, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		if err = tx.QueryRow(ctx, `INSERT INTO resource (tenant_id, user_id, display_name, is_generic)
			SELECT app.current_tenant(), id, display_name, false FROM app_user WHERE id = $1 RETURNING id`, userID).Scan(&id); err == nil {
			err = audit(ctx, tx, a, "resource", id, "create", nil, map[string]any{"user_id": userID, "reason": "first trip"})
		}
	}
	return id, err
}

func addTraveller(ctx context.Context, tx pgx.Tx, a Actor, t Trip, in TravellerInput) error {
	if err := checkTripDates(in.StartDate, in.EndDate); err != nil {
		return err
	}
	rid, err := tripResource(ctx, tx, a, t.projectID, in.UserID)
	if err != nil {
		return err
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO trip_traveller (tenant_id, trip_id, resource_id, start_date, end_date, visa_required)
		VALUES (app.current_tenant(), $1, $2, $3::date, $4::date, $5) RETURNING id`, t.ID, rid, in.StartDate, in.EndDate, in.Visa).Scan(&id); err != nil {
		if isUnique(err) {
			return apperr.Conflict("traveller_exists", "this person is already on the trip")
		}
		return mapDBError(err)
	}
	return setTripCosts(ctx, tx, id, t.Country, t.Currency, nil, in.Costs)
}

// tripByID loads a trip the actor may see; managed: may change.
func tripByID(ctx context.Context, tx pgx.Tx, a Actor, id string, managed bool) (Trip, error) {
	if !uuidRe.MatchString(id) {
		return Trip{}, apperr.NotFound("trip")
	}
	ts, err := loadTrips(ctx, tx, "", id, "")
	if err != nil {
		return Trip{}, err
	}
	if len(ts) == 0 {
		return Trip{}, apperr.NotFound("trip")
	}
	if managed {
		if err := requireFor(ctx, tx, a, ts[0].projectID, AccessManage, "trip"); err != nil {
			return Trip{}, err
		}
		if err := writableProject(ctx, tx, ts[0].projectID); err != nil {
			return Trip{}, err
		}
	}
	return ts[0], nil
}

// travellerByID locks a traveller and loads its trip.
func travellerByID(ctx context.Context, tx pgx.Tx, a Actor, id string, managed bool) (Trip, TripTraveller, error) {
	if !uuidRe.MatchString(id) {
		return Trip{}, TripTraveller{}, apperr.NotFound("traveller")
	}
	var tripID string
	err := tx.QueryRow(ctx, `SELECT trip_id FROM trip_traveller WHERE id = $1 FOR UPDATE`, id).Scan(&tripID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Trip{}, TripTraveller{}, apperr.NotFound("traveller")
	}
	if err != nil {
		return Trip{}, TripTraveller{}, err
	}
	t, err := tripByID(ctx, tx, a, tripID, managed)
	if err != nil {
		return t, TripTraveller{}, err
	}
	for _, v := range t.Travellers {
		if v.ID == id {
			return t, v, nil
		}
	}
	return t, TripTraveller{}, apperr.NotFound("traveller")
}

func (s *Service) CreateTrip(ctx context.Context, a Actor, key string, in TripInput) (Trip, error) {
	var out Trip
	purpose, err := checkTripText("purpose", in.Purpose, 200)
	if err != nil {
		return out, err
	}
	city, err := checkTripText("city", in.City, 100)
	if err != nil {
		return out, err
	}
	if err := checkTripCountry(in.Country); err != nil {
		return out, err
	}
	if in.Note != nil && len([]rune(*in.Note)) > 2000 {
		return out, apperr.Invalid("note", "at most 2000 characters")
	}
	if len(in.Travellers) == 0 || len(in.Travellers) > 50 {
		return out, apperr.Invalid("travellers", "1 to 50 people")
	}
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessManage)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		var item any
		if in.WorkItem != nil && *in.WorkItem != "" {
			if item, err = budgetItem(ctx, tx, p.ID, *in.WorkItem); err != nil {
				return err
			}
		}
		t := Trip{projectID: p.ID, Currency: p.Currency, Country: in.Country}
		if err := tx.QueryRow(ctx, `INSERT INTO trip (tenant_id, project_id, work_item_id, purpose, city, country, note, created_by)
			VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			p.ID, item, purpose, city, in.Country, nullIfBlank(in.Note), nilIfEmpty(a.UserID)).Scan(&t.ID); err != nil {
			return mapDBError(err)
		}
		for _, v := range in.Travellers {
			if err := addTraveller(ctx, tx, a, t, v); err != nil {
				return err
			}
		}
		if out, err = tripByID(ctx, tx, a, t.ID, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "trip", t.ID, "create", nil, out)
	})
	return out, err
}

func (s *Service) UpdateTrip(ctx context.Context, a Actor, id string, in TripPatch) (Trip, error) {
	var out Trip
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := tripByID(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		u := &update{}
		moved := false
		if in.Purpose.Set {
			v, err := checkTripText("purpose", in.Purpose.V, 200)
			if err != nil {
				return err
			}
			u.set("purpose", "", v)
		}
		if in.City.Set {
			v, err := checkTripText("city", in.City.V, 100)
			if err != nil {
				return err
			}
			moved = moved || v != before.City
			u.set("city", "", v)
		}
		if in.Country.Set {
			if err := checkTripCountry(in.Country.V); err != nil {
				return err
			}
			moved = moved || in.Country.V != before.Country
			// Kept in case the new country has no rate.
			if err := fixPerDiem(ctx, tx, `t.id = $1 AND x.status IN ('draft','pending','accepted')`, id); err != nil {
				return err
			}
			u.set("country", "", in.Country.V)
		}
		if in.Note.Set {
			if len([]rune(in.Note.V)) > 2000 {
				return apperr.Invalid("note", "at most 2000 characters")
			}
			u.set("note", "", nullIfBlank(ptrOf(in.Note)))
		}
		if in.WorkItem.Set {
			var item any
			if in.WorkItem.Valid && in.WorkItem.V != "" {
				if item, err = budgetItem(ctx, tx, before.projectID, in.WorkItem.V); err != nil {
					return err
				}
			}
			u.set("work_item_id", "::uuid", item)
		}
		if len(u.sets) > 0 {
			u.sets = append(u.sets, "updated_at = now()")
			if _, err := tx.Exec(ctx, `UPDATE trip SET `+u.clause()+` WHERE id = `+u.bind(id), u.args...); err != nil {
				return mapDBError(err)
			}
		}
		if out, err = tripByID(ctx, tx, a, id, false); err != nil {
			return err
		}
		if moved {
			for _, v := range out.Travellers {
				if err := askAgain(ctx, tx, a, out, v); err != nil {
					return err
				}
			}
			if err := releasePerDiem(ctx, tx); err != nil { // drafts are not asked again
				return err
			}
			if out, err = tripByID(ctx, tx, a, id, false); err != nil {
				return err
			}
		}
		return audit(ctx, tx, a, "trip", id, "update", before, out)
	})
	return out, err
}

// askAgain sends a changed plan back to a traveller who had it already.
func askAgain(ctx context.Context, tx pgx.Tx, a Actor, t Trip, v TripTraveller) error {
	if v.Status != "pending" && v.Status != "accepted" && v.Status != "active" {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE trip_traveller SET status = 'pending', responded_at = NULL, activated_by = NULL, activated_at = NULL
		WHERE id = $1`, v.ID); err != nil {
		return err
	}
	if err := releasePerDiem(ctx, tx); err != nil {
		return err
	}
	return tripNotify(ctx, tx, a, "trip_proposed", t, v, nil)
}

// DeleteTrip removes a trip nobody is committed to and that cost nothing.
func (s *Service) DeleteTrip(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		t, err := tripByID(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		for _, v := range t.Travellers {
			if (v.Status != "draft" && v.Status != "cancelled") || len(v.Expenses) > 0 {
				return apperr.Conflict("trip_in_use", "cancel the trip for its travellers first; a trip with costs is kept")
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM trip WHERE id = $1`, id); err != nil {
			return err
		}
		return audit(ctx, tx, a, "trip", id, "delete", t, nil)
	})
}

func (s *Service) AddTraveller(ctx context.Context, a Actor, tripID string, in TravellerInput) (Trip, error) {
	var out Trip
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := tripByID(ctx, tx, a, tripID, true)
		if err != nil {
			return err
		}
		if err := addTraveller(ctx, tx, a, before, in); err != nil {
			return err
		}
		if out, err = tripByID(ctx, tx, a, tripID, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "trip", tripID, "add_traveller", before, out)
	})
	return out, err
}

func errTripClosed() error {
	return apperr.Conflict("trip_closed", "this person's trip is completed or cancelled")
}

func (s *Service) UpdateTraveller(ctx context.Context, a Actor, id string, in TravellerPatch) (Trip, error) {
	var out Trip
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		t, v, err := travellerByID(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		if v.Status == "done" || v.Status == "cancelled" {
			return errTripClosed()
		}
		start, end := v.StartDate, v.EndDate
		if in.StartDate.Set {
			start = in.StartDate.V
		}
		if in.EndDate.Set {
			end = in.EndDate.V
		}
		if err := checkTripDates(start, end); err != nil {
			return err
		}
		if in.Visa.Set {
			if _, err := tx.Exec(ctx, `UPDATE trip_traveller SET visa_required = $2 WHERE id = $1`, id, in.Visa.V); err != nil {
				return err
			}
		}
		if in.Costs.Set {
			// An active trip keeps the per diem fixed on activation.
			var fixed *TripCost
			for i := range v.Costs {
				if v.Status == "active" && v.Costs[i].FromTable {
					fixed = &v.Costs[i]
				}
			}
			if err := setTripCosts(ctx, tx, id, t.Country, t.Currency, fixed, in.Costs.V); err != nil {
				return err
			}
		}
		if start != v.StartDate || end != v.EndDate {
			if _, err := tx.Exec(ctx, `UPDATE trip_traveller SET start_date = $2::date, end_date = $3::date WHERE id = $1`, id, start, end); err != nil {
				return mapDBError(err)
			}
			nv := v
			nv.StartDate, nv.EndDate = start, end
			if err := askAgain(ctx, tx, a, t, nv); err != nil {
				return err
			}
		}
		if out, err = tripByID(ctx, tx, a, t.ID, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "trip", t.ID, "update_traveller", t, out)
	})
	return out, err
}

// RemoveTraveller takes someone off a plan they have not accepted.
func (s *Service) RemoveTraveller(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		t, v, err := travellerByID(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		if v.Status != "draft" || len(v.Expenses) > 0 {
			return apperr.Conflict("trip_in_use", "only a draft without costs can be removed; cancel it instead")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM trip_traveller WHERE id = $1`, id); err != nil {
			return err
		}
		return audit(ctx, tx, a, "trip", t.ID, "remove_traveller", v, nil)
	})
}

// tripSteps: what a manager can do with a traveller, from which statuses.
var tripSteps = map[string]struct {
	from []string
	to   string
}{
	"send":     {[]string{"draft"}, "pending"},
	"activate": {[]string{"accepted"}, "active"},
	"complete": {[]string{"active"}, "done"},
	"cancel":   {[]string{"pending", "accepted", "active"}, "cancelled"},
}

func (s *Service) MoveTraveller(ctx context.Context, a Actor, id, step string) (Trip, error) {
	var out Trip
	st, ok := tripSteps[step]
	if !ok {
		return out, apperr.NotFound("step")
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		t, v, err := travellerByID(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		if !slices.Contains(st.from, v.Status) {
			return apperr.Conflict("trip_status", "not possible while the trip is "+v.Status)
		}
		if step == "complete" && v.StartDate > time.Now().UTC().Format(time.DateOnly) {
			return apperr.Conflict("trip_not_started", "the trip has not started yet")
		}
		if step == "activate" || step == "cancel" { // from now on the per diem no longer follows the table
			if err := fixPerDiem(ctx, tx, `x.id = $1 AND x.status IN ('pending','accepted')`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE trip_traveller SET status = $2,
				activated_by = CASE WHEN $2 = 'active' THEN $3::uuid ELSE activated_by END,
				activated_at = CASE WHEN $2 = 'active' THEN now() ELSE activated_at END,
				decline_reason = CASE WHEN $2 = 'pending' THEN NULL ELSE decline_reason END
			WHERE id = $1`, id, st.to, nilIfEmpty(a.UserID)); err != nil {
			return err
		}
		if kind := map[string]string{"send": "trip_proposed", "activate": "trip_activated", "cancel": "trip_cancelled"}[step]; kind != "" {
			if err := tripNotify(ctx, tx, a, kind, t, v, nil); err != nil {
				return err
			}
		}
		if out, err = tripByID(ctx, tx, a, t.ID, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "trip_traveller", id, step, map[string]any{"status": v.Status}, map[string]any{"status": st.to})
	})
	return out, err
}

// AnswerTrip is the traveller's own accept or decline (with a reason).
func (s *Service) AnswerTrip(ctx context.Context, a Actor, id string, accept bool, in TripAnswer) error {
	reason := trimmed(in.Reason)
	if !accept && (reason == "" || len([]rune(reason)) > 1000) {
		return apperr.Invalid("reason", "required, at most 1000 characters")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		t, v, err := travellerByID(ctx, tx, a, id, false)
		if err != nil {
			return err
		}
		acc, err := projectAccess(ctx, tx, a, t.projectID)
		if err != nil {
			return err
		}
		if a.UserID == "" || v.UserID == nil || *v.UserID != a.UserID || v.Status == "draft" || acc == AccessNone {
			return apperr.NotFound("trip")
		}
		if v.Status != "pending" {
			return apperr.Conflict("trip_status", "this plan is not waiting for an answer")
		}
		status, kind, action := "accepted", "trip_accepted", "accept"
		var why, body *string
		if !accept {
			status, kind, action = "draft", "trip_declined", "decline"
			why, body = &reason, &reason
		}
		if _, err := tx.Exec(ctx, `UPDATE trip_traveller SET status = $2, decline_reason = $3, responded_at = now() WHERE id = $1`, id, status, why); err != nil {
			return err
		}
		to, err := projectManagers(ctx, tx, t.projectID)
		if err != nil {
			return err
		}
		if err := tripNotifyTo(ctx, tx, a, kind, t, v, body, append(to, t.createdByID)); err != nil {
			return err
		}
		return audit(ctx, tx, a, "trip_traveller", id, action, map[string]any{"status": v.Status}, map[string]any{"status": status, "reason": why})
	})
}

func tripNotify(ctx context.Context, tx pgx.Tx, a Actor, kind string, t Trip, v TripTraveller, body *string) error {
	if v.UserID == nil {
		return nil
	}
	return tripNotifyTo(ctx, tx, a, kind, t, v, body, []string{*v.UserID})
}

// tripNotifyTo: a declined trip's body is the person's reason; the others
// say where and when, worded per locale (ADR 0042).
func tripNotifyTo(ctx context.Context, tx pgx.Tx, a Actor, kind string, t Trip, v TripTraveller, body *string, to []string) error {
	n := note{kind: kind, title: clip(t.ProjectKey+" · "+t.Purpose, 300), projectID: t.projectID, body: body}
	if body == nil {
		n.params = map[string]any{"place": t.City + ", " + t.Country, "from": v.StartDate, "to": v.EndDate}
		_, n.body = renderNote("tr", kind, n.title, nil, n.params)
	}
	return notify(ctx, tx, a, to, n)
}

// AddTripExpense records an actual cost of a traveller (managers).
func (s *Service) AddTripExpense(ctx context.Context, a Actor, id string, in TripExpenseInput) (Trip, error) {
	var out Trip
	if in.Date == "" || checkDate("date", &in.Date) != nil {
		return out, apperr.Invalid("date", "must be a date in YYYY-MM-DD form")
	}
	if err := checkTravelKind("kind", in.Kind); err != nil {
		return out, err
	}
	if in.Amount == nil || !(math.Round(*in.Amount*100) > 0) {
		return out, apperr.Invalid("amount", "more than 0")
	}
	if err := validAmount("amount", *in.Amount); err != nil {
		return out, err
	}
	desc := trimmed(in.Description)
	if len([]rune(desc)) > 300 {
		return out, apperr.Invalid("description", "at most 300 characters")
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		t, v, err := travellerByID(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		if v.Status == "draft" {
			return apperr.Conflict("trip_status", "send the plan to the person first")
		}
		cur := t.Currency
		if trimmed(in.Currency) != "" {
			if cur, err = checkCurrency("currency", in.Currency); err != nil {
				return err
			}
		}
		if err := checkUnbilled(ctx, tx, t.projectID, in.Date); err != nil {
			return err
		}
		if desc == "" {
			desc = clip(t.City+" · "+v.Name, 300)
		}
		var cid string
		if err := tx.QueryRow(ctx, `INSERT INTO cost_entry (tenant_id, project_id, entry_date, category, travel_kind, trip_traveller_id, description, amount, currency, created_by)
			VALUES (app.current_tenant(), $1, $2::date, 'travel', $3, $4, $5, round($6::numeric, 2), $7, $8) RETURNING id`,
			t.projectID, in.Date, in.Kind, id, desc, *in.Amount, cur, nilIfEmpty(a.UserID)).Scan(&cid); err != nil {
			return mapDBError(err)
		}
		if out, err = tripByID(ctx, tx, a, t.ID, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "cost_entry", cid, "create", nil, map[string]any{"date": in.Date, "travel_kind": in.Kind, "amount": *in.Amount, "currency": cur, "traveller_id": id})
	})
	return out, err
}

// SetTravelSettings sets how many travel days the project may use.
func (s *Service) SetTravelSettings(ctx context.Context, a Actor, key string, in TravelSettings) (TravelSettings, error) {
	if in.Days != nil && (*in.Days < 0 || *in.Days > 100000) {
		return in, apperr.Invalid("days", "must be between 0 and 100000")
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessManage)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		var before TravelSettings
		if err := tx.QueryRow(ctx, `SELECT travel_days FROM project WHERE id = $1`, p.ID).Scan(&before.Days); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE project SET travel_days = $2 WHERE id = $1`, p.ID, in.Days); err != nil {
			return err
		}
		return audit(ctx, tx, a, "project_travel_settings", p.ID, "update", before, in)
	})
	return in, err
}
