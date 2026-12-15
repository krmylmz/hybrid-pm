package project

import (
	"testing"
)

func fp(f float64) *float64 { return &f }

func TestComputeCosts(t *testing.T) {
	phase := "p"
	items := treeOrder([]WorkItem{
		{ID: "p", Title: "Phase", Type: "phase", SortOrder: 1},
		{ID: "a", Title: "A", Type: "task", ParentID: &phase, SortOrder: 1},
		{ID: "b", Title: "B", Type: "task", ParentID: &phase, SortOrder: 2},
		{ID: "c", Title: "C", Type: "task", SortOrder: 2, EstimateHours: fp(8)},
	})
	senior := "Senior"
	in := costInputs{
		assignments: []Assignment{
			{WorkItemID: "a", ResourceID: "ali", Resource: "Ali", PlannedHours: 10},
			{WorkItemID: "a", ResourceID: "gen", Resource: "Senior dev", RoleName: &senior, PlannedHours: 4},
			{WorkItemID: "b", ResourceID: "ali", Resource: "Ali", PlannedHours: 2},
			{WorkItemID: "p", ResourceID: "eur", Resource: "Consultant", PlannedHours: 1},
			{WorkItemID: "p", ResourceID: "usd", Resource: "Contractor", PlannedHours: 1},
		},
		resources: map[string]Resource{
			"ali": {ID: "ali", DisplayName: "Ali"},
			"gen": {ID: "gen", DisplayName: "Senior dev", RoleName: &senior},
			"eur": {ID: "eur", DisplayName: "Consultant"},
			"usd": {ID: "usd", DisplayName: "Contractor"},
		},
		rates: []rateRow{
			{resourceID: "ali", from: "2027-01-01", to: "2027-01-31", cost: 100, currency: "TRY"},
			{resourceID: "ali", from: "2027-02-01", cost: 150, currency: "TRY"},
			{role: "Senior", from: "2026-01-01", cost: 200, currency: "TRY"},
			{resourceID: "eur", from: "2026-01-01", cost: 50, currency: "EUR"},
			{resourceID: "usd", from: "2026-01-01", cost: 10, currency: "USD"},
		},
		fx: []fxRow{
			{base: "EUR", quote: "TRY", date: "2026-12-01", rate: 30},
			{base: "EUR", quote: "TRY", date: "2027-01-02", rate: 35},
			{base: "EUR", quote: "TRY", date: "2027-02-01", rate: 99}, // after the rate date
		},
	}
	starts := map[string]string{"p": "2027-01-04", "a": "2027-01-04", "b": "2027-02-03", "c": "2027-02-04"}
	got := computeCosts(Project{Key: "HPM", Currency: "TRY"}, items, starts, in)
	by := map[string]CostItem{}
	for _, it := range got.Items {
		by[it.ID] = it
	}
	// A: 10h x 100 (January rate) + 4h x 200 (role rate) = 1800.
	if a := by["a"]; a.DirectCost != 1800 || a.PlannedHours != 14 || !a.Complete {
		t.Fatalf("A: %+v", a)
	}
	// B starts in February: 2h x 150.
	if b := by["b"]; b.DirectCost != 300 {
		t.Fatalf("B: %+v", b)
	}
	// Phase: own 1h x 50 EUR x 35 = 1750; USD has no FX rate -> incomplete.
	p := by["p"]
	if p.DirectCost != 1750 || p.PlannedCost != 1750+1800+300 || p.PlannedHours != 2+14+2 || p.Complete || len(p.Warnings) != 1 {
		t.Fatalf("phase: %+v", p)
	}
	if c := by["c"]; c.PlannedCost != 0 || len(c.Warnings) != 1 {
		t.Fatalf("C: %+v", c)
	}
	if got.PlannedCost != 3850 || got.PlannedHours != 18 || got.Complete {
		t.Fatalf("total: %+v", got)
	}
}

func TestFXInverse(t *testing.T) {
	in := costInputs{fx: []fxRow{{base: "TRY", quote: "EUR", date: "2027-01-01", rate: 0.025}}}
	if v, ok := in.fxOn("EUR", "TRY", "2027-01-05"); !ok || v != 40 {
		t.Fatalf("inverse: %v %v", v, ok)
	}
	if _, ok := in.fxOn("EUR", "TRY", "2026-12-31"); ok {
		t.Fatal("rate before any FX day")
	}
}
