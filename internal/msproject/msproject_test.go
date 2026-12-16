package msproject

import (
	"strings"
	"testing"
)

const sample = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Project xmlns="http://schemas.microsoft.com/project">
  <SaveVersion>14</SaveVersion>
  <Name>ERP.xml</Name>
  <Title>ERP rollout</Title>
  <StartDate>2027-01-04T08:00:00</StartDate>
  <MinutesPerDay>480</MinutesPerDay><CurrencyCode>eur</CurrencyCode>
  <Tasks>
    <Task><UID>0</UID><ID>0</ID><Name>ERP rollout</Name><OutlineLevel>0</OutlineLevel><Summary>1</Summary></Task>
    <Task><UID>1</UID><ID>1</ID><Name>Analysis</Name><OutlineLevel>1</OutlineLevel><Summary>1</Summary>
      <Start>2027-01-04T08:00:00</Start><Finish>2027-01-15T17:00:00</Finish><Duration>PT80H0M0S</Duration></Task>
    <Task><UID>2</UID><ID>2</ID><Name>Workshops</Name><OutlineLevel>2</OutlineLevel>
      <Start>2027-01-04T08:00:00</Start><Finish>2027-01-08T17:00:00</Finish><Duration>PT40H0M0S</Duration>
      <Work>PT60H0M0S</Work><PercentComplete>50</PercentComplete><Notes>With key users</Notes>
      <ConstraintType>4</ConstraintType><ConstraintDate>2027-01-04T08:00:00</ConstraintDate></Task>
    <Task><UID>3</UID><ID>3</ID><Name>Spec</Name><OutlineLevel>2</OutlineLevel><Duration>PT36H0M0S</Duration>
      <ConstraintType>6</ConstraintType><ConstraintDate>2027-01-15T17:00:00</ConstraintDate><Deadline>2027-01-20T17:00:00</Deadline>
      <PredecessorLink><PredecessorUID>2</PredecessorUID><Type>1</Type><LinkLag>9600</LinkLag><LagFormat>7</LagFormat></PredecessorLink></Task>
    <Task><UID>4</UID><ID>4</ID><Name>Sign-off</Name><OutlineLevel>1</OutlineLevel><Milestone>1</Milestone><Duration>PT0H0M0S</Duration>
      <ConstraintType>3</ConstraintType>
      <PredecessorLink><PredecessorUID>1</PredecessorUID><Type>3</Type></PredecessorLink></Task>
    <Task><UID>5</UID><ID>5</ID><IsNull>1</IsNull></Task>
  </Tasks>
  <Resources>
    <Resource><UID>0</UID><ID>0</ID><Name>Unassigned</Name></Resource>
    <Resource><UID>1</UID><ID>1</ID><Name>Ayşe Demir</Name><Type>1</Type><EmailAddress>ayse@example.com</EmailAddress>
      <Group>Analysts</Group><StandardRate>50</StandardRate><MaxUnits>0.50</MaxUnits></Resource>
    <Resource><UID>2</UID><ID>2</ID><Name>Concrete</Name><Type>0</Type></Resource>
  </Resources>
  <Assignments>
    <Assignment><UID>1</UID><TaskUID>2</TaskUID><ResourceUID>1</ResourceUID><Work>PT20H0M0S</Work><Units>0.5</Units></Assignment>
    <Assignment><UID>2</UID><TaskUID>3</TaskUID><ResourceUID>0</ResourceUID></Assignment>
    <Assignment><UID>3</UID><TaskUID>3</TaskUID><ResourceUID>2</ResourceUID></Assignment>
    <Assignment><UID>4</UID><TaskUID>5</TaskUID><ResourceUID>1</ResourceUID></Assignment>
  </Assignments>
</Project>`

func TestParse(t *testing.T) {
	f, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "ERP rollout" || f.Start != "2027-01-04" || len(f.Tasks) != 4 {
		t.Fatalf("file: %+v", f)
	}
	ws, spec, ms := f.Tasks[1], f.Tasks[2], f.Tasks[3]
	if !f.Tasks[0].Summary || ws.OutlineLevel != 2 || ws.DurationDays != 5 || ws.WorkHours != 60 || ws.PercentComplete != 50 ||
		ws.ConstraintType != "start_no_earlier_than" || ws.ConstraintDate != "2027-01-04" || ws.Notes != "With key users" {
		t.Fatalf("workshops: %+v", ws)
	}
	// 36 h = 4.5 days -> 5; finish no earlier than kept; lag 9600 tenths of a minute = 2 days.
	if spec.DurationDays != 5 || spec.ConstraintType != "finish_no_earlier_than" || spec.ConstraintDate != "2027-01-15" || spec.Deadline != "2027-01-20" ||
		len(spec.Links) != 1 || spec.Links[0] != (Link{Pred: 2, Type: "FS", LagDays: 2}) {
		t.Fatalf("spec: %+v", spec)
	}
	// Must finish on without a date -> ASAP + warning.
	if !ms.Milestone || ms.DurationDays != 0 || ms.Links[0].Type != "SS" || ms.ConstraintType != "asap" {
		t.Fatalf("milestone: %+v", ms)
	}
	if len(f.Notes) != 2 || f.Notes[0].Code != "constraint_no_date" || !strings.Contains(f.Notes[0].Message, "must_finish_on has no date") ||
		f.Notes[1].Code != "resource_not_work" || f.Notes[1].Item != "Concrete" {
		t.Fatalf("notes: %+v", f.Notes)
	}
	if f.Currency != "EUR" || len(f.Resources) != 1 || f.Resources[0] != (Resource{UID: 1, Name: "Ayşe Demir", Email: "ayse@example.com", Group: "Analysts", StandardRate: 50, MaxUnits: 0.5}) {
		t.Fatalf("resources: %+v", f.Resources)
	}
	// The unassigned placeholder (resource UID 0), material resource and null task are dropped.
	if len(f.Assignments) != 1 || f.Assignments[0] != (Assignment{TaskUID: 2, ResourceUID: 1, WorkHours: 20, Units: 0.5}) {
		t.Fatalf("assignments: %+v", f.Assignments)
	}
}

func TestParseRejects(t *testing.T) {
	for _, in := range []string{"", "<Project/>", "<html><body>x</body></html>", "{\"a\":1}",
		`<Project xmlns="http://schemas.microsoft.com/project"><Tasks><Task>`} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	f, _ := Parse([]byte(sample))
	out, err := Write(f.Name, f.Start, f.Tasks)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "<OutlineNumber>1.2</OutlineNumber>") {
		t.Fatalf("outline numbers missing:\n%s", out)
	}
	g, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Tasks) != len(f.Tasks) {
		t.Fatalf("tasks: %d != %d", len(g.Tasks), len(f.Tasks))
	}
	for i := range f.Tasks {
		a, b := f.Tasks[i], g.Tasks[i]
		if a.Name != b.Name || a.OutlineLevel != b.OutlineLevel || a.DurationDays != b.DurationDays || a.Milestone != b.Milestone ||
			a.ConstraintType != b.ConstraintType || a.Deadline != b.Deadline || len(a.Links) != len(b.Links) || a.WorkHours != b.WorkHours {
			t.Fatalf("task %d: %+v != %+v", i, a, b)
		}
		for k := range a.Links {
			if a.Links[k] != b.Links[k] {
				t.Fatalf("link: %+v != %+v", a.Links[k], b.Links[k])
			}
		}
	}
}
