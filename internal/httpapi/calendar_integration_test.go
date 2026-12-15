package httpapi

import (
	"net/http"
	"testing"
)

type calResp struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	WorkingDays []int   `json:"working_days"`
	HoursPerDay float64 `json:"hours_per_day"`
	IsDefault   bool    `json:"is_default"`
	Country     *string `json:"country"`
	Exceptions  []struct {
		Day     string  `json:"day"`
		Working bool    `json:"working"`
		Note    *string `json:"note"`
	} `json:"exceptions"`
}

type leaveResp struct {
	ID         string   `json:"id"`
	ResourceID string   `json:"resource_id"`
	StartDate  string   `json:"start_date"`
	EndDate    string   `json:"end_date"`
	Hours      *float64 `json:"hours"`
	Kind       string   `json:"kind"`
}

// Calendars (FR-404): CRUD by admin / PMO, built-in holidays, the default
// calendar drives scheduling, project calendars; leave (FR-701) self-service.
func TestCalendarsAndLeave(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "HPM", "name": "x", "start_date": "2027-01-04"}, nil)
	var task item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/HPM/work-items", map[string]any{"type": "task", "title": "A", "duration_days": 2}, &task)
	dev, _ := admin.invitee(box, "d@acme.test", "member")

	var tr calResp
	admin.must(http.StatusCreated, "POST", "/api/v1/calendars", map[string]any{"name": "Türkiye", "country": "TR", "is_default": true}, &tr)
	if !tr.IsDefault || tr.HoursPerDay != 8 || len(tr.WorkingDays) != 5 {
		t.Fatalf("create: %+v", tr)
	}
	var er errResp
	admin.must(http.StatusConflict, "POST", "/api/v1/calendars", map[string]any{"name": "türkiye"}, &er)
	admin.must(http.StatusUnprocessableEntity, "POST", "/api/v1/calendars", map[string]any{"name": "X", "working_days": []int{0}}, nil)
	admin.must(http.StatusUnprocessableEntity, "POST", "/api/v1/calendars", map[string]any{"name": "X", "country": "DE"}, nil)
	dev.must(http.StatusForbidden, "POST", "/api/v1/calendars", map[string]any{"name": "Mine"}, nil)

	// Built-in TR holidays: seven fixed days, idempotent.
	var added struct{ Added int }
	admin.must(http.StatusOK, "POST", "/api/v1/calendars/"+tr.ID+"/holidays", map[string]any{"year": 2027}, &added)
	if added.Added != 7 {
		t.Fatalf("holidays: %+v", added)
	}
	admin.must(http.StatusOK, "POST", "/api/v1/calendars/"+tr.ID+"/holidays", map[string]any{"year": 2027}, &added)
	if added.Added != 0 {
		t.Fatalf("holidays again: %+v", added)
	}

	// A company day off on Tuesday moves the default-calendar schedule.
	var s schedResp
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/schedule", nil, &s)
	if f := s.item(t, task.Key).FinishDate; f != "2027-01-05" {
		t.Fatalf("before: finish %s", f)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/calendars/"+tr.ID+"/days/2027-01-05", map[string]any{"working": false, "note": "Şirket tatili"}, nil)
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/schedule", nil, &s)
	if f := s.item(t, task.Key).FinishDate; f != "2027-01-06" {
		t.Fatalf("after day off: finish %s", f)
	}
	var detail calResp
	dev.must(http.StatusOK, "GET", "/api/v1/calendars/"+tr.ID+"?year=2027", nil, &detail)
	if len(detail.Exceptions) != 8 || detail.Exceptions[0].Day != "2027-01-01" || *detail.Exceptions[1].Note != "Şirket tatili" {
		t.Fatalf("detail: %+v", detail.Exceptions)
	}

	// A project calendar (six working days, child of TR) wins over the default.
	var six calResp
	admin.must(http.StatusCreated, "POST", "/api/v1/calendars", map[string]any{"name": "Saha", "working_days": []int{1, 2, 3, 4, 5, 6}}, &six)
	admin.must(http.StatusOK, "PATCH", "/api/v1/calendars/"+six.ID, map[string]any{"parent_id": tr.ID}, nil)
	admin.must(http.StatusUnprocessableEntity, "PATCH", "/api/v1/calendars/"+tr.ID, map[string]any{"parent_id": six.ID}, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM", map[string]any{"calendar_id": six.ID}, nil)
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/schedule", nil, &s)
	if f := s.item(t, task.Key).FinishDate; f != "2027-01-06" {
		t.Fatalf("project calendar inherits the day off: finish %s", f)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/calendars/"+six.ID+"/days/2027-01-05", map[string]any{"working": true}, nil)
	admin.must(http.StatusOK, "GET", "/api/v1/projects/HPM/schedule", nil, &s)
	if f := s.item(t, task.Key).FinishDate; f != "2027-01-05" {
		t.Fatalf("child exception wins: finish %s", f)
	}
	admin.must(http.StatusConflict, "DELETE", "/api/v1/calendars/"+six.ID, nil, nil)
	admin.must(http.StatusOK, "PATCH", "/api/v1/projects/HPM", map[string]any{"calendar_id": nil}, nil)
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/calendars/"+six.ID, nil, nil)
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/calendars/"+tr.ID+"/days/2027-01-05", nil, nil)
	admin.must(http.StatusNotFound, "DELETE", "/api/v1/calendars/"+tr.ID+"/days/2027-01-05", nil, nil)

	// Leave: own (resource created on first use), overlap refused, others' hidden.
	var l leaveResp
	dev.must(http.StatusCreated, "POST", "/api/v1/leaves", map[string]any{"start_date": "2027-01-11", "end_date": "2027-01-15"}, &l)
	if l.Kind != "annual" || l.Hours != nil {
		t.Fatalf("leave: %+v", l)
	}
	dev.must(http.StatusConflict, "POST", "/api/v1/leaves", map[string]any{"start_date": "2027-01-15", "hours": 4}, nil)
	dev.must(http.StatusUnprocessableEntity, "POST", "/api/v1/leaves", map[string]any{"start_date": "2027-01-20", "end_date": "2027-01-19"}, nil)
	dev.must(http.StatusUnprocessableEntity, "POST", "/api/v1/leaves", map[string]any{"start_date": "2027-01-20", "kind": "holiday"}, nil)
	var other struct{ ID string }
	admin.must(http.StatusCreated, "POST", "/api/v1/resources", map[string]any{"display_name": "Contractor"}, &other)
	dev.must(http.StatusNotFound, "POST", "/api/v1/leaves", map[string]any{"resource": other.ID, "start_date": "2027-01-20"}, nil)
	var ol leaveResp
	admin.must(http.StatusCreated, "POST", "/api/v1/leaves", map[string]any{"resource": other.ID, "start_date": "2027-01-20", "hours": 4, "kind": "training"}, &ol)

	var list struct{ Items []leaveResp }
	dev.must(http.StatusOK, "GET", "/api/v1/leaves?resource=me", nil, &list)
	if len(list.Items) != 1 || list.Items[0].ID != l.ID {
		t.Fatalf("own leave: %+v", list.Items)
	}
	dev.must(http.StatusForbidden, "GET", "/api/v1/leaves", nil, nil)
	admin.must(http.StatusOK, "GET", "/api/v1/leaves?from=2027-01-16", nil, &list)
	if len(list.Items) != 1 || list.Items[0].ResourceID != other.ID {
		t.Fatalf("all leave from 16th: %+v", list.Items)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/leaves?resource=me", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("admin has no resource: %+v", list.Items)
	}
	dev.must(http.StatusNotFound, "DELETE", "/api/v1/leaves/"+ol.ID, nil, nil)
	dev.must(http.StatusNoContent, "DELETE", "/api/v1/leaves/"+l.ID, nil, nil)
}
