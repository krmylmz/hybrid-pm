package project

import (
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

func TestTeamRow(t *testing.T) {
	cal := schedule.StandardCalendar()
	mon := schedule.DayOf(2027, 1, 4)
	cal.AddHoliday(mon + 2) // Wednesday
	d := func(v schedule.Day) *schedule.Day { return &v }
	half := 4.0
	leaves := []teamLeave{
		{capLeave{start: mon + 7, end: mon + 8}, "annual"},              // Mon, Tue of week 2
		{capLeave{start: mon + 9, end: mon + 9, hours: &half}, "other"}, // Wed, half a day
	}
	work := []teamWork{
		// Mon, Tue, Thu, Fri of week 1, 5 h a day.
		{capAssignment{projectKey: "A", start: d(mon), finish: d(mon + 4), hours: 20, cal: cal}, "A-1", "One"},
		// Thu, Fri of week 1 too, without hours.
		{capAssignment{projectKey: "B", start: d(mon + 3), finish: d(mon + 4), cal: cal}, "B-1", "Two"},
		// Planned over the leave: Tue, Wed of week 2.
		{capAssignment{projectKey: "A", start: d(mon + 8), finish: d(mon + 9), hours: 8, cal: cal}, "A-2", "Three"},
	}
	row := teamRow(mon, mon+13, cal, nil, map[schedule.Day]string{mon + 2: "Holiday"}, 8, leaves, nil, work, true)

	// Busy Mon, Tue, Thu, Fri, Wed(2); leave Mon(2), Tue(2); free Thu(2), Fri(2).
	if row.BusyDays != 5 || row.LeaveDays != 2 || row.FreeDays != 2 {
		t.Fatalf("days: busy %d leave %d free %d", row.BusyDays, row.LeaveDays, row.FreeDays)
	}
	type bar struct{ key, from, to string }
	var bars []bar
	for _, b := range row.Bars {
		bars = append(bars, bar{b.ProjectKey, b.From, b.To})
	}
	want := []bar{{"A", "2027-01-04", "2027-01-05"}, {"A", "2027-01-07", "2027-01-08"}, {"B", "2027-01-07", "2027-01-08"}, {"A", "2027-01-13", "2027-01-13"}}
	if len(bars) != len(want) {
		t.Fatalf("bars: %+v", bars)
	}
	for i := range want {
		if bars[i] != want[i] {
			t.Errorf("bar %d: %+v, want %+v", i, bars[i], want[i])
		}
	}
	if *row.Bars[0].Hours != 5 || row.Bars[2].Hours != nil || row.Bars[0].Items[0].Key != "A-1" {
		t.Errorf("hours / items: %+v", row.Bars)
	}
	// holiday, weekend, leave Mon (nothing planned), leave Tue (planned), half day, weekend.
	kinds := ""
	for _, a := range row.Absences {
		kinds += a.Kind + "@" + a.From[8:] + " "
	}
	if kinds != "holiday@06 off@09 leave@11 leave@12 leave@13 off@16 " {
		t.Errorf("absences: %s", kinds)
	}
	if a := row.Absences; a[0].Note != "Holiday" || a[2].Planned || !a[3].Planned || a[4].Hours == nil || *a[4].LeaveKind != "other" {
		t.Errorf("absences: %+v", a)
	}
}

// A trip covers weekends, keeps the work, is no free day, and yields to leave.
func TestTeamRowTrip(t *testing.T) {
	cal := schedule.StandardCalendar()
	mon := schedule.DayOf(2027, 1, 4)
	d := func(v schedule.Day) *schedule.Day { return &v }
	leaves := []teamLeave{{capLeave{start: mon + 7, end: mon + 7}, "annual"}}
	work := []teamWork{{capAssignment{projectKey: "A", start: d(mon + 3), finish: d(mon + 3), hours: 8, cal: cal}, "A-1", "One"}}
	row := teamRow(mon, mon+7, cal, nil, nil, 8, leaves, []teamTrip{{mon + 2, mon + 8, "Seul"}}, work, true)
	if row.FreeDays != 2 || row.BusyDays != 3 || row.LeaveDays != 1 || len(row.Bars) != 1 {
		t.Errorf("row: %+v", row)
	}
	if a := row.Absences; len(a) != 2 || a[0].Kind != "trip" || a[0].Note != "Seul" || a[0].From != "2027-01-06" || a[0].To != "2027-01-10" || a[0].Planned || a[1].Kind != "leave" {
		t.Errorf("absences: %+v", row.Absences)
	}
}
