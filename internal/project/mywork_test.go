package project

import "testing"

func TestDueBucket(t *testing.T) {
	s := func(v string) *string { return &v }
	for _, c := range []struct {
		due  *string
		want string
	}{{nil, "none"}, {s("2027-01-05"), "overdue"}, {s("2027-01-06"), "today"}, {s("2027-01-10"), "this_week"}, {s("2027-01-11"), "later"}} {
		if got := dueBucket(c.due, "2027-01-06", "2027-01-10"); got != c.want {
			t.Errorf("%v: got %s, want %s", c.due, got, c.want)
		}
	}
	items := []MyWorkItem{
		{Key: "A-2", DueBucket: "none", Priority: 1},
		{Key: "A-10", DueBucket: "today", Due: s("2027-01-06"), Priority: 3},
		{Key: "A-9", DueBucket: "today", Due: s("2027-01-06"), Priority: 3},
		{Key: "A-1", DueBucket: "overdue", Due: s("2027-01-01"), Priority: 5},
	}
	sortMyWork(items)
	if items[0].Key != "A-1" || items[1].Key != "A-9" || items[2].Key != "A-10" || items[3].Key != "A-2" {
		t.Fatalf("order: %+v", items)
	}
}
