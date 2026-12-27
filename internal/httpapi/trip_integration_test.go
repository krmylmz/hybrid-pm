package httpapi

import (
	"net/http"
	"testing"
	"time"
)

type tripResp struct {
	ID         string `json:"id"`
	City       string `json:"city"`
	Travellers []struct {
		ID            string  `json:"id"`
		Status        string  `json:"status"`
		Days          int     `json:"days"`
		DeclineReason *string `json:"decline_reason"`
		Estimate      float64 `json:"estimate"`
		Actual        float64 `json:"actual"`
		Conflicts     []struct {
			Kind string `json:"kind"`
		} `json:"conflicts"`
		Expenses []struct {
			ID string `json:"id"`
		} `json:"expenses"`
	} `json:"travellers"`
}

type travelFig struct {
	Kind      string  `json:"kind"`
	Budget    float64 `json:"budget"`
	Actual    float64 `json:"actual"`
	Reserved  float64 `json:"reserved"`
	Queued    float64 `json:"queued"`
	Remaining float64 `json:"remaining"`
	Level     string  `json:"level"`
}

type travelResp struct {
	Total travelFig   `json:"total"`
	Kinds []travelFig `json:"kinds"`
	Days  struct {
		Budget    *int `json:"budget"`
		Reserved  int  `json:"reserved"`
		Remaining *int `json:"remaining"`
	} `json:"days"`
	MissingFX []string   `json:"missing_fx"`
	Trips     []tripResp `json:"trips"`
}

// Business trips (ADR 0052): plan, answer, activate, spend, report.
func TestTrips(t *testing.T) {
	box := make(outbox, 20)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "viewer") // a read-only role still answers its own trips
	other, otherID := admin.invitee(box, "o@acme.test", "member")
	outsider, outsiderID := admin.invitee(box, "x@acme.test", "member")
	for _, id := range []string{devID, otherID} {
		admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+id, map[string]any{"role": "member"}, nil)
	}
	for kind, amount := range map[string]float64{"ticket": 1000, "accommodation": 2000, "per_diem": 500} {
		admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/budget-lines", map[string]any{"category": "expense", "travel_kind": kind, "label": kind, "amount": amount}, nil)
	}
	var er errResp
	for _, body := range []map[string]any{
		{"category": "labor", "travel_kind": "ticket", "label": "x", "amount": 1},
		{"category": "expense", "travel_kind": "spa", "label": "x", "amount": 1},
	} {
		if got := admin.do("POST", "/api/v1/projects/HPM/budget-lines", body, &er); got != http.StatusUnprocessableEntity {
			t.Errorf("%v: %d", body, got)
		}
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/travel/settings", map[string]any{"days": 20}, nil)

	start := time.Now().UTC().AddDate(0, 0, 30)
	day := func(n int) string { return start.AddDate(0, 0, n).Format(time.DateOnly) }
	dev.must(http.StatusOK, "GET", "/api/v1/my-trips", nil, nil)
	plan := map[string]any{"purpose": "Kickoff", "city": "Seul", "country": "KR", "travellers": []map[string]any{
		{"user_id": devID, "start_date": day(0), "end_date": day(4), "costs": []map[string]any{
			{"kind": "ticket", "quantity": 1, "unit_amount": 600}, {"kind": "accommodation", "quantity": 4, "unit_amount": 100}}}}}
	if got := other.do("POST", "/api/v1/projects/HPM/trips", plan, &er); got != http.StatusForbidden {
		t.Errorf("member plans a trip: %d", got)
	}
	bad := map[string]any{"purpose": "Kickoff", "city": "Seul", "country": "KR", "travellers": []map[string]any{
		{"user_id": outsiderID, "start_date": day(0), "end_date": day(4)}}}
	if got := admin.do("POST", "/api/v1/projects/HPM/trips", bad, &er); got != http.StatusUnprocessableEntity {
		t.Errorf("traveller outside the team: %d", got)
	}
	var trip tripResp
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/trips", plan, &trip)
	tr := trip.Travellers[0]
	if tr.Status != "draft" || tr.Days != 5 {
		t.Fatalf("created: %+v", trip)
	}

	mine := func() []tripResp {
		var m struct {
			Items []tripResp `json:"items"`
		}
		dev.must(http.StatusOK, "GET", "/api/v1/my-trips", nil, &m)
		return m.Items
	}
	travel := func(c *client) travelResp {
		var out travelResp
		c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/travel", nil, &out)
		return out
	}
	path := "/api/v1/trip-travellers/" + tr.ID
	// A draft is seen by managers only.
	if len(mine()) != 0 || len(travel(dev).Trips) != 0 || len(travel(admin).Trips) != 1 {
		t.Error("draft visibility")
	}
	if got := dev.do("POST", path+"/accept", map[string]any{}, &er); got != http.StatusNotFound {
		t.Errorf("accept a draft: %d", got)
	}
	if got := admin.do("POST", path+"/activate", map[string]any{}, &er); got != http.StatusConflict {
		t.Errorf("activate a draft: %d", got)
	}
	admin.must(http.StatusOK, "POST", path+"/send", map[string]any{}, nil)
	if x := travel(admin); x.Total.Queued != 1000 || x.Total.Reserved != 0 || x.Total.Remaining != 3500 {
		t.Errorf("sent: %+v", x.Total)
	}
	var notes struct {
		Items []struct {
			Kind   string         `json:"kind"`
			Params map[string]any `json:"params"`
		} `json:"items"`
	}
	dev.must(http.StatusOK, "GET", "/api/v1/notifications", nil, &notes)
	if len(notes.Items) == 0 || notes.Items[0].Kind != "trip_proposed" || notes.Items[0].Params["place"] != "Seul, KR" {
		t.Errorf("notification: %+v", notes)
	}
	// Only the traveller answers, and a decline needs a reason.
	for _, c := range []*client{admin, other, outsider} {
		if got := c.do("POST", path+"/accept", map[string]any{}, &er); got != http.StatusNotFound {
			t.Errorf("someone else accepts: %d", got)
		}
	}
	if got := dev.do("POST", path+"/decline", map[string]any{}, &er); got != http.StatusUnprocessableEntity {
		t.Errorf("decline without a reason: %d", got)
	}
	dev.must(http.StatusNoContent, "POST", path+"/decline", map[string]any{"reason": "Vize yetişmez"}, nil)
	if x := travel(admin).Trips[0].Travellers[0]; x.Status != "draft" || x.DeclineReason == nil || *x.DeclineReason != "Vize yetişmez" {
		t.Errorf("declined: %+v", x)
	}
	admin.must(http.StatusOK, "POST", path+"/send", map[string]any{}, nil)
	dev.must(http.StatusNoContent, "POST", path+"/accept", map[string]any{}, nil)
	admin.must(http.StatusOK, "POST", path+"/activate", map[string]any{}, nil)
	x := travel(admin)
	if x.Total.Reserved != 1000 || x.Total.Queued != 0 || x.Total.Remaining != 2500 || x.Days.Reserved != 5 || *x.Days.Remaining != 15 {
		t.Errorf("active: %+v %+v", x.Total, x.Days)
	}
	if got := admin.do("POST", path+"/complete", map[string]any{}, &er); got != http.StatusConflict {
		t.Errorf("complete before it starts: %d", got)
	}

	// Actual cost: counted once here, in the budget and on the hakediş tab.
	today := time.Now().UTC().Format(time.DateOnly)
	var withCost tripResp
	admin.must(http.StatusCreated, "POST", path+"/expenses", map[string]any{"date": today, "kind": "ticket", "amount": 550}, &withCost)
	x = travel(admin)
	if x.Total.Actual != 550 || x.Total.Reserved != 450 || x.Total.Remaining != 2500 || x.Trips[0].Travellers[0].Actual != 550 {
		t.Errorf("spent: %+v", x.Total)
	}
	var b struct {
		Total struct {
			ActualExpense float64 `json:"actual_expense"`
			Remaining     float64 `json:"remaining"`
		} `json:"total"`
		Travel *travelResp `json:"travel"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/budget", nil, &b)
	if b.Total.ActualExpense != 550 || b.Total.Remaining != 2950 || b.Travel == nil || b.Travel.Total.Remaining != 2500 {
		t.Errorf("budget: %+v", b)
	}
	var bill struct {
		Costs []struct {
			ID string `json:"id"`
		} `json:"costs"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/billing", nil, &bill)
	if len(bill.Costs) != 1 || bill.Costs[0].ID != withCost.Travellers[0].Expenses[0].ID {
		t.Errorf("hakediş costs: %+v", bill)
	}
	if got := admin.do("POST", path+"/expenses", map[string]any{"date": today, "kind": "visa", "amount": 5, "currency": "USD"}, nil); got != http.StatusCreated {
		t.Fatalf("usd expense: %d", got)
	}
	if x = travel(admin); len(x.MissingFX) != 1 || x.Total.Actual != 550 {
		t.Errorf("missing rate: %+v", x)
	}

	// New dates or another city ask the traveller again and release the budget.
	admin.must(http.StatusOK, "PATCH", path, map[string]any{"end_date": day(5)}, nil)
	if x = travel(admin); x.Total.Reserved != 0 || x.Trips[0].Travellers[0].Status != "pending" || x.Trips[0].Travellers[0].Days != 6 {
		t.Errorf("dates changed: %+v", x)
	}
	dev.must(http.StatusNoContent, "POST", path+"/accept", map[string]any{}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/trips/"+trip.ID, map[string]any{"purpose": "Kickoff 2"}, nil)
	if mine()[0].Travellers[0].Status != "accepted" {
		t.Error("a new purpose must not ask again")
	}
	admin.must(http.StatusOK, "PATCH", "/api/v1/trips/"+trip.ID, map[string]any{"city": "Busan"}, nil)
	if mine()[0].Travellers[0].Status != "pending" {
		t.Error("a new city must ask again")
	}

	// Conflicts: a leave and another trip on the same days.
	dev2 := map[string]any{"purpose": "Fuar", "city": "Berlin", "country": "DE", "travellers": []map[string]any{{"user_id": otherID, "start_date": day(1), "end_date": day(2)}}}
	other.must(http.StatusCreated, "POST", "/api/v1/leaves", map[string]any{"resource": "me", "start_date": day(2), "end_date": day(3)}, nil)
	var second tripResp
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/trips", dev2, &second)
	if c := second.Travellers[0].Conflicts; len(c) != 1 || c[0].Kind != "leave" {
		t.Errorf("conflicts: %+v", c)
	}

	// Deleting: not while someone is on it, nor with costs.
	if got := admin.do("DELETE", "/api/v1/trips/"+trip.ID, nil, &er); got != http.StatusConflict {
		t.Errorf("delete a sent trip: %d", got)
	}
	admin.must(http.StatusOK, "POST", path+"/cancel", map[string]any{}, nil)
	if x = travel(admin); x.Total.Queued != 0 || x.Total.Actual != 550 {
		t.Errorf("cancelled: %+v", x.Total)
	}
	if got := admin.do("DELETE", "/api/v1/trips/"+trip.ID, nil, &er); got != http.StatusConflict {
		t.Errorf("delete a trip with costs: %d", got)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/trips/"+second.ID, nil, nil)

	// Report over every visible project, and its downloads.
	var rep struct {
		Total    travelFig `json:"total"`
		Projects []struct {
			ProjectKey string `json:"project_key"`
		} `json:"projects"`
		Trips []struct {
			Status string `json:"status"`
		} `json:"trips"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/reports/travel", nil, &rep)
	if len(rep.Projects) != 1 || len(rep.Trips) != 1 {
		t.Errorf("report: %+v", rep)
	}
	for _, q := range []string{"format=xlsx", "format=csv&view=trips"} {
		if got := admin.do("GET", "/api/v1/reports/travel?"+q, nil, nil); got != http.StatusOK {
			t.Errorf("%s: %d", q, got)
		}
	}
	outsider.must(http.StatusOK, "GET", "/api/v1/reports/travel", nil, &rep)
	if len(rep.Projects) != 0 || len(rep.Trips) != 0 {
		t.Errorf("outsider's report: %+v", rep)
	}
	if got := outsider.do("GET", "/api/v1/projects/HPM/travel", nil, &er); got != http.StatusNotFound {
		t.Errorf("outsider: %d", got)
	}
}
