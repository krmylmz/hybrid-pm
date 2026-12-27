package httpapi

import (
	"net/http"
	"testing"
	"time"
)

// Per diem table (ADR 0054): a plan follows it until it is activated, and
// the active trip shows on the team calendar.
func TestPerDiem(t *testing.T) {
	box := make(outbox, 20)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)
	const rates = "/api/v1/per-diem-rates"
	var er errResp
	set := func(country string, amount float64) {
		admin.must(http.StatusOK, "PUT", rates+"/"+country, map[string]any{"amount": amount, "currency": "TRY"}, nil)
	}
	set("KR", 100)
	if got := dev.do("PUT", rates+"/KR", map[string]any{"amount": 1, "currency": "TRY"}, &er); got != http.StatusForbidden {
		t.Errorf("member edits the table: %d", got)
	}
	for _, bad := range []map[string]any{{"amount": 0, "currency": "TRY"}, {"amount": 5, "currency": "x"}} {
		if got := admin.do("PUT", rates+"/KR", bad, &er); got != http.StatusUnprocessableEntity {
			t.Errorf("%v: %d", bad, got)
		}
	}
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }
	plan := func(country, kind string) map[string]any {
		return map[string]any{"purpose": "Kickoff", "city": "Seul", "country": country, "travellers": []map[string]any{
			{"user_id": devID, "start_date": day(1), "end_date": day(3), "costs": []map[string]any{{"kind": kind, "quantity": 3, "from_table": true}}}}}
	}
	for _, bad := range []map[string]any{plan("DE", "per_diem"), plan("KR", "ticket")} {
		if got := admin.do("POST", "/api/v1/projects/HPM/trips", bad, &er); got != http.StatusUnprocessableEntity {
			t.Errorf("%v: %d", bad, got)
		}
	}
	var trip tripResp
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/trips", plan("KR", "per_diem"), &trip)
	path := "/api/v1/trip-travellers/" + trip.Travellers[0].ID
	estimate := func() float64 {
		var out travelResp
		admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/travel", nil, &out)
		return out.Trips[0].Travellers[0].Estimate
	}
	if v := estimate(); v != 300 {
		t.Errorf("from the table: %v", v)
	}
	admin.must(http.StatusOK, "POST", path+"/send", map[string]any{}, nil)
	dev.must(http.StatusNoContent, "POST", path+"/accept", map[string]any{}, nil)
	set("KR", 120)
	if v := estimate(); v != 360 {
		t.Errorf("a plan follows the table: %v", v)
	}
	type calendar struct {
		Rows []struct {
			Me       bool `json:"me"`
			Absences []struct {
				Kind string `json:"kind"`
				Note string `json:"note"`
			} `json:"absences"`
		} `json:"rows"`
	}
	trips := func() (n int, note string) {
		var c calendar
		dev.must(http.StatusOK, "GET", "/api/v1/team-calendar?from="+day(0)+"&to="+day(6), nil, &c)
		for _, r := range c.Rows {
			for _, a := range r.Absences {
				if a.Kind == "trip" && r.Me {
					n, note = n+1, a.Note
				}
			}
		}
		return n, note
	}
	if n, _ := trips(); n != 0 {
		t.Error("an accepted plan is on the calendar already")
	}
	admin.must(http.StatusOK, "POST", path+"/activate", map[string]any{}, nil)
	set("KR", 500)
	if v := estimate(); v != 360 {
		t.Errorf("an active trip is fixed: %v", v)
	}
	admin.must(http.StatusOK, "PATCH", path, map[string]any{"costs": []map[string]any{{"kind": "per_diem", "quantity": 4, "from_table": true}}}, nil)
	if v := estimate(); v != 480 {
		t.Errorf("editing an active trip keeps its rate: %v", v)
	}
	if n, note := trips(); n != 1 || note != "Seul" {
		t.Errorf("calendar: %d %q", n, note)
	}

	// Moved to a country without a rate, the plan keeps the amount.
	draft := plan("KR", "per_diem")
	draft["travellers"].([]map[string]any)[0]["start_date"] = day(20)
	draft["travellers"].([]map[string]any)[0]["end_date"] = day(21)
	var moved tripResp
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/trips", draft, &moved)
	admin.must(http.StatusOK, "PATCH", "/api/v1/trips/"+moved.ID, map[string]any{"country": "DE"}, nil)

	// A deleted rate leaves the plans that followed it with the last amount.
	other := plan("KR", "per_diem")
	other["travellers"].([]map[string]any)[0]["start_date"] = day(40)
	other["travellers"].([]map[string]any)[0]["end_date"] = day(41)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/trips", other, &trip)
	set("KR", 700)
	admin.must(http.StatusNoContent, "DELETE", rates+"/KR", nil, nil)
	var out travelResp
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/travel", nil, &out)
	for _, x := range out.Trips {
		if x.ID == moved.ID && x.Travellers[0].Estimate != 1500 {
			t.Errorf("moved plan: %+v", x.Travellers[0].Estimate)
		}
		if x.ID == trip.ID && x.Travellers[0].Estimate != 2100 {
			t.Errorf("after deleting the rate: %+v", x.Travellers[0].Estimate)
		}
	}
	if got := admin.do("DELETE", rates+"/KR", nil, &er); got != http.StatusNotFound {
		t.Errorf("delete twice: %d", got)
	}
}
