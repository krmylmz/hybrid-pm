package httpapi

import (
	"net/http"
	"testing"
)

type boardResp struct {
	Mode   string `json:"mode"`
	Custom bool   `json:"custom"`
	Sprint *struct {
		ID string `json:"id"`
	} `json:"sprint"`
	Columns []struct {
		Status   string `json:"status"`
		Category string `json:"category"`
		WIPLimit *int   `json:"wip_limit"`
		Count    int    `json:"count"`
		OverWIP  bool   `json:"over_wip"`
	} `json:"columns"`
	Cards []struct {
		Key    string `json:"key"`
		Column string `json:"column"`
	} `json:"cards"`
}

// Board (FR-409): default and custom columns, WIP limits, Scrum vs Kanban,
// done statuses from the columns.
func TestBoard(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "APP", "name": "x"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/members/"+devID, map[string]any{"role": "member"}, nil)
	mk := func(title string, pts float64) item {
		var it item
		admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/work-items", map[string]any{"type": "story", "title": title, "story_points": pts}, &it)
		return it
	}
	a, b, c := mk("A", 3), mk("B", 2), mk("C", 1)

	// Kanban with the default columns.
	var bd boardResp
	dev.must(http.StatusOK, "GET", "/api/v1/projects/APP/board", nil, &bd)
	if bd.Mode != "kanban" || bd.Custom || len(bd.Columns) != 4 || bd.Columns[0].Count != 3 || len(bd.Cards) != 3 {
		t.Fatalf("default board: %+v", bd)
	}

	// Members cannot change columns; managers can. "shipped" is done now.
	cols := []map[string]any{
		{"status": "todo", "name": "Yapılacak", "category": "todo"},
		{"status": "doing", "name": "Yapılıyor", "category": "in_progress", "wip_limit": 1},
		{"status": "shipped", "name": "Yayında", "category": "done"},
	}
	if got := dev.do("PUT", "/api/v1/projects/APP/board/columns", map[string]any{"columns": cols}, nil); got != http.StatusForbidden {
		t.Fatalf("member sets columns: %d", got)
	}
	var er errResp
	for _, bad := range [][]map[string]any{
		{{"status": "todo", "name": "x", "category": "todo"}},                                                      // no done column
		{{"status": "done", "name": "x", "category": "done"}, {"status": "done", "name": "y", "category": "done"}}, // duplicate
		{{"status": "Done", "name": "x", "category": "done"}},
		{{"status": "done", "name": "x", "category": "done", "wip_limit": 0}},
	} {
		if got := admin.do("PUT", "/api/v1/projects/APP/board/columns", map[string]any{"columns": bad}, &er); got != http.StatusUnprocessableEntity {
			t.Fatalf("bad columns %v: %d", bad, got)
		}
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/APP/board/columns", map[string]any{"columns": cols}, nil)

	dev.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+a.Key, map[string]any{"status": "doing"}, nil)
	dev.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+b.Key, map[string]any{"status": "doing"}, nil)
	dev.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+c.Key, map[string]any{"status": "shipped"}, nil)
	bd = boardResp{}
	dev.must(http.StatusOK, "GET", "/api/v1/projects/APP/board", nil, &bd)
	if !bd.Custom || bd.Columns[1].Count != 2 || !bd.Columns[1].OverWIP || bd.Columns[2].Count != 1 {
		t.Fatalf("custom board: %+v", bd)
	}

	// Scrum: the active sprint's cards; "shipped" counts as done.
	var sp struct {
		ID         string  `json:"id"`
		DonePoints float64 `json:"done_points"`
	}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/sprints", map[string]any{"name": "S1", "start_date": "2027-01-04", "end_date": "2027-01-15"}, &sp)
	dev.must(http.StatusOK, "POST", "/api/v1/projects/APP/backlog/move", map[string]any{"ids": []string{a.ID, c.ID}, "sprint_id": sp.ID}, nil)
	admin.must(http.StatusOK, "POST", "/api/v1/sprints/"+sp.ID+"/start", nil, &sp)
	if sp.DonePoints != 1 {
		t.Fatalf("done points with custom done status: %+v", sp)
	}
	bd = boardResp{}
	dev.must(http.StatusOK, "GET", "/api/v1/projects/APP/board", nil, &bd)
	if bd.Mode != "scrum" || bd.Sprint == nil || bd.Sprint.ID != sp.ID || len(bd.Cards) != 2 {
		t.Fatalf("scrum board: %+v", bd)
	}
	var closed struct{ Moved int }
	admin.must(http.StatusOK, "POST", "/api/v1/sprints/"+sp.ID+"/close", map[string]any{}, &closed)
	if closed.Moved != 1 {
		t.Fatalf("closed moved: %+v", closed)
	}
	outsider, _ := admin.invitee(box, "o@acme.test", "member")
	if got := outsider.do("GET", "/api/v1/projects/APP/board", nil, nil); got != http.StatusNotFound {
		t.Fatalf("outsider board: %d", got)
	}
}
