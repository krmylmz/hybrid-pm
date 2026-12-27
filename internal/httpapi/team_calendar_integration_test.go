package httpapi

import (
	"net/http"
	"testing"
)

type teamCalResp struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Scope    string `json:"scope"`
	Projects []struct {
		Key string `json:"key"`
	} `json:"projects"`
	Rows []struct {
		Name string `json:"name"`
		Me   bool   `json:"me"`
		Free int    `json:"free_days"`
		Bars []struct {
			ProjectKey string   `json:"project_key"`
			From       string   `json:"from"`
			To         string   `json:"to"`
			Hours      *float64 `json:"hours"`
			Items      []struct {
				Key string `json:"key"`
			} `json:"items"`
		} `json:"bars"`
		Absences []struct {
			Kind      string  `json:"kind"`
			Note      string  `json:"note"`
			LeaveKind *string `json:"leave_kind"`
		} `json:"absences"`
	} `json:"rows"`
}

// Team calendar (ADR 0051): scope, masked projects and private leave kinds.
func TestTeamCalendar(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	for _, k := range []string{"AAA", "BBB"} {
		admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": k, "name": k, "start_date": "2027-01-04"}, nil)
	}
	var a1, b1 item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/AAA/work-items", map[string]any{"type": "task", "title": "A", "duration_days": 2}, &a1)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/BBB/work-items", map[string]any{"type": "task", "title": "Secret", "duration_days": 2}, &b1)
	for _, k := range []string{"AAA", "BBB"} {
		admin.must(http.StatusOK, "POST", "/api/v1/projects/"+k+"/schedule", map[string]any{}, nil)
	}
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	peer, peerID := admin.invitee(box, "p@acme.test", "member")
	_, farID := admin.invitee(box, "f@acme.test", "member")
	guest, guestID := admin.invitee(box, "g@acme.test", "guest")
	res := map[string]string{}
	for name, id := range map[string]string{"Dev": devID, "Peer": peerID, "Far": farID, "Guest": guestID} {
		var r struct{ ID string }
		admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"user_id": id, "display_name": name}, &r)
		res[name] = r.ID
	}
	for _, id := range []string{devID, peerID} {
		admin.must(http.StatusOK, "PUT", "/api/v1/projects/AAA/members/"+id, map[string]any{"role": "member"}, nil)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/BBB/members/"+devID, map[string]any{"role": "member"}, nil)
	// Dev: 8 h on AAA by assignment, assignee of the BBB item without hours.
	admin.must(http.StatusOK, "PUT", "/api/v1/work-items/"+a1.Key+"/assignments/"+res["Dev"], map[string]any{"planned_hours": 8}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/work-items/"+b1.Key, map[string]any{"assignee_id": devID}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/leaves", map[string]any{"start_date": "2027-01-07", "kind": "sick"}, nil)
	var cal struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/calendars", map[string]any{"name": "Şirket", "is_default": true}, &cal)
	admin.must(http.StatusOK, "PUT", "/api/v1/calendars/"+cal.ID+"/days/2027-01-08", map[string]any{"working": false, "note": "Şirket günü"}, nil)

	const week = "/api/v1/team-calendar?from=2027-01-04&to=2027-01-10"
	var c teamCalResp
	admin.must(http.StatusOK, "GET", week, nil, &c)
	if c.Scope != "all" || len(c.Rows) != 4 || len(c.Projects) != 2 {
		t.Fatalf("admin: %+v", c)
	}
	d := c.Rows[0]
	if d.Name != "Dev" || len(d.Bars) != 2 || d.Free != 1 || *d.Bars[0].Hours != 4 || d.Bars[0].To != "2027-01-05" || d.Bars[1].Hours != nil || d.Bars[1].Items[0].Key != b1.Key {
		t.Fatalf("dev row: %+v", d)
	}
	if len(d.Absences) != 3 || *d.Absences[0].LeaveKind != "sick" || d.Absences[1].Note != "Şirket günü" || d.Absences[2].Kind != "off" {
		t.Fatalf("dev absences: %+v", d.Absences)
	}

	// A teammate sees the shared project's people only; the other project is
	// masked and the kind of leave is private.
	c = teamCalResp{} // decoding into a used value keeps omitted fields
	peer.must(http.StatusOK, "GET", week, nil, &c)
	if c.Scope != "team" || len(c.Rows) != 2 || !c.Rows[1].Me || len(c.Projects) != 1 {
		t.Fatalf("peer: %+v", c)
	}
	d = c.Rows[0]
	if len(d.Bars) != 2 || d.Bars[0].ProjectKey != "" || len(d.Bars[0].Items) != 0 || d.Bars[1].ProjectKey != "AAA" {
		t.Fatalf("masked: %+v", d.Bars)
	}
	if d.Absences[0].Kind != "leave" || d.Absences[0].LeaveKind != nil {
		t.Fatalf("private leave: %+v", d.Absences)
	}
	c = teamCalResp{}
	dev.must(http.StatusOK, "GET", week, nil, &c)
	if !c.Rows[0].Me || *c.Rows[0].Absences[0].LeaveKind != "sick" {
		t.Fatalf("own leave: %+v", c.Rows[0])
	}

	guest.must(http.StatusForbidden, "GET", week, nil, nil)
	// A disabled account leaves the calendar.
	admin.must(http.StatusOK, "PATCH", "/api/v1/users/"+farID, map[string]any{"status": "disabled"}, nil)
	c = teamCalResp{}
	admin.must(http.StatusOK, "GET", "/api/v1/team-calendar?from=2027-01-01&to=2027-12-31", nil, &c)
	if len(c.Rows) != 3 || len(c.Rows[0].Bars[0].Items) != 0 {
		t.Fatalf("year: %+v", c.Rows)
	}
	for _, q := range []string{"from=x", "from=2027-01-04&to=2027-01-03", "from=2027-01-01&to=2028-02-01"} {
		admin.must(http.StatusUnprocessableEntity, "GET", "/api/v1/team-calendar?"+q, nil, nil)
	}
}
