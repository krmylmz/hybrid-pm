package project

import (
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

func day(s string) schedule.Day {
	d, err := schedule.ParseDay(s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestPlannedShare(t *testing.T) {
	cal := schedule.StandardCalendar()
	// Mon 4 .. Fri 8 January 2027: 5 working days.
	s, f := day("2027-01-04"), day("2027-01-08")
	for d, want := range map[string]float64{"2027-01-03": 0, "2027-01-04": 0.2, "2027-01-06": 0.6, "2027-01-08": 1, "2027-01-20": 1} {
		if got := plannedShare(cal, s, f, day(d)); got != want {
			t.Errorf("%s: %v, want %v", d, got, want)
		}
	}
	// A milestone counts at its date.
	if plannedShare(cal, f, f, day("2027-01-07")) != 0 || plannedShare(cal, f, f, f) != 1 {
		t.Error("milestone")
	}
}

func TestComputeEV(t *testing.T) {
	cal := schedule.StandardCalendar()
	base := []evBase{
		{id: "a", wbs: "1", title: "A", start: day("2027-01-04"), finish: day("2027-01-08"), cost: 1000},
		{id: "b", wbs: "2", title: "B", start: day("2027-01-11"), finish: day("2027-01-15"), cost: 2000},
		{id: "gone", wbs: "3", title: "Gone", start: day("2027-01-04"), finish: day("2027-01-04"), cost: 0},
	}
	items := map[string]evProgress{
		"a":   {key: "HPM-1", wbs: "1", title: "A", percent: 1},
		"b":   {key: "HPM-2", wbs: "2", title: "B", percent: 0.2},
		"new": {key: "HPM-4", wbs: "3", title: "New", percent: 0.5},
	}
	acs := []acEntry{
		{itemID: "a", day: day("2027-01-05"), amount: 600},
		{itemID: "a", day: day("2027-01-08"), amount: 600},
		{itemID: "b", day: day("2027-01-12"), amount: 300},
		{itemID: "new", day: day("2027-01-12"), amount: 100},
		{itemID: "b", day: day("2027-01-20"), amount: 999}, // after the status date
	}
	// Status: Tue 12 January. PV = 1000 + 2000 x 2/5 = 1800. EV = 1000 + 400 = 1400. AC = 1600.
	// History: A reported 50 % on the 6th and done on the 8th; B 10 % on the 11th.
	hist := map[string][]progSnap{
		"a": {{day: day("2027-01-06"), percent: 0.5}, {day: day("2027-01-08"), percent: 1}},
		"b": {{day: day("2027-01-11"), percent: 0.1}},
	}
	ev := computeEV(cal, day("2027-01-12"), day("2027-01-12"), base, items, []string{"a", "b", "new"}, acs, hist)
	if ev.BAC != 3000 || ev.PV != 1800 || ev.EV != 1400 || ev.AC != 1600 {
		t.Fatalf("totals: %+v", ev)
	}
	if ev.SV != -400 || ev.CV != -200 || *ev.SPI != 0.7778 || *ev.CPI != 0.875 {
		t.Fatalf("variances: sv %v cv %v spi %v cpi %v", ev.SV, ev.CV, *ev.SPI, *ev.CPI)
	}
	// EAC = 3000 / 0.875 = 3428.57.
	if *ev.EAC != 3428.57 || *ev.ETC != 1828.57 || *ev.VAC != -428.57 || ev.PercentComplete != 46.67 || ev.PercentPlanned != 60 {
		t.Fatalf("forecast: eac %v etc %v vac %v pc %v pp %v", *ev.EAC, *ev.ETC, *ev.VAC, ev.PercentComplete, ev.PercentPlanned)
	}
	if len(ev.Items) != 3 || ev.Items[2].Key != "HPM-4" || ev.Items[2].InBaseline || ev.Items[2].EV != 0 {
		t.Fatalf("items: %+v", ev.Items)
	}
	// S-curve: weekly from the day before the start, the status date in between, ending on the finish.
	var dates []string
	var evAt string
	for _, p := range ev.Series {
		dates = append(dates, p.Date)
		if p.EV != nil {
			evAt = p.Date
		}
		// EV from the history: 0 on the 3rd, A done = 1000 on the 10th.
		if (p.Date == "2027-01-03" && (p.EV == nil || *p.EV != 0)) || (p.Date == "2027-01-10" && (p.EV == nil || *p.EV != 1000)) {
			t.Fatalf("EV history at %s: %v", p.Date, p.EV)
		}
		if p.Date > "2027-01-12" && p.AC != nil {
			t.Fatalf("AC after the status date: %+v", p)
		}
	}
	want := []string{"2027-01-03", "2027-01-10", "2027-01-12", "2027-01-15"}
	if len(dates) != len(want) || evAt != "2027-01-12" {
		t.Fatalf("series dates %v (ev at %s)", dates, evAt)
	}
	for i := range want {
		if dates[i] != want[i] {
			t.Fatalf("series dates %v", dates)
		}
	}
	if last := ev.Series[len(ev.Series)-1]; last.PV != 3000 || last.EV != nil {
		t.Fatalf("PV at finish: %+v", last)
	}

	// A past status date reads progress from the history: on the 11th A is
	// done (1000) and B at 10 % (200).
	past := computeEV(cal, day("2027-01-11"), day("2027-01-12"), base, items, []string{"a", "b", "new"}, acs, hist)
	if past.EV != 1200 {
		t.Fatalf("EV on a past status date: %v", past.EV)
	}
}

func TestComputeProgress(t *testing.T) {
	leaves := []progLeaf{{id: "a", weight: 10, current: 1}, {id: "b", weight: 30, current: 0.5}}
	hist := map[string][]progSnap{
		"a": {{day: day("2027-01-05"), percent: 0.5}, {day: day("2027-01-12"), percent: 1}},
		"b": {{day: day("2027-01-12"), percent: 0.2}},
	}
	pts := computeProgress(leaves, hist, day("2027-01-04"), day("2027-01-20"))
	// 4th: nothing yet; 11th: a 50 % = 5/40; 18th: a done, b 20 % = 16/40; 20th (today): current 25/40.
	want := []ProgressPoint{{"2027-01-04", 0, 0}, {"2027-01-11", 12.5, 0}, {"2027-01-18", 40, 1}, {"2027-01-20", 62.5, 1}}
	if len(pts) != len(want) {
		t.Fatalf("points: %+v", pts)
	}
	for i := range want {
		if pts[i] != want[i] {
			t.Fatalf("point %d: %+v want %+v", i, pts[i], want[i])
		}
	}
}
