package main

import (
	"fmt"
	"math"
	"time"
)

func (s *seeder) buildProjects() {
	// Build order: a predecessor project before its cross-project successors.
	order := []string{"OFIS", "INTRA", "DCM", "ERP", "MES", "SHOP", "MOB", "CRM", "DATA", "HRIS", "LOJ", "PORT", "AICC"}
	all := map[string]projSpec{}
	for _, sp := range specs() {
		all[sp.key] = sp
	}
	for _, key := range order {
		s.buildProject(all[key])
	}
}

func (s *seeder) buildProject(sp projSpec) {
	s.step("project %s – %s (%s, %s)", sp.key, sp.name, sp.source, sp.method)
	pm := s.as(sp.pm)
	start := monday(s.today).AddDate(0, 0, 7*sp.startWeeks)
	p := &proj{spec: sp, start: ds(start)}
	s.projects[sp.key] = p
	s.order = append(s.order, p)
	s.approvers[sp.key] = sp.pm

	body := map[string]any{"key": sp.key, "name": sp.name, "methodology": sp.method, "start_date": ds(start), "owner_id": pm.id}
	if sp.currency != "" {
		body["currency"] = sp.currency
	}
	if sp.customer != "" {
		body["customer_name"] = sp.customer
	}
	if sp.portfolio != "" {
		body["portfolio_id"] = portfolioIDs[sp.portfolio]
	}
	var created struct{ ID string }
	s.must(pm, "POST", "/projects", body, &created)
	p.id = created.ID
	patch := map[string]any{"status": "active"}
	if sp.calendar != "" {
		patch["calendar_id"] = s.calendars[sp.calendar]
	}
	if sp.health != "" {
		patch["health"] = sp.health
	}
	s.must(pm, "PATCH", "/projects/"+sp.key, patch, nil)
	for who, role := range sp.members {
		s.must(pm, "PUT", "/projects/"+sp.key+"/members/"+s.users[who].id, map[string]string{"role": role}, nil)
	}
	if sp.contract != nil {
		// The finance specialist follows contracted projects (hakediş tab).
		s.must(pm, "PUT", "/projects/"+sp.key+"/members/"+s.users["serkan"].id, map[string]string{"role": "viewer"}, nil)
	}
	if sp.warn > 0 {
		s.must(pm, "PATCH", "/projects/"+sp.key+"/budget", map[string]any{"warn_pct": sp.warn, "alert_pct": sp.alert}, nil)
	}

	switch sp.source {
	case "msp":
		s.importMSP(p, start)
	case "jira":
		s.importJira(p, start)
	default:
		s.createTree(p, start)
	}
	s.crossLinks(p)
	s.must(pm, "POST", "/projects/"+sp.key+"/schedule", nil, nil)
	s.loadItems(p)

	// Baselines: the approved plan, then the plan slips (some tasks take
	// longer), optionally a re-baseline, then the slip shows as variance.
	if len(sp.baselines) > 0 {
		s.must(pm, "POST", "/projects/"+sp.key+"/baselines", map[string]any{"name": sp.baselines[0], "note": "Sponsor onayı ile alınan plan."}, nil)
		slipped := false
		half := len(sp.baselines) > 1
		for _, it := range p.items {
			if it.spec == nil || it.spec.slip == 0 {
				continue
			}
			d := it.spec.dur + it.spec.slip
			if half {
				d = it.spec.dur + it.spec.slip/2
			}
			s.must(pm, "PATCH", "/work-items/"+it.Key, map[string]any{"duration_days": d}, nil)
			slipped = true
		}
		if slipped {
			s.must(pm, "POST", "/projects/"+sp.key+"/schedule", nil, nil)
		}
		if half {
			s.must(pm, "POST", "/projects/"+sp.key+"/baselines", map[string]any{"name": sp.baselines[1], "note": "Değişiklik talebi CR-07 sonrası revize plan."}, nil)
			for _, it := range p.items {
				if it.spec != nil && it.spec.slip > 0 {
					s.must(pm, "PATCH", "/work-items/"+it.Key, map[string]any{"duration_days": it.spec.dur + it.spec.slip}, nil)
				}
			}
			s.must(pm, "POST", "/projects/"+sp.key+"/schedule", nil, nil)
		}
		s.loadItems(p)
	}

	s.setProgress(p)
	s.runSprints(p)
	s.budget(p)
	s.planTime(p)
}

// ---------------------------------------------------------------- MS Project

func (s *seeder) importMSP(p *proj, start time.Time) {
	fl := flatten(p.spec.tree)
	xmlData := s.mspdi(p.spec, fl, planLinks(fl), start)
	s.writeFile(fmt.Sprintf("msproject-%s.xml", p.spec.key), xmlData)
	pm := s.as(p.spec.pm)
	var dry struct {
		Items int
		Notes []map[string]any
	}
	s.must(pm, "POST", "/projects/"+p.spec.key+"/import/msproject", map[string]any{"xml": string(xmlData), "dry_run": true}, &dry)
	var res struct{ Items, Dependencies, Assignments int }
	s.must(pm, "POST", "/projects/"+p.spec.key+"/import/msproject", map[string]any{"xml": string(xmlData)}, &res)
	s.printf("    MS Project XML: %d items, %d links, %d assignments\n", res.Items, res.Dependencies, res.Assignments)
	s.loadItems(p)
}

// ---------------------------------------------------------------- Jira

func (s *seeder) importJira(p *proj, start time.Time) {
	pm := s.as(p.spec.pm)
	j := p.spec.jira
	if j.columns != nil {
		s.must(pm, "PUT", "/projects/"+p.spec.key+"/board/columns", map[string]any{"columns": j.columns}, nil)
	}
	issues, sprintStarts := s.jiraIssues(p.spec, start)
	data := jiraCSV(p.spec, issues, start)
	s.writeFile(fmt.Sprintf("jira-%s.csv", p.spec.key), data)
	opts := map[string]any{"csv": string(data)}
	if len(sprintStarts) > 0 {
		opts["sprint_start"] = ds(sprintStarts[0])
		opts["sprint_days"] = 14
	}
	var res struct {
		Items          int `json:"items"`
		Dependencies   int `json:"dependencies"`
		SprintsCreated int `json:"sprints_created"`
	}
	s.must(pm, "POST", "/projects/"+p.spec.key+"/import/jira", opts, &res)
	s.printf("    Jira CSV: %d issues, %d links, %d sprints\n", res.Items, res.Dependencies, res.SprintsCreated)
	s.loadItems(p)
	s.loadSprints(p)
	// Agile items get dates for the Gantt and capacity: start no earlier
	// than their sprint (or Kanban window), duration from the estimate.
	type key struct {
		date string
		days int
	}
	groups := map[key][]string{}
	for _, is := range issues {
		if is.typ == "Epic" || is.winStart.IsZero() {
			continue
		}
		it := p.byName[is.summary]
		if it == nil {
			fatal("jira: %s not imported", is.summary)
		}
		k := key{ds(is.winStart), is.winDays}
		groups[k] = append(groups[k], it.ID)
	}
	// Jira has no resource assignments: plan each estimate on the assignee's
	// resource so agile work has planned cost and shows in capacity.
	userKey := map[string]string{}
	for k, u := range s.users {
		userKey[u.id] = k
	}
	for _, it := range p.items {
		if it.summary || it.AssigneeID == nil || it.EstimateHours == nil || *it.EstimateHours == 0 {
			continue
		}
		if res := s.resources[userKey[*it.AssigneeID]]; res != "" {
			s.must(pm, "PUT", "/work-items/"+it.Key+"/assignments/"+res, map[string]any{"planned_hours": *it.EstimateHours}, nil)
		}
	}
	for k, ids := range groups {
		for len(ids) > 0 {
			n := min(len(ids), 500)
			s.must(pm, "POST", "/projects/"+p.spec.key+"/work-items/bulk", map[string]any{"ids": ids[:n],
				"patch": map[string]any{"constraint_type": "start_no_earlier_than", "constraint_date": k.date, "duration_days": k.days}}, nil)
			ids = ids[n:]
		}
	}
}

// ---------------------------------------------------------------- hybrid (API)

func (s *seeder) createTree(p *proj, start time.Time) {
	sp := p.spec
	pm := s.as(sp.pm)
	// Sprints first, so stories can be planned into them.
	sprintIDs := map[int]string{}
	sprintStart := map[int]time.Time{}
	for k := 1; k <= sp.sprintCount; k++ {
		st := start.AddDate(0, 0, 7*sp.sprintFirst+14*(k-1))
		var out struct{ ID string }
		s.must(pm, "POST", "/projects/"+sp.key+"/sprints", map[string]any{"name": fmt.Sprintf("Sprint %d", k),
			"goal": sprintGoals[(k-1)%len(sprintGoals)], "start_date": ds(st), "end_date": ds(st.AddDate(0, 0, 13)), "capacity_points": 30}, &out)
		sprintIDs[k], sprintStart[k] = out.ID, st
	}
	fl := flatten(sp.tree)
	ids := make([]string, len(fl))
	for i, f := range fl {
		n := f.n
		in := map[string]any{"type": n.itemType(), "title": n.name}
		if f.parent >= 0 {
			in["parent_id"] = ids[f.parent]
		}
		if n.notes != "" {
			in["description"] = n.notes
		}
		if n.prio > 0 {
			in["priority"] = n.prio
		}
		if !n.summary() {
			switch {
			case n.itemType() == "milestone":
				in["duration_days"] = 0
			case n.sprint > 0:
				in["duration_days"] = storyDays(n.plannedHours())
				in["constraint_type"] = "start_no_earlier_than"
				in["constraint_date"] = ds(sprintStart[n.sprint].AddDate(0, 0, 2*int(hashf(n.name)*3)))
				in["sprint_id"] = sprintIDs[n.sprint]
			default:
				in["duration_days"] = n.dur
			}
			if h := n.plannedHours(); h > 0 {
				in["estimate_hours"] = h
				in["remaining_hours"] = h
			}
			if n.pts > 0 {
				in["story_points"] = n.pts
			}
			if len(n.who) > 0 {
				if u, ok := s.users[n.who[0]]; ok {
					in["assignee_id"] = u.id
				}
			}
			if n.deadline > 0 {
				in["deadline"] = ds(addWorkdays(start, n.deadline))
			}
		}
		var out struct{ ID string }
		s.must(pm, "POST", "/projects/"+sp.key+"/work-items", in, &out)
		ids[i] = out.ID
		for _, w := range n.who {
			s.must(pm, "PUT", "/work-items/"+out.ID+"/assignments/"+s.resources[w], map[string]any{"planned_hours": round2(n.plannedHours() / float64(len(n.who)))}, nil)
		}
	}
	for _, l := range planLinks(fl) {
		s.must(pm, "POST", "/projects/"+sp.key+"/dependencies", map[string]any{"predecessor": ids[l.pred], "successor": ids[l.succ], "type": l.typ, "lag_days": l.lag}, nil)
	}
	s.loadItems(p)
	s.loadSprints(p)
}

var sprintGoals = []string{
	"Temel akışların uçtan uca çalışması", "Onay akışları ve bildirimler", "Entegrasyonların tamamlanması",
	"Raporlar ve performans iyileştirmeleri", "Kullanıcı geri bildirimlerinin ele alınması", "Yayına hazırlık ve hata temizliği",
}

// crossLinks adds the milestone links between projects (ADR 0011).
func (s *seeder) crossLinks(p *proj) {
	link := func(predProject, predName, succName string) {
		pp := s.projects[predProject]
		pred, succ := pp.byName[predName], p.byName[succName]
		if pred == nil || succ == nil {
			fatal("cross link %s/%s -> %s/%s: not found", predProject, predName, p.spec.key, succName)
		}
		s.must(s.as("elif"), "POST", "/projects/"+p.spec.key+"/dependencies", map[string]any{"predecessor": pred.Key, "successor": succ.Key, "type": "FS"}, nil)
	}
	switch p.spec.key {
	case "ERP":
		link("DCM", "Yeni veri merkezi hazır", "Prod ortamı hazır (yeni veri merkezi)")
	case "MES":
		link("ERP", "Canlıya geçiş", "ERP canlıda (ön koşul)")
	}
}

// ---------------------------------------------------------------- progress

var activePattern = []string{"in_progress", "review", "in_progress"}

// setProgress sets status and % complete as a project manager would by now:
// date-based for planned work, sprint-based for agile work.
func (s *seeder) setProgress(p *proj) {
	pm := s.as(p.spec.pm)
	if p.spec.source == "jira" {
		return // the export carries the statuses
	}
	active := s.activeSprintNo(p)
	type upd struct {
		pct    int
		status string
	}
	bulk := map[upd][]string{}
	k := 0
	for i := range p.items {
		it := &p.items[i]
		if it.summary || it.StartDate == nil || it.FinishDate == nil {
			continue
		}
		st, fi := pd(*it.StartDate), pd(*it.FinishDate)
		u := upd{0, "todo"}
		if spr := p.sprintOf(it); spr != nil {
			switch {
			case spr.num < active || (active == 0 && pd(spr.EndDate).Before(s.today)):
				u = upd{100, "done"}
			case spr.num == active:
				switch {
				case fi.Before(s.today):
					u = upd{100, "done"}
				case st.After(s.today):
				default:
					u.status = activePattern[k%len(activePattern)]
					k++
					u.pct = map[string]int{"review": 90, "in_progress": 40}[u.status]
				}
			}
		} else {
			switch {
			case fi.Before(s.today):
				u = upd{100, "done"}
				if it.spec != nil && it.spec.late > 0 {
					u = upd{it.spec.late, "in_progress"}
				}
			case !st.After(s.today):
				total := workdaysBetween(st, fi)
				done := workdaysBetween(st, s.today.AddDate(0, 0, -1))
				pct := int(math.Round(float64(done)/float64(max(total, 1))*20)) * 5
				pct = min(max(pct, 5), 95)
				status := "in_progress"
				if pct >= 80 && it.Type != "milestone" {
					status = "review"
				}
				u = upd{pct, status}
			}
			if it.Type == "milestone" && u.pct < 100 {
				u = upd{0, "todo"}
			}
		}
		if u.status == "todo" {
			continue
		}
		bulk[u] = append(bulk[u], it.ID)
	}
	for u, ids := range bulk {
		patch := map[string]any{"status": u.status, "percent_complete": u.pct}
		if u.status == "done" {
			patch["remaining_hours"] = 0
		}
		s.must(pm, "POST", "/projects/"+p.spec.key+"/work-items/bulk", map[string]any{"ids": ids, "patch": patch}, nil)
	}
	s.loadItems(p)
	// Summaries: done when all their leaves are, in progress when any started.
	var rollup func(id string) (done, started, n int)
	kids := map[string][]*item{}
	for i := range p.items {
		if pid := p.items[i].ParentID; pid != nil {
			kids[*pid] = append(kids[*pid], &p.items[i])
		}
	}
	rollup = func(id string) (int, int, int) {
		d, st, n := 0, 0, 0
		for _, c := range kids[id] {
			if c.summary {
				a, b, m := rollup(c.ID)
				d, st, n = d+a, st+b, n+m
				continue
			}
			n++
			if c.Status == "done" {
				d++
			} else if c.Status != "todo" {
				st++
			}
		}
		return d, st, n
	}
	sum := map[string][]string{}
	for _, it := range p.items {
		if !it.summary {
			continue
		}
		d, st, n := rollup(it.ID)
		switch {
		case n > 0 && d == n:
			sum["done"] = append(sum["done"], it.ID)
		case d+st > 0:
			sum["in_progress"] = append(sum["in_progress"], it.ID)
		}
	}
	for status, ids := range sum {
		s.must(pm, "POST", "/projects/"+p.spec.key+"/work-items/bulk", map[string]any{"ids": ids, "patch": map[string]any{"status": status}}, nil)
	}
	s.loadItems(p)
}

// runSprints starts and closes the sprints that are over and starts the
// current one (history is back-dated later).
func (s *seeder) runSprints(p *proj) {
	if len(p.sprints) == 0 {
		return
	}
	pm := s.as(p.spec.pm)
	active := s.activeSprintNo(p)
	for _, sp := range p.sprints {
		if active > 0 && sp.num > active || active == 0 && !pd(sp.EndDate).Before(s.today) {
			break
		}
		s.must(pm, "POST", "/sprints/"+sp.ID+"/start", nil, nil)
		if sp.num != active {
			s.must(pm, "POST", "/sprints/"+sp.ID+"/close", map[string]any{}, nil)
		}
	}
	s.loadSprints(p)
}

// ---------------------------------------------------------------- budget

// plannedCost is the project's planned labor cost and hours (ADR 0013).
func (s *seeder) plannedCost(p *proj) (cost, hours float64) {
	var c struct {
		PlannedHours float64 `json:"planned_hours"`
		PlannedCost  float64 `json:"planned_cost"`
	}
	s.must(s.as(p.spec.pm), "GET", "/projects/"+p.spec.key+"/costs", nil, &c)
	return c.PlannedCost, c.PlannedHours
}

// roundTo rounds v to a "nice" step for its size.
func roundTo(v float64) float64 {
	step := math.Pow(10, math.Max(2, math.Floor(math.Log10(math.Max(v, 1)))-2))
	return math.Round(v/step) * step
}

// budget: the labor line follows the plan (a little headroom, or too little
// where the project is meant to run over), expense lines as specified.
func (s *seeder) budget(p *proj) {
	pm := s.as(p.spec.pm)
	cost, hours := s.plannedCost(p)
	f := p.spec.budgetFactor
	if f == 0 {
		f = 1.3
	}
	for _, b := range p.spec.budget {
		body := map[string]any{"category": b.category, "label": b.label}
		if b.category == "labor" && cost > 0 {
			b.amount, b.hours = roundTo(cost*f), math.Round(hours*f/10)*10
		}
		if b.amount > 0 {
			body["amount"] = b.amount
		}
		if b.hours > 0 {
			body["hours"] = b.hours
		}
		if b.currency != "" {
			body["currency"] = b.currency
		}
		if b.item != "" {
			it := p.byName[b.item]
			if it == nil {
				fatal("budget line on unknown item %q", b.item)
			}
			body["work_item"] = it.Key
		}
		s.must(pm, "POST", "/projects/"+p.spec.key+"/budget-lines", body, nil)
	}
}
