package httpapi

import (
	"net/http"
	"testing"
)

type capResp struct {
	From  string   `json:"from"`
	Weeks []string `json:"weeks"`
	Rows  []struct {
		ResourceID  string  `json:"resource_id"`
		Name        string  `json:"name"`
		Unscheduled float64 `json:"unscheduled_hours"`
		Overloaded  int     `json:"overloaded_weeks"`
		Weeks       []struct {
			Capacity float64  `json:"capacity_hours"`
			Leave    float64  `json:"leave_hours"`
			Load     float64  `json:"load_hours"`
			Percent  *float64 `json:"load_pct"`
		} `json:"weeks"`
		Projects []struct {
			ProjectKey string    `json:"project_key"`
			Hours      []float64 `json:"hours"`
		} `json:"projects"`
	} `json:"rows"`
}

// Capacity heatmap (FR-701, FR-702): calendar, leave and assignments across
// projects; non-managers see only their own row.
func TestCapacity(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	for _, k := range []string{"AAA", "BBB"} {
		admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": k, "name": k, "start_date": "2027-01-04"}, nil)
	}
	var a1, b1, nodate item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/AAA/work-items", map[string]any{"type": "task", "title": "A", "duration_days": 5}, &a1)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/BBB/work-items", map[string]any{"type": "task", "title": "B", "duration_days": 5}, &b1)
	for _, k := range []string{"AAA", "BBB"} {
		admin.must(http.StatusOK, "POST", "/api/v1/projects/"+k+"/schedule", map[string]any{}, nil)
	}
	// Created after scheduling: no saved dates.
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/BBB/work-items", map[string]any{"type": "task", "title": "No date"}, &nodate)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	var res, other struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"user_id": devID, "display_name": "Dev"}, &res)
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"display_name": "Contractor"}, &other)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+a1.Key+"/assignments/"+res.ID, map[string]any{"planned_hours": 30}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+b1.Key+"/assignments/"+res.ID, map[string]any{"planned_hours": 20}, nil)
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+nodate.Key+"/assignments/"+res.ID, map[string]any{"planned_hours": 7}, nil)
	// Friday 2027-01-08 is a company holiday; Thursday the dev is on leave half a day.
	var cal struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/calendars", map[string]any{"name": "Şirket", "is_default": true}, &cal)
	admin.must(http.StatusOK, "PUT", "/api/v1/calendars/"+cal.ID+"/days/2027-01-08", map[string]any{"working": false}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/leaves", map[string]any{"start_date": "2027-01-07", "hours": 4}, nil)

	var c capResp
	admin.must(http.StatusOK, "GET", "/api/v1/capacity?from=2027-01-06&weeks=2", nil, &c)
	if c.From != "2027-01-04" || len(c.Weeks) != 2 || len(c.Rows) != 2 {
		t.Fatalf("report: %+v", c)
	}
	var d = c.Rows[1] // sorted by name: Contractor, Dev
	if d.Name != "Dev" {
		t.Fatalf("order: %+v", c.Rows)
	}
	w := d.Weeks[0]
	// 4 working days (Friday off) x 8 h - 4 h leave = 28 h. The items were
	// scheduled Mon-Fri before the holiday; their hours spread over the four
	// working days, so all 50 h land in week 1.
	if w.Capacity != 28 || w.Leave != 4 || d.Unscheduled != 7 {
		t.Fatalf("dev week 1: %+v / %+v", w, d)
	}
	if w.Load != 50 || len(d.Projects) != 2 || d.Overloaded != 1 || *w.Percent != 178.6 {
		t.Fatalf("dev load: %+v", d)
	}
	if c.Rows[0].Weeks[0].Load != 0 || c.Rows[0].Weeks[0].Capacity != 32 {
		t.Fatalf("contractor: %+v", c.Rows[0])
	}

	// A member sees only their own row; a bad range is rejected.
	dev.must(http.StatusOK, "GET", "/api/v1/capacity?from=2027-01-04&weeks=1", nil, &c)
	if len(c.Rows) != 1 || c.Rows[0].ResourceID != res.ID {
		t.Fatalf("own row: %+v", c.Rows)
	}
	admin.must(http.StatusUnprocessableEntity, "GET", "/api/v1/capacity?weeks=27", nil, nil)
	admin.must(http.StatusUnprocessableEntity, "GET", "/api/v1/capacity?from=x", nil, nil)
}
