package schedule

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// 2027-01-04 is a Monday.
var mon = DayOf(2027, time.January, 4)

func run(t *testing.T, in Input) map[string]Result {
	t.Helper()
	if in.ProjectStart == 0 {
		in.ProjectStart = mon
	}
	r, err := Run(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func want(t *testing.T, r map[string]Result, id, es, ef string, float int) {
	t.Helper()
	got := r[id]
	if got.EarlyStart.String() != es || got.EarlyFinish.String() != ef || got.TotalFloat != float {
		t.Errorf("%s: got %s..%s float %d, want %s..%s float %d",
			id, got.EarlyStart, got.EarlyFinish, got.TotalFloat, es, ef, float)
	}
}

func TestChainFS(t *testing.T) {
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 3}, {ID: "B", Duration: 2}},
		Deps:  []Dep{{Pred: "A", Succ: "B", Type: FS}},
	})
	want(t, r, "A", "2027-01-04", "2027-01-06", 0)
	want(t, r, "B", "2027-01-07", "2027-01-08", 0)
	if !r["A"].Critical || !r["B"].Critical {
		t.Error("chain should be critical")
	}
}

func TestSkipsWeekend(t *testing.T) {
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 5}, {ID: "B", Duration: 2}},
		Deps:  []Dep{{Pred: "A", Succ: "B"}}, // empty type defaults to FS
	})
	want(t, r, "A", "2027-01-04", "2027-01-08", 0)
	want(t, r, "B", "2027-01-11", "2027-01-12", 0)
}

func TestSkipsHoliday(t *testing.T) {
	cal := StandardCalendar()
	cal.AddHoliday(mon + 1) // Tuesday off
	r := run(t, Input{Calendar: cal, Tasks: []Task{{ID: "A", Duration: 3}}})
	want(t, r, "A", "2027-01-04", "2027-01-07", 0)
}

func TestProjectStartOnWeekendMovesToMonday(t *testing.T) {
	r := run(t, Input{ProjectStart: mon - 2, Tasks: []Task{{ID: "A", Duration: 1}}})
	want(t, r, "A", "2027-01-04", "2027-01-04", 0)
}

func TestParallelPathFloat(t *testing.T) {
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 5}, {ID: "B", Duration: 2}, {ID: "C", Duration: 1}},
		Deps:  []Dep{{Pred: "A", Succ: "C"}, {Pred: "B", Succ: "C"}},
	})
	want(t, r, "A", "2027-01-04", "2027-01-08", 0)
	want(t, r, "B", "2027-01-04", "2027-01-05", 3)
	want(t, r, "C", "2027-01-11", "2027-01-11", 0)
	if r["B"].Critical {
		t.Error("B has float, must not be critical")
	}
}

func TestSSWithLag(t *testing.T) {
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 5}, {ID: "B", Duration: 3}},
		Deps:  []Dep{{Pred: "A", Succ: "B", Type: SS, Lag: 2}},
	})
	want(t, r, "B", "2027-01-06", "2027-01-08", 0)
}

func TestFF(t *testing.T) {
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 5}, {ID: "B", Duration: 2}},
		Deps:  []Dep{{Pred: "A", Succ: "B", Type: FF}},
	})
	want(t, r, "B", "2027-01-07", "2027-01-08", 0)
}

func TestSF(t *testing.T) {
	// B must finish by the time A starts; A is pushed by a constraint.
	nb := mon + 7 // next Monday
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 1, NotBefore: &nb}, {ID: "B", Duration: 2}},
		Deps:  []Dep{{Pred: "A", Succ: "B", Type: SF}},
	})
	// B can finish no earlier than the working day before A starts (Friday).
	// SF only bounds B from below, so B may slip one day to Monday: float 1.
	want(t, r, "B", "2027-01-07", "2027-01-08", 1)
	want(t, r, "A", "2027-01-11", "2027-01-11", 0)
}

func TestNegativeLagIsLead(t *testing.T) {
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 5}, {ID: "B", Duration: 2}},
		Deps:  []Dep{{Pred: "A", Succ: "B", Type: FS, Lag: -2}},
	})
	want(t, r, "B", "2027-01-07", "2027-01-08", 0)
}

func TestMilestone(t *testing.T) {
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 3}, {ID: "M", Duration: 0}, {ID: "B", Duration: 1}},
		Deps:  []Dep{{Pred: "A", Succ: "M"}, {Pred: "M", Succ: "B"}},
	})
	want(t, r, "M", "2027-01-06", "2027-01-06", 0) // same day A finishes
	want(t, r, "B", "2027-01-07", "2027-01-07", 0) // next working day
}

func TestNotBeforeConstraint(t *testing.T) {
	nb := mon + 2 // Wednesday
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 2, NotBefore: &nb}, {ID: "B", Duration: 5}},
	})
	want(t, r, "A", "2027-01-06", "2027-01-07", 1)
	want(t, r, "B", "2027-01-04", "2027-01-08", 0)
}

func TestCycleDetected(t *testing.T) {
	_, err := Run(Input{
		ProjectStart: mon,
		Tasks:        []Task{{ID: "A", Duration: 1}, {ID: "B", Duration: 1}, {ID: "C", Duration: 1}},
		Deps:         []Dep{{Pred: "A", Succ: "B"}, {Pred: "B", Succ: "C"}, {Pred: "C", Succ: "B"}},
	})
	var ce *CycleError
	if !errors.As(err, &ce) {
		t.Fatalf("want CycleError, got %v", err)
	}
	if len(ce.IDs) != 2 {
		t.Fatalf("cycle ids = %v", ce.IDs)
	}
}

func TestRejectsBadInput(t *testing.T) {
	cases := []Input{
		{Tasks: []Task{{ID: "A"}, {ID: "A"}}},
		{Tasks: []Task{{ID: "A", Duration: -1}}},
		{Tasks: []Task{{ID: "A"}}, Deps: []Dep{{Pred: "A", Succ: "X"}}},
		{Tasks: []Task{{ID: "A"}, {ID: "B"}}, Deps: []Dep{{Pred: "A", Succ: "B", Type: "XX"}}},
	}
	for i, in := range cases {
		in.ProjectStart = mon
		if _, err := Run(in); err == nil {
			t.Errorf("case %d: want error", i)
		}
	}
}

// The requirements target is < 200 ms for 5,000 tasks / 10,000 dependencies.
func BenchmarkRun5000(b *testing.B) {
	in := Input{ProjectStart: mon}
	for i := range 5000 {
		in.Tasks = append(in.Tasks, Task{ID: fmt.Sprint(i), Duration: 1 + i%7})
		if i > 0 {
			in.Deps = append(in.Deps, Dep{Pred: fmt.Sprint(i - 1), Succ: fmt.Sprint(i)})
		}
		if i > 50 {
			in.Deps = append(in.Deps, Dep{Pred: fmt.Sprint(i - 50), Succ: fmt.Sprint(i), Type: SS, Lag: 2})
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Run(in); err != nil {
			b.Fatal(err)
		}
	}
}

func TestFinishNoEarlierThan(t *testing.T) {
	fri := mon + 4
	r := run(t, Input{Tasks: []Task{{ID: "A", Duration: 2, FinishNotBefore: &fri}}})
	want(t, r, "A", "2027-01-07", "2027-01-08", 0)
}

func TestNotAfterGivesNegativeFloat(t *testing.T) {
	tue := mon + 1
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 3}, {ID: "B", Duration: 2, FinishNotAfter: &tue}, {ID: "C", Duration: 1, StartNotAfter: &tue}},
		Deps:  []Dep{{Pred: "A", Succ: "B"}, {Pred: "A", Succ: "C"}},
	})
	// B finishes Fri 8th but must finish by Tue 5th: 3 days late.
	want(t, r, "B", "2027-01-07", "2027-01-08", -3)
	want(t, r, "C", "2027-01-07", "2027-01-07", -2)
	if !r["A"].Critical || r["A"].TotalFloat != -3 {
		t.Errorf("A float %d, want -3 (driven by B)", r["A"].TotalFloat)
	}
}

func TestALAP(t *testing.T) {
	// A (5 days) and B (1 day, ALAP) both precede C; B moves to day 5.
	r := run(t, Input{
		Tasks: []Task{{ID: "A", Duration: 5}, {ID: "B", Duration: 1, ALAP: true}, {ID: "C", Duration: 1}, {ID: "D", Duration: 1, ALAP: true}},
		Deps:  []Dep{{Pred: "A", Succ: "C"}, {Pred: "B", Succ: "C"}, {Pred: "B", Succ: "D"}},
	})
	want(t, r, "B", "2027-01-08", "2027-01-08", 0)
	want(t, r, "C", "2027-01-11", "2027-01-11", 0)
	// D has no successors: it ends with the project.
	want(t, r, "D", "2027-01-11", "2027-01-11", 0)
}
