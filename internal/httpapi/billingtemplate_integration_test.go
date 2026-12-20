package httpapi

import (
	"net/http"
	"testing"
)

// TestBillingTemplates: the preset template, a custom one, applying it to
// a project (dates from the contract period), replace, and who may manage
// templates (ADR 0048).
func TestBillingTemplates(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x"}, nil)
	pm, pmID := admin.invitee(box, "p@acme.test", "pm")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+pmID, map[string]any{"role": "pm"}, nil)

	type tpl struct {
		ID      string  `json:"id"`
		Name    string  `json:"name"`
		Percent float64 `json:"percent"`
	}
	var list struct{ Items []tpl }
	pm.must(http.StatusOK, "GET", "/api/v1/billing-templates", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Percent != 100 {
		t.Fatalf("preset: %+v", list.Items)
	}
	body := map[string]any{"name": "Aylık 4 eşit", "lines": []map[string]any{
		{"name": "1", "kind": "progress", "percent": 25, "position": 0, "offset_days": 30},
		{"name": "2", "kind": "progress", "percent": 25, "position": 50},
		{"name": "3", "kind": "progress", "percent": 25, "position": 75},
		{"name": "Final", "kind": "final", "percent": 25, "position": 100, "offset_days": -1},
	}}
	if got := pm.do("POST", "/api/v1/billing-templates", body, nil); got != http.StatusForbidden {
		t.Fatalf("pm manages templates: %d", got)
	}
	var er errResp
	bad := map[string]any{"name": "x", "lines": []map[string]any{{"name": "a", "kind": "final", "percent": 60}, {"name": "b", "kind": "progress", "percent": 50}}}
	if got := admin.do("POST", "/api/v1/billing-templates", bad, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "lines" {
		t.Fatalf("over 100: %d %+v", got, er)
	}
	var mine tpl
	admin.must(http.StatusCreated, "POST", "/api/v1/billing-templates", body, &mine)
	if got := admin.do("POST", "/api/v1/billing-templates", body, nil); got != http.StatusConflict {
		t.Fatalf("duplicate name: %d", got)
	}

	pm.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/contract", map[string]any{"contract_value": 1000, "currency": "USD",
		"start_date": "2025-01-01", "end_date": "2025-12-31"}, nil)
	type billing struct {
		Name    string  `json:"name"`
		Percent float64 `json:"percent"`
		DueDate string  `json:"due_date"`
	}
	var applied struct{ Items []billing }
	pm.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/billing-templates/"+mine.ID+"/apply", map[string]any{}, &applied)
	want := []string{"2025-01-31", "2025-07-02", "2025-10-01", "2025-12-30"}
	for i, b := range applied.Items {
		if b.DueDate != want[i] {
			t.Fatalf("line %d due %s, want %s", i, b.DueDate, want[i])
		}
	}
	// Again without replace: over 100 %, nothing is added.
	if got := pm.do("POST", "/api/v1/projects/HPM/billing-templates/"+list.Items[0].ID+"/apply", map[string]any{}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "replace" {
		t.Fatalf("apply over 100: %d %+v", got, er)
	}
	pm.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/billing-templates/"+list.Items[0].ID+"/apply", map[string]any{"replace": true}, &applied)
	var plan struct{ Billings []billing }
	pm.must(http.StatusOK, "GET", "/api/v1/projects/HPM/billing", nil, &plan)
	if len(plan.Billings) != 3 || plan.Billings[0].Name != "Avans" || plan.Billings[1].DueDate != "2025-07-02" {
		t.Fatalf("replaced plan: %+v", plan.Billings)
	}

	admin.must(http.StatusOK, "PUT", "/api/v1/billing-templates/"+mine.ID, map[string]any{"name": "Çeyreklik", "lines": body["lines"]}, &mine)
	if mine.Name != "Çeyreklik" {
		t.Fatalf("renamed: %+v", mine)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/billing-templates/"+mine.ID, nil, nil)
}
