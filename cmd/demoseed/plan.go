package main

import (
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type flat struct {
	n      node
	lvl    int
	parent int // index, -1 = top
}

type lnk struct {
	pred, succ int
	typ        string
	lag        int
}

func flatten(tree []node) []flat {
	var out []flat
	var rec func(ns []node, lvl, parent int)
	rec = func(ns []node, lvl, parent int) {
		for _, n := range ns {
			out = append(out, flat{n: n, lvl: lvl, parent: parent})
			rec(n.kids, lvl+1, len(out)-1)
		}
	}
	rec(tree, 1, -1)
	return out
}

// planLinks: explicit links, else a leaf or phase follows every previous
// sibling that no later sibling follows yet (finish-to-start), or starts with
// its previous sibling (Par). Epics and free items get no automatic link.
func planLinks(fl []flat) []lnk {
	ids := map[string]int{}
	for i, f := range fl {
		if f.n.id != "" {
			ids[f.n.id] = i
		}
	}
	var out []lnk
	siblings := map[int][]int{}
	for i, f := range fl {
		siblings[f.parent] = append(siblings[f.parent], i)
	}
	closed := map[int]bool{} // has a finish-to-start successor among its siblings
	for i, f := range fl {
		n := f.n
		if len(n.after) > 0 {
			for _, a := range n.after {
				parts := strings.Split(a, ":")
				p, ok := ids[parts[0]]
				if !ok {
					fatal("%s: unknown link target %q", n.name, parts[0])
				}
				l := lnk{pred: p, succ: i, typ: "FS"}
				if len(parts) > 1 {
					l.typ = parts[1]
				}
				if len(parts) > 2 {
					fmt.Sscan(parts[2], &l.lag)
				}
				out = append(out, l)
				if l.typ == "FS" {
					closed[p] = true
				}
			}
			continue
		}
		if n.free || (n.summary() && n.itemType() != "phase") {
			continue
		}
		var prev []int
		for _, j := range siblings[f.parent] {
			if j >= i {
				break
			}
			prev = append(prev, j)
		}
		if len(prev) == 0 {
			continue
		}
		if n.par {
			out = append(out, lnk{pred: prev[len(prev)-1], succ: i, typ: "SS"})
			continue
		}
		for _, j := range prev {
			if !closed[j] && !fl[j].n.free {
				out = append(out, lnk{pred: j, succ: i, typ: "FS"})
				closed[j] = true
			}
		}
	}
	return out
}

func storyDays(hrs float64) int { return int(math.Min(9, math.Max(1, math.Ceil(hrs/8)))) }

// addWorkdays moves n weekdays from d (holidays ignored: a plan estimate).
func addWorkdays(d time.Time, n int) time.Time {
	step := 1
	if n < 0 {
		step, n = -1, -n
	}
	for n > 0 {
		d = d.AddDate(0, 0, step)
		if !weekend(d) {
			n--
		}
	}
	return d
}

// ---------------------------------------------------------------- MSPDI

func (s *seeder) mspdi(sp projSpec, fl []flat, links []lnk, start time.Time) []byte {
	type xRes struct {
		UID          int     `xml:"UID"`
		ID           int     `xml:"ID"`
		Name         string  `xml:"Name"`
		Type         int     `xml:"Type"`
		EmailAddress string  `xml:"EmailAddress,omitempty"`
		Group        string  `xml:"Group,omitempty"`
		MaxUnits     float64 `xml:"MaxUnits"`
		StandardRate float64 `xml:"StandardRate,omitempty"`
	}
	type xAsg struct {
		UID         int     `xml:"UID"`
		TaskUID     int     `xml:"TaskUID"`
		ResourceUID int     `xml:"ResourceUID"`
		Units       float64 `xml:"Units"`
		Work        string  `xml:"Work"`
	}
	type xLink struct {
		PredecessorUID int `xml:"PredecessorUID"`
		Type           int `xml:"Type"`
		CrossProject   int `xml:"CrossProject"`
		LinkLag        int `xml:"LinkLag"`
		LagFormat      int `xml:"LagFormat"`
	}
	type xTask struct {
		UID             int     `xml:"UID"`
		ID              int     `xml:"ID"`
		Name            string  `xml:"Name"`
		Type            int     `xml:"Type"`
		IsNull          int     `xml:"IsNull"`
		WBS             string  `xml:"WBS,omitempty"`
		OutlineNumber   string  `xml:"OutlineNumber,omitempty"`
		OutlineLevel    int     `xml:"OutlineLevel"`
		Duration        string  `xml:"Duration"`
		DurationFormat  int     `xml:"DurationFormat"`
		Work            string  `xml:"Work,omitempty"`
		Milestone       int     `xml:"Milestone"`
		Summary         int     `xml:"Summary"`
		PercentComplete int     `xml:"PercentComplete"`
		ConstraintType  int     `xml:"ConstraintType"`
		ConstraintDate  string  `xml:"ConstraintDate,omitempty"`
		Deadline        string  `xml:"Deadline,omitempty"`
		Notes           string  `xml:"Notes,omitempty"`
		Links           []xLink `xml:"PredecessorLink"`
	}
	type xCal struct {
		UID            int    `xml:"UID"`
		Name           string `xml:"Name"`
		IsBaseCalendar int    `xml:"IsBaseCalendar"`
	}
	type xProject struct {
		XMLName        xml.Name `xml:"Project"`
		Xmlns          string   `xml:"xmlns,attr"`
		SaveVersion    int      `xml:"SaveVersion"`
		Name           string   `xml:"Name"`
		Title          string   `xml:"Title"`
		Company        string   `xml:"Company,omitempty"`
		Author         string   `xml:"Author"`
		StartDate      string   `xml:"StartDate"`
		MinutesPerDay  int      `xml:"MinutesPerDay"`
		MinutesPerWeek int      `xml:"MinutesPerWeek"`
		DaysPerMonth   int      `xml:"DaysPerMonth"`
		CurrencySymbol string   `xml:"CurrencySymbol"`
		CurrencyCode   string   `xml:"CurrencyCode"`
		CalendarUID    int      `xml:"CalendarUID"`
		Calendars      []xCal   `xml:"Calendars>Calendar"`
		Tasks          []xTask  `xml:"Tasks>Task"`
		Resources      []xRes   `xml:"Resources>Resource"`
		Assignments    []xAsg   `xml:"Assignments>Assignment"`
	}
	hm := func(h float64) string {
		return fmt.Sprintf("PT%dH%dM0S", int(h), int(math.Round((h-math.Floor(h))*60)))
	}
	p := xProject{Xmlns: "http://schemas.microsoft.com/project", SaveVersion: 14, Name: sp.name + ".xml", Title: sp.name, Company: sp.customer,
		Author: nameOf(sp.pm), StartDate: ds(start) + "T08:00:00", MinutesPerDay: 480, MinutesPerWeek: 2400, DaysPerMonth: 20,
		CurrencySymbol: "₺", CurrencyCode: "TRY", CalendarUID: 1, Calendars: []xCal{{UID: 1, Name: "Standart", IsBaseCalendar: 1}}}
	p.Tasks = append(p.Tasks, xTask{UID: 0, Name: sp.name, Type: 1, Summary: 1, Duration: "PT0H0M0S", DurationFormat: 7})
	preds := map[int][]xLink{}
	code := map[string]int{"FF": 0, "FS": 1, "SF": 2, "SS": 3}
	for _, l := range links {
		preds[l.succ] = append(preds[l.succ], xLink{PredecessorUID: l.pred + 1, Type: code[l.typ], LinkLag: l.lag * 480 * 10, LagFormat: 7})
	}
	counters := []int{}
	resUID := map[string]int{}
	asgUID := 0
	for i, f := range fl {
		for len(counters) < f.lvl {
			counters = append(counters, 0)
		}
		counters = counters[:f.lvl]
		counters[f.lvl-1]++
		num := make([]string, len(counters))
		for k, c := range counters {
			num[k] = fmt.Sprint(c)
		}
		n := f.n
		t := xTask{UID: i + 1, ID: i + 1, Name: n.name, Type: 1, WBS: strings.Join(num, "."), OutlineNumber: strings.Join(num, "."),
			OutlineLevel: f.lvl, DurationFormat: 7, Notes: n.notes, Links: preds[i]}
		switch {
		case n.summary():
			t.Summary = 1
			t.Duration = "PT0H0M0S"
		case n.itemType() == "milestone":
			t.Milestone = 1
			t.Duration = "PT0H0M0S"
		default:
			t.Duration = hm(float64(n.dur * 8))
			t.Work = hm(n.plannedHours())
		}
		if n.deadline > 0 {
			t.Deadline = ds(addWorkdays(start, n.deadline)) + "T17:00:00"
		}
		p.Tasks = append(p.Tasks, t)
		for _, w := range n.who {
			uid, ok := resUID[w]
			if !ok {
				uid = len(resUID) + 1
				resUID[w] = uid
				r := xRes{UID: uid, ID: uid, Type: 1, MaxUnits: 1}
				if u, ok := s.users[w]; ok {
					r.Name, r.EmailAddress, r.Group = u.p.name, u.p.email(), u.p.dept
				} else {
					for _, g := range genericResources {
						if g.key == w {
							r.Name, r.Group = g.name, g.dept
						}
					}
				}
				p.Resources = append(p.Resources, r)
			}
			asgUID++
			p.Assignments = append(p.Assignments, xAsg{UID: asgUID, TaskUID: i + 1, ResourceUID: uid, Units: 1,
				Work: hm(n.plannedHours() / float64(len(n.who)))})
		}
	}
	out, err := xml.MarshalIndent(p, "", "  ")
	if err != nil {
		fatal("mspdi: %v", err)
	}
	return append([]byte(xml.Header), out...)
}

func (s *seeder) writeFile(name string, data []byte) {
	if s.filesDir == "" {
		return
	}
	if err := os.MkdirAll(s.filesDir, 0o755); err != nil {
		fatal("%v", err)
	}
	if err := os.WriteFile(filepath.Join(s.filesDir, name), data, 0o644); err != nil {
		fatal("%v", err)
	}
}

// ---------------------------------------------------------------- items

// loadItems reads the project's items and maps them by title.
func (s *seeder) loadItems(p *proj) {
	var out struct{ Items []item }
	s.must(s.as(p.spec.pm), "GET", "/projects/"+p.spec.key+"/work-items", nil, &out)
	p.items = out.Items
	p.byKey, p.byName = map[string]*item{}, map[string]*item{}
	parents := map[string]bool{}
	for _, it := range p.items {
		if it.ParentID != nil {
			parents[*it.ParentID] = true
		}
	}
	for i := range p.items {
		it := &p.items[i]
		it.summary = parents[it.ID]
		p.byKey[it.Key] = it
		p.byName[it.Title] = it
	}
	walk(p.spec.tree, 1, func(n node, _ int) {
		if it, ok := p.byName[n.name]; ok {
			nn := n
			it.spec = &nn
		}
	})
}

func (s *seeder) loadSprints(p *proj) {
	var out struct{ Items []sprint }
	s.must(s.as(p.spec.pm), "GET", "/projects/"+p.spec.key+"/sprints", nil, &out)
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].StartDate < out.Items[j].StartDate })
	for i := range out.Items {
		out.Items[i].num = i + 1
	}
	p.sprints = out.Items
}

func (p *proj) sprintOf(it *item) *sprint {
	if it.SprintID == nil {
		return nil
	}
	for i := range p.sprints {
		if p.sprints[i].ID == *it.SprintID {
			return &p.sprints[i]
		}
	}
	return nil
}

// activeSprintNo is the number of the sprint around today (0 = none).
func (s *seeder) activeSprintNo(p *proj) int {
	for _, sp := range p.sprints {
		if !pd(sp.StartDate).After(s.today) && !pd(sp.EndDate).Before(s.today) {
			return sp.num
		}
	}
	return 0
}

// workdaysBetween counts weekdays from a to b inclusive.
func workdaysBetween(a, b time.Time) int {
	n := 0
	for d := a; !d.After(b); d = d.AddDate(0, 0, 1) {
		if !weekend(d) {
			n++
		}
	}
	return n
}
