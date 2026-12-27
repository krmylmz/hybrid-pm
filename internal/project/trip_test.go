package project

import "testing"

func TestComputeTravel(t *testing.T) {
	budget := []travelAmount{{kind: "ticket", amount: 1000}, {kind: "accommodation", amount: 500}}
	estimates := []travelAmount{
		{"a", "ticket", 400}, {"a", "accommodation", 300}, // active
		{"p", "ticket", 200},   // pending
		{"d", "ticket", 999},   // draft
		{"x", "ticket", 500},   // cancelled
		{"f", "per_diem", 100}, // done
	}
	actuals := []travelAmount{
		{"a", "ticket", 350},        // 50 of the estimate is still reserved
		{"a", "accommodation", 320}, // above the estimate: nothing reserved
		{"x", "ticket", 80},         // not refunded
		{"f", "per_diem", 90},
		{"", "other", 10}, // a travel cost without a trip
	}
	status := map[string]string{"a": "active", "p": "pending", "d": "draft", "x": "cancelled", "f": "done"}
	kinds, total := computeTravel(budget, estimates, actuals, status, 90, 100)
	if f := kinds[0]; f.Kind != "ticket" || f.Actual != 430 || f.Reserved != 50 || f.Queued != 200 || f.Remaining != 520 || f.Level != "green" {
		t.Errorf("ticket: %+v", f)
	}
	if f := kinds[1]; f.Actual != 320 || f.Reserved != 0 || f.Remaining != 180 {
		t.Errorf("accommodation: %+v", f)
	}
	if f := kinds[2]; f.Budget != 0 || f.Actual != 90 || f.Reserved != 0 || f.Level != "red" {
		t.Errorf("per diem without a budget: %+v", f)
	}
	if kinds[3].Level != "none" || kinds[5].Actual != 10 {
		t.Errorf("vehicle %+v other %+v", kinds[3], kinds[5])
	}
	if total.Budget != 1500 || total.Actual != 850 || total.Reserved != 50 || total.Queued != 200 || total.Remaining != 600 {
		t.Errorf("total: %+v", total)
	}
	over := overBudget(kinds, append(estimates, travelAmount{"p", "visa", 5}, travelAmount{"d", "accommodation", 180.01}), actuals, status)
	if len(over) != 2 || len(over["p"]) != 1 || over["p"][0] != "visa" || len(over["d"]) != 2 || over["d"][0] != "ticket" {
		t.Errorf("over budget: %v", over)
	}
	// Exactly at the budget is amber, above it red.
	if _, tot := computeTravel(budget[:1], nil, []travelAmount{{"", "ticket", 1000}}, nil, 90, 100); tot.Level != "amber" || tot.Remaining != 0 {
		t.Errorf("at the budget: %+v", tot)
	}
	if _, tot := computeTravel(budget[:1], nil, []travelAmount{{"", "ticket", 1000.01}}, nil, 90, 100); tot.Level != "red" {
		t.Errorf("over the budget: %+v", tot)
	}
}

func TestComputeTravelDays(t *testing.T) {
	v := func(status, from, to string) TripTraveller {
		return TripTraveller{Status: status, StartDate: from, EndDate: to, Days: tripDays(from, to)}
	}
	budget := 30
	d := computeTravelDays(&budget, []TripTraveller{
		v("done", "2027-01-04", "2027-01-08"),     // 5 used
		v("active", "2027-01-18", "2027-01-24"),   // 3 used, 4 reserved on the 20th
		v("active", "2027-02-01", "2027-02-02"),   // 2 reserved
		v("accepted", "2027-02-10", "2027-02-10"), // 1 queued
		v("draft", "2027-02-10", "2027-02-20"),
		v("cancelled", "2027-02-10", "2027-02-20"),
	}, "2027-01-20")
	if d.Used != 8 || d.Reserved != 6 || d.Queued != 1 || *d.Remaining != 16 {
		t.Errorf("%+v remaining %d", d, *d.Remaining)
	}
	if d := computeTravelDays(nil, nil, "2027-01-20"); d.Remaining != nil {
		t.Errorf("no limit: %+v", d)
	}
	if n := tripDays("2027-01-02", "2027-01-01"); n != 0 {
		t.Errorf("reversed: %d", n)
	}
}
