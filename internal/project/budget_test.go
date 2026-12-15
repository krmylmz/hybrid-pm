package project

import "testing"

func TestComputeBudget(t *testing.T) {
	phase := "p"
	items := treeOrder([]WorkItem{
		{ID: "p", Title: "Phase", Type: "phase", SortOrder: 1},
		{ID: "a", Title: "A", Type: "task", ParentID: &phase, SortOrder: 1},
		{ID: "b", Title: "B", Type: "task", ParentID: &phase, SortOrder: 2},
		{ID: "c", Title: "C", Type: "task", SortOrder: 2},
	})
	costs := ProjectCosts{PlannedCost: 1200, PlannedHours: 12, Items: []CostItem{
		{ID: "p", PlannedCost: 1000, PlannedHours: 10},
		{ID: "a", PlannedCost: 950, PlannedHours: 9},
		{ID: "b", PlannedCost: 50, PlannedHours: 1},
		{ID: "c", PlannedCost: 200, PlannedHours: 2},
	}}
	lines := []budgetLineIn{
		{itemID: "", category: "expense", amount: 300},
		{itemID: "p", category: "labor", amount: 500, hours: 10},
		{itemID: "a", category: "labor", amount: 1000, hours: 8},
		{itemID: "gone", category: "labor", amount: 100}, // deleted item: project only
	}
	actuals := []actualIn{
		{itemID: "a", hours: 4, cost: 400},
		{itemID: "b", hours: 2, cost: 200},
		{itemID: "c", hours: 1, cost: 100},
	}
	total, rows := computeBudget(items, costs, lines, actuals, 90, 100)

	if total.LaborBudget != 1600 || total.ExpenseBudget != 300 || total.Budget != 1900 ||
		total.PlannedCost != 1200 || total.ActualCost != 700 || total.ActualHours != 7 ||
		total.Remaining != 1200 || total.PlanVariance != 700 || total.LaborBudgetHours != 18 {
		t.Fatalf("total: %+v", total)
	}
	// 1200 / 1600 = 75 %, 12 h / 18 h = 66.7 %: green.
	if total.Level != "green" || *total.PlannedPct != 75 || *total.PlannedHoursPct != 66.7 {
		t.Fatalf("total level: %+v", total)
	}
	// Rows: the phase (its own line + A's) and A; B and C have no budget.
	if len(rows) != 2 || rows[0].ID != "p" || rows[1].ID != "a" {
		t.Fatalf("rows: %+v", rows)
	}
	p := rows[0]
	// Phase: budget 1500 / 18 h, planned 1000 / 10 h, actual 600 / 6 h.
	if p.LaborBudget != 1500 || p.LaborBudgetHours != 18 || p.PlannedCost != 1000 || p.ActualCost != 600 || p.ActualHours != 6 || p.Level != "green" {
		t.Fatalf("phase: %+v", p)
	}
	// A: planned 950 of 1000 = 95 % (amber); 9 h of 8 h = 112.5 % (red wins).
	a := rows[1]
	if *a.PlannedPct != 95 || *a.PlannedHoursPct != 112.5 || a.Level != "red" || len(a.Warnings) != 2 {
		t.Fatalf("A: %+v", a)
	}

	// No budget at all: level none with a warning when cost exists.
	total, rows = computeBudget(items, costs, nil, actuals, 90, 100)
	if total.Level != "none" || len(total.Warnings) != 1 || len(rows) != 0 {
		t.Fatalf("no budget: %+v %+v", total, rows)
	}
	// Expense budget only: labor without labor budget is red.
	total, _ = computeBudget(items, costs, []budgetLineIn{{category: "expense", amount: 5000}}, nil, 90, 100)
	if total.Level != "red" || total.PlannedPct != nil {
		t.Fatalf("expense only: %+v", total)
	}
	// Amber between the thresholds.
	total, _ = computeBudget(items, costs, []budgetLineIn{{category: "labor", amount: 1300}}, nil, 90, 100)
	if total.Level != "amber" {
		t.Fatalf("amber: %+v", total)
	}
}
