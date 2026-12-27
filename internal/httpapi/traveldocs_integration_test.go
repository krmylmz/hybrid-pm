package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Travel documents (ADR 0053): who sees what, and what never leaks.
func TestTravelDocuments(t *testing.T) {
	box := make(outbox, 20)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	pm, pmID := admin.invitee(box, "p@acme.test", "pm")
	dev, devID := admin.invitee(box, "d@acme.test", "viewer") // read-only role, own data
	mate, mateID := admin.invitee(box, "m@acme.test", "member")
	for id, role := range map[string]string{pmID: "pm", devID: "member", mateID: "member"} {
		admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+id, map[string]any{"role": role}, nil)
	}
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }
	const mine = "/api/v1/my-travel-documents"
	type docs struct {
		Citizenships []string         `json:"citizenships"`
		Documents    []map[string]any `json:"documents"`
	}
	var got docs
	in := map[string]any{"citizenships": []string{"TR"}, "documents": []map[string]any{
		{"kind": "passport", "area": "TR", "valid_until": day(900)},
		{"kind": "visa", "area": "SCHENGEN", "visa_type": "secret-visa-type", "entries": "multiple", "valid_from": day(-10), "valid_until": day(60)},
		{"kind": "licence", "area": "TR", "classes": []string{"B"}, "international": true}}}
	dev.must(http.StatusOK, "PUT", mine, in, &got)
	dev.must(http.StatusOK, "PUT", mine, in, &got) // replaces, does not add
	if len(got.Citizenships) != 1 || len(got.Documents) != 3 {
		t.Fatalf("saved: %+v", got)
	}
	var er errResp
	if c := dev.do("PUT", mine, map[string]any{"documents": []map[string]any{{"kind": "passport", "area": "TR"}}}, &er); c != http.StatusUnprocessableEntity {
		t.Errorf("passport without a date: %d", c)
	}
	theirs := "/api/v1/users/" + devID + "/travel-documents"
	admin.must(http.StatusOK, "GET", theirs, nil, &got)
	if len(got.Documents) != 3 {
		t.Errorf("admin sees %+v", got)
	}
	for name, c := range map[string]*client{"pm": pm, "member": mate} {
		if st := c.do("GET", theirs, nil, &er); st != http.StatusForbidden {
			t.Errorf("%s reads documents: %d", name, st)
		}
	}

	traveller := func(visa bool) map[string]any {
		return map[string]any{"user_id": devID, "start_date": day(10), "end_date": day(14), "visa_required": visa,
			"costs": []map[string]any{{"kind": "vehicle", "quantity": 1, "unit_amount": 1}}}
	}
	type trip struct {
		ID         string `json:"id"`
		Travellers []struct {
			ID        string `json:"id"`
			Visa      bool   `json:"visa_required"`
			Documents *struct {
				Status string           `json:"status"`
				Checks []map[string]any `json:"checks"`
			} `json:"documents"`
		} `json:"travellers"`
	}
	var tr trip
	pm.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/trips", map[string]any{"purpose": "Visit", "city": "Berlin", "country": "DE",
		"travellers": []map[string]any{traveller(true)}}, &tr)
	if !tr.Travellers[0].Visa || tr.Travellers[0].Documents != nil {
		t.Errorf("write result (also audited) carries a verdict: %+v", tr)
	}
	path := "/api/v1/trip-travellers/" + tr.Travellers[0].ID
	pm.must(http.StatusOK, "POST", path+"/send", map[string]any{}, nil)
	seen := func(c *client) trip {
		var out struct {
			Trips []trip `json:"trips"`
		}
		c.must(http.StatusOK, "GET", "/api/v1/projects/HPM/travel", nil, &out)
		return out.Trips[0]
	}
	if d := seen(pm).Travellers[0].Documents; d == nil || d.Status != "ok" || len(d.Checks) != 0 {
		t.Errorf("manager's verdict: %+v", d)
	}
	if v := seen(mate).Travellers[0]; v.Documents != nil || v.Visa {
		t.Errorf("a team member sees %+v", v)
	}
	var my struct {
		Items []trip `json:"items"`
	}
	dev.must(http.StatusOK, "GET", "/api/v1/my-trips", nil, &my)
	if d := my.Items[0].Travellers[0].Documents; d == nil || len(d.Checks) != 3 {
		t.Errorf("own checks: %+v", d)
	}
	// The trip moves out of the visa's area.
	pm.must(http.StatusOK, "PATCH", "/api/v1/trips/"+tr.ID, map[string]any{"country": "GB", "city": "London"}, nil)
	if d := seen(pm).Travellers[0].Documents; d.Status != "missing" {
		t.Errorf("visa for another area: %+v", d)
	}
	pm.must(http.StatusOK, "PATCH", path, map[string]any{"visa_required": false}, nil)
	if d := seen(pm).Travellers[0].Documents; d.Status != "ok" {
		t.Errorf("no visa needed: %+v", d)
	}

	// API tokens do not reach documents.
	var tok struct {
		Token string `json:"token"`
	}
	dev.must(http.StatusCreated, "POST", "/api/v1/api-tokens", map[string]any{"name": "x", "scope": "read"}, &tok)
	if st, _ := e.bearer(tok.Token, "GET", mine, nil); st != http.StatusForbidden {
		t.Errorf("token reads documents: %d", st)
	}

	// The audit log keeps who and when, never what.
	var updates, leaks int
	conn, err := pgx.Connect(context.Background(), e.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if err := conn.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE entity = 'travel_documents'),
		count(*) FILTER (WHERE concat(before, after) ~ 'secret-visa-type|"documents"') FROM audit_log`).Scan(&updates, &leaks); err != nil {
		t.Fatal(err)
	}
	if updates != 2 || leaks != 0 {
		t.Errorf("audit: %d updates, %d leaks", updates, leaks)
	}
}
