package httpapi

import (
	"net/http"
	"testing"
)

type baselineRow struct {
	Key            string  `json:"key"`
	Title          string  `json:"title"`
	State          string  `json:"state"`
	BaselineFinish *string `json:"baseline_finish"`
	Finish         *string `json:"finish_date"`
	FinishVariance *int    `json:"finish_variance_days"`
	DurationVar    *int    `json:"duration_variance_days"`
}

type comparison struct {
	FinishDate     string        `json:"finish_date"`
	FinishVariance int           `json:"finish_variance_days"`
	Items          []baselineRow `json:"items"`
}

func (c comparison) row(t *testing.T, title string) baselineRow {
	t.Helper()
	for _, r := range c.Items {
		if r.Title == title {
			return r
		}
	}
	t.Fatalf("no %s in comparison", title)
	return baselineRow{}
}

func TestBaselines(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	mk := func(body map[string]any) item {
		var it item
		admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", body, &it)
		return it
	}
	a := mk(map[string]any{"type": "task", "title": "A", "duration_days": 3, "estimate_hours": 24})
	b := mk(map[string]any{"type": "task", "title": "B", "duration_days": 2})
	gone := mk(map[string]any{"type": "task", "title": "Gone", "duration_days": 1})
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/dependencies", map[string]any{"predecessor": a.Key, "successor": b.Key}, nil)

	var er errResp
	if got := admin.do("POST", "/api/v1/projects/HPM/baselines", map[string]any{"name": " "}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "name" {
		t.Fatalf("blank name: %d %+v", got, er)
	}
	var bl struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Items      int    `json:"items"`
		FinishDate string `json:"finish_date"`
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/baselines", map[string]any{"name": "Onaylı plan", "note": "kick-off"}, &bl)
	if bl.Items != 3 || bl.FinishDate != "2027-01-08" {
		t.Fatalf("baseline: %+v", bl)
	}
	if got := admin.do("POST", "/api/v1/projects/HPM/baselines", map[string]any{"name": "onaylı PLAN"}, &er); got != http.StatusConflict {
		t.Fatalf("duplicate name: %d", got)
	}

	// Nothing changed yet.
	var cmp comparison
	admin.must(http.StatusOK, "GET", "/api/v1/baselines/"+bl.ID+"/compare", nil, &cmp)
	if cmp.FinishVariance != 0 || cmp.row(t, "B").State != "unchanged" {
		t.Fatalf("fresh comparison: %+v", cmp)
	}

	// A takes 2 days longer: B slips 2 working days (Fri 8 -> Tue 12); Gone is deleted, New added.
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+a.Key, map[string]any{"duration_days": 5}, nil)
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/work-items/"+gone.Key, nil, nil)
	mk(map[string]any{"type": "task", "title": "New", "duration_days": 1})
	cmp = comparison{}
	admin.must(http.StatusOK, "GET", "/api/v1/baselines/"+bl.ID+"/compare", nil, &cmp)
	rb := cmp.row(t, "B")
	if rb.State != "changed" || *rb.BaselineFinish != "2027-01-08" || *rb.Finish != "2027-01-12" || *rb.FinishVariance != 2 {
		t.Fatalf("B: %+v", rb)
	}
	if ra := cmp.row(t, "A"); *ra.DurationVar != 2 {
		t.Fatalf("A: %+v", ra)
	}
	if cmp.row(t, "Gone").State != "removed" || cmp.row(t, "New").State != "added" || cmp.FinishVariance != 2 {
		t.Fatalf("states: %+v", cmp)
	}

	// A second baseline; both are listed, newest first.
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/baselines", map[string]any{"name": "Revize 1"}, nil)
	var list struct{ Items []struct{ Name string } }
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/baselines", nil, &list)
	if len(list.Items) != 2 || list.Items[0].Name != "Revize 1" {
		t.Fatalf("list: %+v", list.Items)
	}

	// Members read and compare, but only managers take, rename or delete.
	dev, devID := admin.invitee(box, "dev@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/HPM/members/"+devID, map[string]any{"role": "member"}, nil)
	dev.must(http.StatusOK, "GET", "/api/v1/baselines/"+bl.ID+"/compare", nil, nil)
	if got := dev.do("POST", "/api/v1/projects/HPM/baselines", map[string]any{"name": "x"}, nil); got != http.StatusForbidden {
		t.Fatalf("member takes baseline: %d", got)
	}
	if got := dev.do("DELETE", "/api/v1/baselines/"+bl.ID, nil, nil); got != http.StatusForbidden {
		t.Fatalf("member deletes baseline: %d", got)
	}
	outsider, _ := admin.invitee(box, "out@acme.test", "member")
	if got := outsider.do("GET", "/api/v1/baselines/"+bl.ID+"/compare", nil, nil); got != http.StatusNotFound {
		t.Fatalf("outsider compares: %d", got)
	}

	admin.must(http.StatusOK, "PATCH", "/api/v1/baselines/"+bl.ID, map[string]any{"name": "İlk plan"}, &bl)
	if bl.Name != "İlk plan" {
		t.Fatalf("rename: %+v", bl)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/baselines/"+bl.ID, nil, nil)
	if got := admin.do("GET", "/api/v1/baselines/"+bl.ID+"/compare", nil, nil); got != http.StatusNotFound {
		t.Fatalf("deleted baseline: %d", got)
	}
}
