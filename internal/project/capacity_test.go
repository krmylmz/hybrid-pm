package project

import (
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

func TestCapacityRow(t *testing.T) {
	cal := schedule.StandardCalendar()
	mon := schedule.DayOf(2027, 1, 4)
	cal.AddHoliday(mon + 2) // Wednesday off
	half := 4.0
	dayHours := map[schedule.Day]float64{mon + 3: 6} // short Thursday
	leaves := []capLeave{{start: mon + 7, end: mon + 8}, {start: mon + 9, end: mon + 9, hours: &half}}
	d := func(v schedule.Day) *schedule.Day { return &v }
	as := []capAssignment{
		// 40 h over week 1's working days (Mon, Tue, Thu, Fri) = 10 h each.
		{projectKey: "A", start: d(mon), finish: d(mon + 4), hours: 40, cal: cal},
		// 10 h over week 2 Monday to Friday = 2 h a day.
		{projectKey: "B", start: d(mon + 7), finish: d(mon + 11), hours: 10, cal: cal},
		{projectKey: "C", hours: 5, cal: cal}, // unscheduled
	}
	row := capacityRow(mon, 2, cal, dayHours, 8, leaves, as)
	w1, w2 := row.Weeks[0], row.Weeks[1]
	// Week 1: Mon 8 + Tue 8 + Thu 6 + Fri 8 = 30.
	if w1.Capacity != 30 || w1.Load != 40 || *w1.Percent != 133.3 || w1.Leave != 0 {
		t.Fatalf("week 1: %+v", w1)
	}
	// Week 2: Mon, Tue on leave (16 off), Wed half (4 off) → 8*5-20 = 20.
	if w2.Capacity != 20 || w2.Leave != 20 || w2.Load != 10 {
		t.Fatalf("week 2: %+v (load %v)", w2, w2.Load)
	}
	if row.Overloaded != 1 || row.Unscheduled != 5 || len(row.Projects) != 2 || row.Projects[0].Total != 40 {
		t.Fatalf("row: %+v", row)
	}
}

func TestSpreadNoWorkingDays(t *testing.T) {
	cal := schedule.StandardCalendar()
	sat := schedule.DayOf(2027, 1, 9)
	got := spread(capAssignment{start: &sat, finish: &sat, hours: 3, cal: cal})
	if got[sat] != 3 || len(got) != 1 {
		t.Fatalf("spread: %v", got)
	}
}
