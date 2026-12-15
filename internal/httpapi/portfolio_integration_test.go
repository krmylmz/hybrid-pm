package httpapi

import (
	"net/http"
	"testing"
)

type portfolioResp struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parent_id"`
	Kind     string  `json:"kind"`
	Name     string  `json:"name"`
	Projects int     `json:"projects"`
}

// Portfolios and programs (FR-201): admins define the structure, projects
// join through portfolio_id, and the multi-project Gantt filters by it.
func TestPortfolios(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	var er errResp
	if got := admin.do("POST", "/api/v1/portfolios", map[string]any{"kind": "program", "name": "Orphan"}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "parent_id" {
		t.Fatalf("program without parent: %d %+v", got, er)
	}
	var pf, pg, sub portfolioResp
	admin.must(http.StatusCreated, "POST", "/api/v1/portfolios", map[string]any{"kind": "portfolio", "name": "Dijital dönüşüm"}, &pf)
	if got := admin.do("POST", "/api/v1/portfolios", map[string]any{"kind": "portfolio", "name": "x", "parent_id": pf.ID}, &er); got != http.StatusUnprocessableEntity {
		t.Fatalf("portfolio with parent: %d", got)
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/portfolios", map[string]any{"kind": "program", "name": "ERP programı", "parent_id": pf.ID}, &pg)
	admin.must(http.StatusCreated, "POST", "/api/v1/portfolios", map[string]any{"kind": "program", "name": "Altyapı", "parent_id": pg.ID}, &sub)
	if got := admin.do("PATCH", "/api/v1/portfolios/"+pg.ID, map[string]any{"parent_id": sub.ID}, &er); got != http.StatusUnprocessableEntity || er.Error.Field != "parent_id" {
		t.Fatalf("cycle: %d %+v", got, er)
	}

	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "ERP", "name": "ERP", "start_date": "2027-01-04", "portfolio_id": pg.ID}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "INF", "name": "INF", "start_date": "2027-01-04"}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "OUT", "name": "OUT", "start_date": "2027-01-04"}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/projects/INF", map[string]any{"portfolio_id": sub.ID}, nil)

	var list struct{ Items []portfolioResp }
	admin.must(http.StatusOK, "GET", "/api/v1/portfolios", nil, &list)
	if len(list.Items) != 3 || list.Items[0].ID != pf.ID || list.Items[1].ID != pg.ID || list.Items[1].Projects != 1 {
		t.Fatalf("list: %+v", list.Items)
	}
	var g multiGantt
	admin.must(http.StatusOK, "GET", "/api/v1/gantt?portfolio="+pf.ID, nil, &g)
	if len(g.Projects) != 2 {
		t.Fatalf("gantt by portfolio: %+v", g.Projects)
	}

	if got := admin.do("DELETE", "/api/v1/portfolios/"+sub.ID, nil, &er); got != http.StatusConflict || er.Error.Code != "portfolio_not_empty" {
		t.Fatalf("delete non-empty: %d %+v", got, er)
	}
	admin.must(http.StatusOK, "PATCH", "/api/v1/projects/INF", map[string]any{"portfolio_id": nil}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/portfolios/"+sub.ID, map[string]any{"name": "Altyapı ve ağ", "parent_id": pf.ID}, &sub)
	if sub.Name != "Altyapı ve ağ" || *sub.ParentID != pf.ID {
		t.Fatalf("update: %+v", sub)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/portfolios/"+sub.ID, nil, nil)

	// Members read the structure but do not define it.
	mem, _ := admin.invitee(box, "m@acme.test", "member")
	mem.must(http.StatusOK, "GET", "/api/v1/portfolios", nil, nil)
	if got := mem.do("POST", "/api/v1/portfolios", map[string]any{"kind": "portfolio", "name": "x"}, nil); got != http.StatusForbidden {
		t.Fatalf("member creates: %d", got)
	}
}
