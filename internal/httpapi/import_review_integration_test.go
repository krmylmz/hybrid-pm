package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

type importPerson struct {
	Name       string   `json:"name"`
	Items      int      `json:"items"`
	Hours      float64  `json:"hours"`
	Rate       *float64 `json:"rate"`
	Action     string   `json:"action"`
	Auto       bool     `json:"auto"`
	UserID     *string  `json:"user_id"`
	ResourceID *string  `json:"resource_id"`
}

type importReview struct {
	Items              int            `json:"items"`
	ByType             map[string]int `json:"by_type"`
	Assigned           int            `json:"assigned"`
	Assignments        int            `json:"assignments"`
	ResourcesCreated   int            `json:"resources_created"`
	RatesCreated       int            `json:"rates_created"`
	MembersAdded       int            `json:"members_added"`
	SprintsCreated     int            `json:"sprints_created"`
	CanCreateResources bool           `json:"can_create_resources"`
	People             []importPerson `json:"people"`
	Sprints            []struct {
		Name      string `json:"name"`
		Items     int    `json:"items"`
		StartDate string `json:"start_date"`
		EndDate   string `json:"end_date"`
	} `json:"sprints"`
	Log []struct {
		Level string `json:"level"`
		Code  string `json:"code"`
		Item  string `json:"item"`
	} `json:"log"`
}

func (r importReview) person(t *testing.T, name string) importPerson {
	t.Helper()
	for _, p := range r.People {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("no person %q in %+v", name, r.People)
	return importPerson{}
}

const mspdiPeople = `<?xml version="1.0" encoding="UTF-8"?>
<Project xmlns="http://schemas.microsoft.com/project">
  <Title>ERP</Title><StartDate>2027-01-04T08:00:00</StartDate><MinutesPerDay>480</MinutesPerDay><CurrencyCode>TRY</CurrencyCode>
  <Tasks>
    <Task><UID>1</UID><ID>1</ID><Name>Workshops</Name><OutlineLevel>1</OutlineLevel><Duration>PT40H0M0S</Duration><Work>PT60H0M0S</Work></Task>
    <Task><UID>2</UID><ID>2</ID><Name>Spec</Name><OutlineLevel>1</OutlineLevel><Duration>PT16H0M0S</Duration>
      <ConstraintType>3</ConstraintType><ConstraintDate>2027-01-20T17:00:00</ConstraintDate></Task>
  </Tasks>
  <Resources>
    <Resource><UID>1</UID><Name>Dev One</Name><Type>1</Type><EmailAddress>d@acme.test</EmailAddress></Resource>
    <Resource><UID>2</UID><Name>Consultant</Name><Type>1</Type><Group>External</Group><StandardRate>1500</StandardRate><MaxUnits>0.5</MaxUnits></Resource>
  </Resources>
  <Assignments>
    <Assignment><TaskUID>1</TaskUID><ResourceUID>1</ResourceUID><Work>PT40H0M0S</Work></Assignment>
    <Assignment><TaskUID>1</TaskUID><ResourceUID>2</ResourceUID><Work>PT20H0M0S</Work></Assignment>
    <Assignment><TaskUID>2</TaskUID><ResourceUID>2</ResourceUID><Units>0.5</Units></Assignment>
  </Assignments>
</Project>`

// Import review (ADR 0037): people of an MS Project file are matched to
// users (by e-mail) or created as resources with the file's rate; their
// assignments become planned hours; constraints are kept.
func TestImportReviewMSProject(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "ERP", "name": "ERP", "currency": "TRY"}, nil)
	_, devID := admin.invitee(box, "d@acme.test", "member")
	pm, pmID := admin.invitee(box, "pm@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/ERP/members/"+pmID, map[string]any{"role": "pm"}, nil)

	// Dry run: Dev One matches the user by e-mail, the consultant matches nothing.
	var r importReview
	admin.must(http.StatusOK, "POST", "/api/v1/projects/ERP/import/msproject", map[string]any{"xml": mspdiPeople, "dry_run": true}, &r)
	dev, cons := r.person(t, "Dev One"), r.person(t, "Consultant")
	if dev.Action != "user" || !dev.Auto || dev.UserID == nil || *dev.UserID != devID || dev.Items != 1 || dev.Hours != 40 {
		t.Fatalf("dev: %+v", dev)
	}
	// 20 h on Workshops + 0.5 units x 2 days x 8 h on Spec.
	if cons.Action != "skip" || cons.Items != 2 || cons.Hours != 28 || cons.Rate == nil || *cons.Rate != 1500 || !r.CanCreateResources {
		t.Fatalf("consultant: %+v", cons)
	}

	// A project manager may import but not create resources.
	people := []map[string]any{{"name": "Consultant", "action": "create"}}
	if code := pm.do("POST", "/api/v1/projects/ERP/import/msproject", map[string]any{"xml": mspdiPeople, "dry_run": true, "people": people}, nil); code != http.StatusForbidden {
		t.Fatalf("pm creating resources: %d", code)
	}

	admin.must(http.StatusCreated, "POST", "/api/v1/projects/ERP/import/msproject", map[string]any{"xml": mspdiPeople, "people": people}, &r)
	if r.Items != 2 || r.Assigned != 1 || r.Assignments != 2 || r.ResourcesCreated != 1 || r.RatesCreated != 1 || r.MembersAdded != 1 {
		t.Fatalf("import: %+v", r)
	}
	cons = r.person(t, "Consultant")
	var res struct {
		Items []struct {
			ID                 string  `json:"id"`
			DisplayName        string  `json:"display_name"`
			Department         *string `json:"department"`
			DailyCapacityHours float64 `json:"daily_capacity_hours"`
		} `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/resources", nil, &res)
	found := false
	for _, x := range res.Items {
		if x.ID == *cons.ResourceID {
			found = x.DisplayName == "Consultant" && x.Department != nil && *x.Department == "External" && x.DailyCapacityHours == 4
		}
	}
	if !found {
		t.Fatalf("created resource: %+v", res)
	}
	var tree struct {
		Items []struct {
			Key            string  `json:"key"`
			AssigneeID     *string `json:"assignee_id"`
			ConstraintType string  `json:"constraint_type"`
		} `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/ERP/work-items", nil, &tree)
	if tree.Items[0].AssigneeID == nil || *tree.Items[0].AssigneeID != devID || tree.Items[1].ConstraintType != "must_finish_on" {
		t.Fatalf("items: %+v", tree.Items)
	}
	var as struct {
		Items []struct {
			ResourceID   string  `json:"resource_id"`
			PlannedHours float64 `json:"planned_hours"`
		} `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/work-items/"+tree.Items[0].Key+"/assignments", nil, &as)
	if len(as.Items) != 1 || as.Items[0].PlannedHours != 20 { // the user has no resource: owner only
		t.Fatalf("assignments: %+v", as)
	}
	var members struct {
		Items []struct {
			UserID string `json:"user_id"`
			Role   string `json:"role"`
		} `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/ERP/members", nil, &members)
	ok := false
	for _, m := range members.Items {
		ok = ok || m.UserID == devID && m.Role == "member"
	}
	if !ok {
		t.Fatalf("dev not added as member: %+v", members)
	}
}

const jiraSprints = "Summary,Issue key,Issue id,Issue Type,Status,Assignee,Original Estimate,Sprint,Sprint\n" +
	"Login,APP-1,1,Story,To Do,Ghost Person,7200,APP Sprint 2,APP Sprint 10\n" +
	"Logout,APP-2,2,Story,To Do,Ghost Person,3600,APP Sprint 2,\n" +
	"Typo,APP-3,3,Bug,Done,,,APP Sprint 2,\n" +
	"Epic,APP-4,4,Epic,To Do,,,,\n"

// Jira sprints become planned sprints in natural order, back to back; an
// unknown assignee can be created as a resource with the estimate planned.
func TestImportReviewJira(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "APP", "name": "App", "start_date": "2027-03-01"}, nil)

	var r importReview
	admin.must(http.StatusOK, "POST", "/api/v1/projects/APP/import/jira", map[string]any{"csv": jiraSprints, "dry_run": true}, &r)
	if len(r.Sprints) != 2 || r.SprintsCreated != 2 || r.Sprints[0].Name != "APP Sprint 10" || r.Sprints[1].StartDate != "2027-03-01" || r.Sprints[0].StartDate != "2027-03-15" || r.Sprints[0].EndDate != "2027-03-28" {
		t.Fatalf("sprints: %+v", r.Sprints)
	}
	if g := r.person(t, "Ghost Person"); g.Action != "skip" || g.Items != 2 || g.Hours != 3 {
		t.Fatalf("ghost: %+v", g)
	}

	people := []map[string]any{{"name": "Ghost Person", "action": "create"}}
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/APP/import/jira", map[string]any{"csv": jiraSprints, "people": people, "sprint_days": 7}, &r)
	if r.SprintsCreated != 2 || r.ResourcesCreated != 1 || r.Assignments != 2 || r.Assigned != 0 {
		t.Fatalf("import: %+v", r)
	}
	var backlog struct {
		Sprints []struct {
			Name      string `json:"name"`
			StartDate string `json:"start_date"`
			Entries   []struct {
				Key string `json:"key"`
			} `json:"entries"`
		} `json:"sprints"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/APP/backlog", nil, &backlog)
	got := []string{}
	for _, s := range backlog.Sprints {
		keys := []string{}
		for _, x := range s.Entries {
			keys = append(keys, x.Key)
		}
		got = append(got, s.Name+" "+s.StartDate+" "+strings.Join(keys, ","))
	}
	// APP-1's last sprint is Sprint 10; APP-2 and the bug stay in Sprint 2.
	if strings.Join(got, "|") != "APP Sprint 2 2027-03-01 APP-2,APP-3|APP Sprint 10 2027-03-08 APP-1" {
		t.Fatalf("backlog sprints: %v", got)
	}

	// A second import reuses the sprints by name.
	admin.must(http.StatusOK, "POST", "/api/v1/projects/APP/import/jira", map[string]any{"csv": jiraSprints, "dry_run": true}, &r)
	if r.SprintsCreated != 0 || r.person(t, "Ghost Person").Action != "resource" {
		t.Fatalf("reimport: %+v", r)
	}
}
