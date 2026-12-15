package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/db"
)

type multiGantt struct {
	StartDate  string `json:"start_date"`
	FinishDate string `json:"finish_date"`
	Projects   []struct {
		Key        string   `json:"key"`
		FinishDate string   `json:"finish_date"`
		Warnings   []string `json:"warnings"`
	} `json:"projects"`
	Items []struct {
		ID         string  `json:"id"`
		Key        string  `json:"key"`
		ProjectKey string  `json:"project_key"`
		ParentID   *string `json:"parent_id"`
		WBS        string  `json:"wbs"`
		Type       string  `json:"type"`
		FinishDate string  `json:"finish_date"`
	} `json:"items"`
	Dependencies []struct {
		External bool `json:"external"`
	} `json:"dependencies"`
}

// Multi-project Gantt (FR-410): projects side by side, each under its own
// summary row, links between them included; only visible projects.
func TestMultiProjectGantt(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	for _, k := range []string{"APP", "INF"} {
		admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": k, "name": k + " project", "start_date": "2027-01-04"}, nil)
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "NOD", "name": "No date"}, nil)
	mk := func(key string, body map[string]any) item {
		var it item
		admin.must(http.StatusCreated, "POST", "/api/v1/projects/"+key+"/work-items", body, &it)
		return it
	}
	build := mk("INF", map[string]any{"type": "task", "title": "Build", "duration_days": 5})
	ready := mk("INF", map[string]any{"type": "milestone", "title": "Ready"})
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/INF/dependencies", map[string]any{"predecessor": build.Key, "successor": ready.Key}, nil)
	gate := mk("APP", map[string]any{"type": "milestone", "title": "Gate"})
	phase := mk("APP", map[string]any{"type": "phase", "title": "Rollout"})
	mk("APP", map[string]any{"type": "task", "title": "Deploy", "duration_days": 2, "parent_id": phase.ID})
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/dependencies", map[string]any{"predecessor": gate.Key, "successor": phase.Key}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/dependencies", map[string]any{"predecessor": ready.Key, "successor": gate.Key}, nil)
	admin.must(http.StatusOK, "POST", "/api/v1/projects/INF/schedule", map[string]any{}, nil)

	var g multiGantt
	admin.must(http.StatusOK, "GET", "/api/v1/gantt?projects=inf,APP", nil, &g)
	if len(g.Projects) != 2 || g.Projects[0].Key != "INF" || g.StartDate != "2027-01-04" || g.FinishDate != "2027-01-12" {
		t.Fatalf("projects: %+v %s..%s", g.Projects, g.StartDate, g.FinishDate)
	}
	// INF row, its 2 items, APP row, gate, phase, deploy.
	if len(g.Items) != 7 || g.Items[0].Type != "project" || g.Items[0].FinishDate != "2027-01-08" || g.Items[3].Key != "APP" {
		t.Fatalf("items: %+v", g.Items)
	}
	if it := g.Items[1]; it.WBS != "1.1" || it.ProjectKey != "INF" || it.ParentID == nil || *it.ParentID != g.Items[0].ID {
		t.Fatalf("INF item: %+v", it)
	}
	if it := g.Items[6]; it.WBS != "2.2.1" || it.FinishDate != "2027-01-12" {
		t.Fatalf("deploy: %+v", it)
	}
	// 3 links, the cross-project one listed once.
	if len(g.Dependencies) != 3 {
		t.Fatalf("deps: %+v", g.Dependencies)
	}

	// No filter: every live project the caller sees; one without a start date is listed with a warning.
	g = multiGantt{}
	admin.must(http.StatusOK, "GET", "/api/v1/gantt", nil, &g)
	if len(g.Projects) != 3 || g.Projects[2].Key != "NOD" || len(g.Projects[2].Warnings) != 1 {
		t.Fatalf("all: %+v", g.Projects)
	}

	// Portfolio: its projects and those of its programs.
	owner, err := db.Open(context.Background(), e.owner)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	var portfolio string
	if err := owner.QueryRow(context.Background(), `
		WITH pf AS (INSERT INTO portfolio (tenant_id, kind, name) SELECT id, 'portfolio', 'Dijital' FROM tenant RETURNING id, tenant_id),
		     pg AS (INSERT INTO portfolio (tenant_id, parent_id, kind, name) SELECT tenant_id, id, 'program', 'Altyapı' FROM pf RETURNING id),
		     u1 AS (UPDATE project SET portfolio_id = (SELECT id FROM pf) WHERE key = 'APP'),
		     u2 AS (UPDATE project SET portfolio_id = (SELECT id FROM pg) WHERE key = 'INF')
		SELECT id FROM pf`).Scan(&portfolio); err != nil {
		t.Fatal(err)
	}
	g = multiGantt{}
	admin.must(http.StatusOK, "GET", "/api/v1/gantt?portfolio="+portfolio, nil, &g)
	if len(g.Projects) != 2 {
		t.Fatalf("portfolio: %+v", g.Projects)
	}

	// A member sees only their projects; naming another is 404.
	dev, devID := admin.invitee(box, "dev@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+devID, map[string]any{"role": "viewer"}, nil)
	g = multiGantt{}
	dev.must(http.StatusOK, "GET", "/api/v1/gantt", nil, &g)
	if len(g.Projects) != 1 || g.Projects[0].Key != "APP" {
		t.Fatalf("member: %+v", g.Projects)
	}
	if got := dev.do("GET", "/api/v1/gantt?projects=APP,INF", nil, nil); got != http.StatusNotFound {
		t.Fatalf("hidden project by key: %d", got)
	}
}
