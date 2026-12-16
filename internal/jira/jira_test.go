package jira

import (
	"strings"
	"testing"
)

const sample = "\xef\xbb\xbfSummary,Issue key,Issue id,Issue Type,Status,Priority,Parent id,Custom field (Epic Link),Original Estimate,Custom field (Story Points),Due date,Sprint,Sprint,Outward issue link (Blocks),Outward issue link (Blocks)\n" +
	"Checkout,SHOP-1,10001,Epic,To Do,High,,,,,,,,,\n" +
	"\"Pay, by card\",SHOP-2,10002,Story,In Progress,Medium,,SHOP-1,28800,\"3,5\",15/Jan/27 12:00 AM,S1,S2,SHOP-3,SHOP-9\n" +
	"Wire API,SHOP-3,10003,Sub-task,Done,Low,10002,,7200,,2027-01-20,,,,\n" +
	",,,,,,,,,,,,,,\n"

func TestParse(t *testing.T) {
	f, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Issues) != 3 {
		t.Fatalf("issues: %d", len(f.Issues))
	}
	s := f.Issues[1]
	if s.Summary != "Pay, by card" || s.Key != "SHOP-2" || s.EpicLink != "SHOP-1" || s.DueDate != "2027-01-15" ||
		s.Estimate == nil || *s.Estimate != 8 || s.StoryPoints == nil || *s.StoryPoints != 3.5 ||
		strings.Join(s.Blocks, ",") != "SHOP-3,SHOP-9" || s.Sprint != "S2" {
		t.Fatalf("story: %+v", s)
	}
	if st := f.Issues[2]; st.Parent != "10002" || st.DueDate != "2027-01-20" || *st.Estimate != 2 {
		t.Fatalf("subtask: %+v", st)
	}
	if len(f.Ignored) != 0 || len(f.Notes) != 0 {
		t.Fatalf("ignored %v notes %v", f.Ignored, f.Notes)
	}
}

func TestParseRejects(t *testing.T) {
	for _, in := range []string{"", "a,b\n1,2\n", "<xml/>"} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%q: accepted", in)
		}
	}
	f, err := Parse([]byte("Summary,Issue key,Due date,Custom field (Story Points)\nX,A-1,someday,lots\n"))
	if err != nil || len(f.Notes) != 2 || f.Notes[0].Code != "due_date_invalid" || f.Issues[0].DueDate != "" || f.Issues[0].StoryPoints != nil {
		t.Fatalf("%v %+v", err, f)
	}
}

func TestParseDate(t *testing.T) {
	for in, want := range map[string]string{"2027-03-01": "2027-03-01", "01/Mar/27 9:30 AM": "2027-03-01",
		"1/Mar/27": "2027-03-01", "01.03.2027": "2027-03-01", "2027-03-01 10:00": "2027-03-01"} {
		if got, ok := ParseDate(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
}
