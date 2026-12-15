package project

import (
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

func TestBurnDays(t *testing.T) {
	cal := schedule.StandardCalendar()
	mon, _ := schedule.ParseDay("2027-01-04")
	fri := mon + 4
	// 10 points over Mon..Fri: 2 per working day.
	rows := []dayRow{
		{day: mon, scope: 10, done: 0, remHours: 40},
		{day: mon + 2, scope: 12, done: 5, remHours: 20}, // Wednesday: 2 points added
	}
	days := burnDays(cal, mon, fri, mon+3, 10, 40, rows)
	if len(days) != 5 || days[0].IdealPoints != 8 || days[4].IdealPoints != 0 || days[1].IdealHours != 24 {
		t.Fatalf("ideal: %+v", days)
	}
	if *days[0].RemainingPoints != 10 || *days[1].RemainingPoints != 10 || *days[2].RemainingPoints != 7 || *days[3].ScopePoints != 12 {
		t.Fatalf("carried forward: %+v", days)
	}
	if days[4].RemainingPoints != nil {
		t.Fatal("a day after the last one has no recorded value")
	}
	// Before the first snapshot nothing is known.
	days = burnDays(cal, mon, fri, fri, 10, 40, rows[1:])
	if days[0].RemainingPoints != nil || *days[2].RemainingHours != 20 {
		t.Fatalf("before first snapshot: %+v", days)
	}
}
