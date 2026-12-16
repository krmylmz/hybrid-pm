package project

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

func ip(i int) *int       { return &i }
func sp(s string) *string { return &s }

// Phase HPM-1 {A HPM-2 (3d), B HPM-3 (2d)}, milestone HPM-4, C HPM-5 (no
// duration), D HPM-6 (2d, SNET Mon 11 Jan, deadline 11 Jan).
func sampleItems() []WorkItem {
	return []WorkItem{
		{ID: "p", Key: "HPM-1", WBS: "1", Type: "phase", Title: "Phase"},
		{ID: "a", Key: "HPM-2", WBS: "1.1", Type: "task", ParentID: sp("p"), DurationDays: ip(3), ConstraintType: "asap"},
		{ID: "b", Key: "HPM-3", WBS: "1.2", Type: "task", ParentID: sp("p"), DurationDays: ip(2), ConstraintType: "asap"},
		{ID: "m", Key: "HPM-4", WBS: "2", Type: "milestone", ConstraintType: "asap"},
		{ID: "c", Key: "HPM-5", WBS: "3", Type: "task", ConstraintType: "asap"},
		{ID: "d", Key: "HPM-6", WBS: "4", Type: "task", DurationDays: ip(2),
			ConstraintType: "start_no_earlier_than", ConstraintDate: sp("2027-01-11"), Deadline: sp("2027-01-11")},
	}
}

func TestComputeSchedule(t *testing.T) {
	deps := []Dependency{
		{PredecessorID: "a", SuccessorID: "b", Type: "FS"},
		{PredecessorID: "p", SuccessorID: "m", Type: "FS"}, // from a summary: from all its leaves
		{PredecessorID: "b", SuccessorID: "c", Type: "SS", LagDays: 1},
	}
	start, _ := schedule.ParseDay("2027-01-04") // Monday
	res, err := computeSchedule(Project{Key: "HPM", FinishDate: sp("2027-01-08")}, start, schedule.StandardCalendar(), sampleItems(), deps)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]ScheduledItem{}
	for _, it := range res.Items {
		got[it.Key] = it
	}
	want := map[string][2]string{
		"HPM-1": {"2027-01-04", "2027-01-08"}, // rolls up A and B
		"HPM-2": {"2027-01-04", "2027-01-06"},
		"HPM-3": {"2027-01-07", "2027-01-08"},
		"HPM-4": {"2027-01-08", "2027-01-08"}, // milestone at the end of B's last day
		"HPM-5": {"2027-01-08", "2027-01-08"}, // SS+1 from B, 1 day assumed
		"HPM-6": {"2027-01-11", "2027-01-12"}, // start no earlier than Monday 11th
	}
	for k, w := range want {
		if g := got[k]; g.StartDate != w[0] || g.FinishDate != w[1] {
			t.Errorf("%s: %s..%s, want %s..%s", k, g.StartDate, g.FinishDate, w[0], w[1])
		}
	}
	if res.FinishDate != "2027-01-12" {
		t.Errorf("project finish %s", res.FinishDate)
	}
	if !got["HPM-1"].Summary || got["HPM-1"].Duration != 5 || got["HPM-2"].Summary {
		t.Errorf("summary: %+v", got["HPM-1"])
	}
	if !got["HPM-5"].DurationEstimated || got["HPM-2"].DurationEstimated {
		t.Error("duration_estimated flags")
	}
	// D drives the finish; A, B, M have 2 days of float.
	if !got["HPM-6"].Critical || got["HPM-2"].Critical || got["HPM-2"].TotalFloat != 2 {
		t.Errorf("float: D %+v, A %+v", got["HPM-6"], got["HPM-2"])
	}
	if len(got["HPM-6"].Warnings) != 1 || !strings.Contains(got["HPM-6"].Warnings[0], "deadline") {
		t.Errorf("deadline warning: %v", got["HPM-6"].Warnings)
	}
	if len(res.Warning) != 1 {
		t.Errorf("project finish warning: %v", res.Warning)
	}
}

func TestComputeScheduleConstraintsAndCycles(t *testing.T) {
	items := sampleItems()
	// SNET on the phase applies to its leaves; MSO on the milestone is
	// pushed by the network and flagged.
	items[0].ConstraintType, items[0].ConstraintDate = "start_no_earlier_than", sp("2027-01-06")
	items[3].ConstraintType, items[3].ConstraintDate = "must_start_on", sp("2027-01-05")
	deps := []Dependency{{PredecessorID: "p", SuccessorID: "m", Type: "FS"}}
	start, _ := schedule.ParseDay("2027-01-04")
	res, err := computeSchedule(Project{Key: "HPM"}, start, schedule.StandardCalendar(), items, deps)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.Items {
		switch it.Key {
		case "HPM-2", "HPM-3":
			if it.StartDate != "2027-01-06" {
				t.Errorf("%s inherits phase SNET: %s", it.Key, it.StartDate)
			}
		case "HPM-4":
			if it.StartDate != "2027-01-08" || len(it.Warnings) != 1 {
				t.Errorf("MSO milestone: %+v", it)
			}
		}
	}

	deps = append(deps, Dependency{PredecessorID: "m", SuccessorID: "a", Type: "FS"})
	_, err = computeSchedule(Project{Key: "HPM"}, start, schedule.StandardCalendar(), items, deps)
	if err == nil || !strings.Contains(err.Error(), "HPM-2") || !strings.Contains(err.Error(), "HPM-4") {
		t.Fatalf("cycle through a summary: %v", err)
	}
}

func TestComputeScheduleMoreConstraints(t *testing.T) {
	start, _ := schedule.ParseDay("2027-01-04") // Monday
	items := []WorkItem{
		{ID: "a", Key: "HPM-1", WBS: "1", Type: "task", DurationDays: ip(5), ConstraintType: "asap"},
		// Finish no earlier than Wed 6th: 2 days -> Tue..Wed.
		{ID: "f", Key: "HPM-2", WBS: "2", Type: "task", DurationDays: ip(2), ConstraintType: "finish_no_earlier_than", ConstraintDate: sp("2027-01-06")},
		// Must finish on Thu 7th after A (ends Fri 8th): missed, negative float.
		{ID: "m", Key: "HPM-3", WBS: "3", Type: "task", DurationDays: ip(1), ConstraintType: "must_finish_on", ConstraintDate: sp("2027-01-07")},
		// As late as possible: slides to the project's last day.
		{ID: "l", Key: "HPM-4", WBS: "4", Type: "task", DurationDays: ip(1), ConstraintType: "alap"},
		// Start no later than Mon 4th with no links: met.
		{ID: "s", Key: "HPM-5", WBS: "5", Type: "task", DurationDays: ip(1), ConstraintType: "start_no_later_than", ConstraintDate: sp("2027-01-04")},
	}
	deps := []Dependency{{PredecessorID: "a", SuccessorID: "m", Type: "FF"}}
	res, err := computeSchedule(Project{Key: "HPM"}, start, schedule.StandardCalendar(), items, deps)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]ScheduledItem{}
	for _, it := range res.Items {
		got[it.Key] = it
	}
	check := func(k, s, f string, warn int) {
		t.Helper()
		if g := got[k]; g.StartDate != s || g.FinishDate != f || len(g.Warnings) != warn {
			t.Errorf("%s: %s..%s %v, want %s..%s with %d warnings", k, g.StartDate, g.FinishDate, g.Warnings, s, f, warn)
		}
	}
	check("HPM-2", "2027-01-05", "2027-01-06", 0)
	check("HPM-3", "2027-01-08", "2027-01-08", 1)
	check("HPM-4", "2027-01-08", "2027-01-08", 0)
	check("HPM-5", "2027-01-04", "2027-01-04", 0)
	if got["HPM-3"].TotalFloat != -1 || !got["HPM-1"].Critical {
		t.Errorf("must finish on float: %+v", got["HPM-3"])
	}
}

// 50 phases x 100 tasks, chained inside each phase plus phase-to-phase
// links: about 5k items and 10k leaf links after summary expansion.
func BenchmarkComputeSchedule5k(b *testing.B) {
	var items []WorkItem
	var deps []Dependency
	for ph := range 50 {
		pid := "p" + itoa(ph)
		items = append(items, WorkItem{ID: pid, Key: pid, Type: "phase", ConstraintType: "asap"})
		for t := range 100 {
			id := pid + "t" + itoa(t)
			items = append(items, WorkItem{ID: id, Key: id, Type: "task", ParentID: sp(pid), DurationDays: ip(1 + t%5), ConstraintType: "asap"})
			if t > 0 {
				deps = append(deps, Dependency{PredecessorID: pid + "t" + itoa(t-1), SuccessorID: id, Type: "FS"})
			}
			if t > 1 {
				deps = append(deps, Dependency{PredecessorID: pid + "t" + itoa(t-2), SuccessorID: id, Type: "SS", LagDays: 1})
			}
		}
		if ph > 0 {
			deps = append(deps, Dependency{PredecessorID: "p" + itoa(ph-1) + "t99", SuccessorID: pid + "t0", Type: "FS"})
		}
	}
	start, _ := schedule.ParseDay("2027-01-04")
	cal := schedule.StandardCalendar()
	b.ResetTimer()
	for b.Loop() {
		if _, err := computeSchedule(Project{Key: "B"}, start, cal, items, deps); err != nil {
			b.Fatal(err)
		}
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestCalendarInfo(t *testing.T) {
	cal := schedule.StandardCalendar()
	cal.AddHoliday(schedule.DayOf(2027, time.January, 1))
	cal.Exceptions[schedule.DayOf(2027, time.January, 9)] = true // working Saturday
	ci := calendarInfo(cal)
	if !slices.Equal(ci.NonWorkingWeekdays, []int{6, 7}) {
		t.Fatalf("weekdays = %v", ci.NonWorkingWeekdays)
	}
	if w, ok := ci.Exceptions["2027-01-01"]; !ok || w {
		t.Fatalf("holiday missing: %v", ci.Exceptions)
	}
	if !ci.Exceptions["2027-01-09"] {
		t.Fatalf("working Saturday missing: %v", ci.Exceptions)
	}
}
