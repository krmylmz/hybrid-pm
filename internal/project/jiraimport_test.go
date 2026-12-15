package project

import (
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/jira"
)

func TestJiraOrder(t *testing.T) {
	issues := []jira.Issue{
		{Key: "A-3", ID: "3", Parent: "2"}, // child listed before its parent
		{Key: "A-2", ID: "2", EpicLink: "A-1"},
		{Key: "A-1", ID: "1"},
		{Key: "A-4", Parent: "A-5"}, // cycle
		{Key: "A-5", Parent: "A-4"},
		{Key: "A-6", EpicLink: "X-1"}, // missing
	}
	order, parentOf, warns := jiraOrder(issues)
	keys := ""
	for _, i := range order {
		keys += issues[i].Key + " "
	}
	if keys != "A-1 A-2 A-3 A-6 A-4 A-5 " {
		t.Fatalf("order %q", keys)
	}
	if parentOf[0] != 1 || parentOf[1] != 2 || len(warns) != 2 {
		t.Fatalf("parents %v warnings %v", parentOf, warns)
	}
	if _, ok := parentOf[3]; ok {
		t.Fatalf("cycle kept: %v", parentOf)
	}
}

func TestJiraStatus(t *testing.T) {
	cols := defaultColumns
	for _, c := range []struct{ status, cat, want string }{
		{"In Review", "", "in_progress"}, {"İncelemede", "", "review"}, {"Review", "", "review"},
		{"Closed", "", "done"}, {"Waiting", "Done", "done"}, {"Waiting", "", ""}, {"Open", "", "todo"},
	} {
		if got := jiraStatus(jira.Issue{Status: c.status, StatusCat: c.cat}, cols); got != c.want {
			t.Errorf("%s/%s: %q, want %q", c.status, c.cat, got, c.want)
		}
	}
}
