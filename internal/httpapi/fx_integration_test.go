package httpapi

import (
	"net/http"
	"testing"
)

// Manual exchange rates (FR-606): admins enter and replace them, everyone
// reads them, and planned cost picks them up at once.
func TestFXRates(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	var er errResp
	for _, body := range []map[string]any{
		{"base": "EUR", "quote": "EUR", "rate_date": "2027-01-01", "rate": 1},
		{"base": "EURO", "quote": "TRY", "rate_date": "2027-01-01", "rate": 1},
		{"base": "EUR", "quote": "TRY", "rate_date": "2027-01-01", "rate": 0},
		{"base": "EUR", "quote": "TRY", "rate_date": "01.01.2027", "rate": 1},
	} {
		if got := admin.do("PUT", "/api/v1/fx-rates", body, &er); got != http.StatusUnprocessableEntity {
			t.Fatalf("%v: %d", body, got)
		}
	}
	type fx struct {
		Base, Quote string
		RateDate    string  `json:"rate_date"`
		Rate        float64 `json:"rate"`
		EnteredBy   *string `json:"entered_by"`
	}
	var f fx
	admin.must(http.StatusOK, "PUT", "/api/v1/fx-rates", map[string]any{"base": "eur", "quote": "TRY", "rate_date": "2027-01-01", "rate": 35.5}, &f)
	if f.Base != "EUR" || f.Rate != 35.5 || f.EnteredBy == nil {
		t.Fatalf("set: %+v", f)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/fx-rates", map[string]any{"base": "EUR", "quote": "TRY", "rate_date": "2027-01-01", "rate": 36}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/fx-rates", map[string]any{"base": "USD", "quote": "TRY", "rate_date": "2027-01-02", "rate": 33}, nil)

	// Planned cost uses the rate as soon as it is entered.
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	var it item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A", "duration_days": 1}, &it)
	var res struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"display_name": "Consultant"}, &res)
	admin.must(http.StatusCreated, "POST", "/api/v1/rate-cards", map[string]any{"resource_id": res.ID, "cost_rate": 10, "currency": "EUR", "valid_from": "2027-01-01"}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+it.Key+"/assignments/"+res.ID, map[string]any{"planned_hours": 2}, nil)
	var c costResp
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/costs", nil, &c)
	if c.PlannedCost != 720 || !c.Complete {
		t.Fatalf("cost: %+v", c)
	}

	// Members read; only admin and pmo write.
	mem, _ := admin.invitee(box, "m@acme.test", "member")
	var list struct{ Items []fx }
	mem.must(http.StatusOK, "GET", "/api/v1/fx-rates?currency=eur", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Rate != 36 {
		t.Fatalf("list: %+v", list.Items)
	}
	if got := mem.do("PUT", "/api/v1/fx-rates", map[string]any{"base": "EUR", "quote": "TRY", "rate_date": "2027-01-03", "rate": 1}, nil); got != http.StatusForbidden {
		t.Fatalf("member writes: %d", got)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/fx-rates/EUR/TRY/2027-01-01", nil, nil)
	if got := admin.do("DELETE", "/api/v1/fx-rates/EUR/TRY/2027-01-01", nil, nil); got != http.StatusNotFound {
		t.Fatalf("delete twice: %d", got)
	}
	list.Items = nil
	admin.must(http.StatusOK, "GET", "/api/v1/fx-rates?from=2027-01-02", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Base != "USD" {
		t.Fatalf("after delete: %+v", list.Items)
	}
}
