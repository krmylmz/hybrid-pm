package project

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Travel report (ADR 0052): the travel budget, trips and remaining amount and
// days of every project the caller can see. Each project's figures are those
// of its Seyahat tab; for the totals they are converted to the organization's
// reporting currency at today's rate.

const maxTravelProjects = 200

type TravelReportRow struct {
	ProjectKey  string `json:"project_key"`
	ProjectName string `json:"project_name"`
	TravelSummary
	// Reporting is the total in the reporting currency; nil without a rate.
	Reporting *TravelFigures `json:"reporting"`
}

type TravelReportTrip struct {
	ProjectKey string  `json:"project_key"`
	Name       string  `json:"name"`
	Purpose    string  `json:"purpose"`
	City       string  `json:"city"`
	Country    string  `json:"country"`
	StartDate  string  `json:"start_date"`
	EndDate    string  `json:"end_date"`
	Days       int     `json:"days"`
	Status     string  `json:"status"`
	Estimate   float64 `json:"estimate"`
	Actual     float64 `json:"actual"`
	Currency   string  `json:"currency"`
}

type TravelReport struct {
	AsOf     string            `json:"as_of"`
	Currency string            `json:"currency"` // reporting currency of Total and Kinds
	Projects []TravelReportRow `json:"projects"`
	Kinds    []TravelFigures   `json:"kinds"`
	Total    TravelFigures     `json:"total"`
	// Days adds up the projects; its budget and remaining only those with one.
	Days      TravelDays         `json:"days"`
	Trips     []TravelReportTrip `json:"trips"`
	MissingFX []string           `json:"missing_fx"`
	Truncated bool               `json:"truncated"`
}

func (f *TravelFigures) add(o TravelFigures, rate float64) {
	f.Budget += o.Budget * rate
	f.Actual += o.Actual * rate
	f.Reserved += o.Reserved * rate
	f.Queued += o.Queued * rate
}

// TravelReportOf builds the report; portfolio narrows it to one portfolio.
func (s *Service) TravelReportOf(ctx context.Context, a Actor, portfolio string) (TravelReport, error) {
	out := TravelReport{AsOf: time.Now().UTC().Format(time.DateOnly), Projects: []TravelReportRow{}, Trips: []TravelReportTrip{},
		MissingFX: []string{}, Kinds: make([]TravelFigures, len(TravelKinds))}
	for i, k := range TravelKinds {
		out.Kinds[i].Kind = k
	}
	ps, err := s.ListProjects(ctx, a, false)
	if err != nil {
		return out, err
	}
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT reporting_currency FROM tenant WHERE id = app.current_tenant()`).Scan(&out.Currency); err != nil {
			return err
		}
		fx, err := loadFX(ctx, tx, out.Currency)
		if err != nil {
			return err
		}
		conv := costInputs{fx: fx}
		dayBudget, dayLeft := 0, 0
		for _, p := range ps {
			if portfolio != "" && (p.PortfolioID == nil || *p.PortfolioID != portfolio) {
				continue
			}
			if len(out.Projects) == maxTravelProjects {
				out.Truncated = true
				break
			}
			d, err := travelOf(ctx, tx, p, out.AsOf)
			if err != nil {
				return err
			}
			row := TravelReportRow{ProjectKey: p.Key, ProjectName: p.Name, TravelSummary: d.TravelSummary}
			for _, m := range d.MissingFX {
				if !slices.Contains(out.MissingFX, m) {
					out.MissingFX = append(out.MissingFX, m)
				}
			}
			if rate, ok := conv.fxOn(p.Currency, out.Currency, out.AsOf); ok {
				var r TravelFigures
				r.add(d.Total, rate)
				r.finish(100, 100)
				r.Level = d.Total.Level
				row.Reporting = &r
				out.Total.add(d.Total, rate)
				for i := range d.Kinds {
					out.Kinds[i].add(d.Kinds[i], rate)
				}
			} else if m := p.Currency + "->" + out.Currency; d.used() && !slices.Contains(out.MissingFX, m) {
				out.MissingFX = append(out.MissingFX, m)
			}
			out.Days.Used += d.Days.Used
			out.Days.Reserved += d.Days.Reserved
			out.Days.Queued += d.Days.Queued
			if d.Days.Budget != nil {
				dayBudget += *d.Days.Budget
				dayLeft += *d.Days.Remaining
				out.Days.Budget, out.Days.Remaining = &dayBudget, &dayLeft
			}
			out.Projects = append(out.Projects, row)
			for _, t := range d.trips {
				for _, v := range t.Travellers {
					out.Trips = append(out.Trips, TravelReportTrip{ProjectKey: p.Key, Name: v.Name, Purpose: t.Purpose, City: t.City, Country: t.Country,
						StartDate: v.StartDate, EndDate: v.EndDate, Days: v.Days, Status: v.Status, Estimate: v.Estimate, Actual: v.Actual, Currency: p.Currency})
				}
			}
		}
		return nil
	})
	for i := range out.Kinds {
		out.Kinds[i].finish(90, 100)
	}
	out.Total.finish(90, 100)
	slices.SortStableFunc(out.Trips, func(x, y TravelReportTrip) int {
		if x.StartDate == y.StartDate {
			return 0
		} else if x.StartDate > y.StartDate {
			return -1
		}
		return 1
	})
	return out, err
}
