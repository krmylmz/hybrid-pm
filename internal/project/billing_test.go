package project

import (
	"math"
	"testing"
)

func f64(v float64) *float64 { return &v }
func str(v string) *string   { return &v }

// The owner's example: 10,000,000 USD for 20,000 man-days at a 400 USD
// target, plus 1,000,000 of licences and other costs.
func TestFiguresAt(t *testing.T) {
	c := Contract{ContractValue: 10_000_000, Currency: "USD", ManDays: f64(20000), TargetDayRate: f64(400), OtherCosts: 1_000_000,
		HoursPerDay: 8, StartDate: str("2027-01-01"), EndDate: str("2027-12-31")}
	deriveContract(&c)
	if *c.PlannedLabor != 8_000_000 || *c.PlannedCost != 9_000_000 || *c.PlannedMargin != 1_000_000 || *c.PlannedMarginPct != 10 {
		t.Fatalf("derived: %+v", c)
	}
	usd := "USD"
	in := billingInputs{
		c: c,
		times: []billTime{
			{day: "2027-03-01", hours: 80, approved: true, cost: f64(4400), currency: &usd},
			{day: "2027-03-02", hours: 8, approved: false},
			{day: "2027-03-03", hours: 8, approved: true}, // no recorded cost
			{day: "2027-08-01", hours: 40, approved: true, cost: f64(2000), currency: &usd},
		},
		costs: []billCost{
			{day: "2027-02-01", amount: 1000, currency: "USD"},
			{day: "2027-02-02", amount: 500, currency: "EUR"},
			{day: "2027-09-01", amount: 9999, currency: "USD"},
		},
		fx:       costInputs{fx: []fxRow{{base: "EUR", quote: "USD", date: "2027-01-01", rate: 1.1}}},
		progress: func(string) *float64 { return f64(0.4) },
	}
	f := figuresAt(in, "2027-07-02", 80)
	near := func(name string, got *float64, want float64) {
		t.Helper()
		if got == nil || math.Abs(*got-want) > 0.011 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	near("billed", &f.Billed, 8_000_000)
	near("complete", f.CompletePct, 40)
	near("earned", f.Earned, 4_000_000)
	near("over billed", f.OverBilled, 4_000_000)
	near("actual man-days", &f.ActualManDays, 11)
	near("pending man-days", &f.PendingManDays, 1)
	near("labor", &f.LaborCost, 4400)
	near("other", &f.OtherCost, 1550)
	near("cost", &f.Cost, 5950)
	near("avg day rate", f.AvgDayRate, 400)
	near("margin", &f.Margin, 7_994_050)
	near("planned man-days", f.PlannedManDays, 10027.4)
	near("planned cost", f.PlannedCost, 4_512_329.86)
	near("forecast cost", f.ForecastCost, 14875)
	near("forecast margin", f.ForecastMargin, 9_985_125)
	if len(f.Warnings) != 2 {
		t.Errorf("warnings (no cost, pending): %v", f.Warnings)
	}
	// No contract period: no plan to date; no progress: no earned or forecast.
	c.StartDate = nil
	in.c, in.progress = c, func(string) *float64 { return nil }
	f = figuresAt(in, "2027-07-02", 80)
	if f.PlannedManDays != nil || f.PlannedCost != nil || f.Earned != nil || f.ForecastMargin != nil {
		t.Fatalf("without period / progress: %+v", f)
	}
}
