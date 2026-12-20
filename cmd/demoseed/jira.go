package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"hash/fnv"
	"math"
	"strconv"
	"time"
)

// jIssue is one generated Jira row plus what the seeder needs later.
type jIssue struct {
	id, key, typ, summary, status, prio, who, parent, desc string
	pts                                                    float64
	est, rem                                               float64
	sprint                                                 int // 0 = backlog
	blocks                                                 []string
	due                                                    string
	winStart                                               time.Time
	winDays                                                int
}

// hashf is a stable pseudo-random number in [0,1) from a string.
func hashf(s string) float64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return float64(h.Sum32()%10000) / 10000
}

var personName = map[string]string{}

func nameOf(key string) string {
	if len(personName) == 0 {
		for _, p := range people {
			personName[p.key] = p.name
		}
	}
	return personName[key]
}

// jiraIssues lays the spec out as rows with sprints, statuses and windows.
func (s *seeder) jiraIssues(sp projSpec, start time.Time) ([]jIssue, []time.Time) {
	j := sp.jira
	prefix := sp.key
	var out []jIssue
	seq := 0
	newIssue := func(typ, summary string) *jIssue {
		seq++
		out = append(out, jIssue{id: strconv.Itoa(10000 + seq), key: fmt.Sprintf("%s-%d", prefix, seq), typ: typ, summary: summary, prio: "Medium"})
		return &out[len(out)-1]
	}
	// Epics first (they are parents), then stories in backlog order.
	epicIdx := map[int]int{}
	for i, e := range j.epics {
		ep := newIssue("Epic", e.name)
		ep.prio = "High"
		ep.desc = fmt.Sprintf("%s epiği: kapsam, kabul kriterleri ve riskler.\nİş birimi önceliği: %d.", e.name, i+1)
		epicIdx[i] = len(out) - 1
	}
	type unit struct {
		epic int // -1 = extra
		st   jStory
		pos  int
	}
	var order []unit
	for k := 0; ; k++ {
		any := false
		for i, e := range j.epics {
			if k < len(e.stories) {
				order = append(order, unit{i, e.stories[k], k})
				any = true
			}
		}
		if k < len(j.extra) {
			order = append(order, unit{-1, j.extra[k], k})
			any = true
		}
		if !any {
			break
		}
	}
	// Sprints: closed ones end before this Monday, the active one is this
	// fortnight, then planned ones.
	nSprints := 0
	var sprintStart []time.Time
	if !j.kanban {
		nSprints = j.closed + 1 + j.planned
		first := monday(s.today).AddDate(0, 0, -14*j.closed)
		for k := 0; k < nSprints; k++ {
			sprintStart = append(sprintStart, first.AddDate(0, 0, 14*k))
		}
	}
	activeStatus := []string{"In Progress", "In Review", "In Progress"}
	sprintPos := map[int]int{}
	sprint, load, inSprint := 1, 0.0, 0
	ti := 0
	var stories []int
	epicLast := map[int]int{} // epic -> index of its previous story (for Blocks)
	blk := map[int]bool{}
	loe := map[int]bool{}
	for n, u := range order {
		typ := u.st.typ
		if typ == "" {
			typ = "Story"
		}
		is := newIssue(typ, u.st.name)
		idx := len(out) - 1
		stories = append(stories, idx)
		is.pts = u.st.pts
		if u.st.prio != "" {
			is.prio = u.st.prio
		} else if u.pos == 0 {
			is.prio = "High"
		}
		if u.epic >= 0 {
			is.parent = out[epicIdx[u.epic]].id
		}
		is.who = u.st.who
		if is.who == "" {
			is.who = j.team[ti%len(j.team)]
			ti++
		}
		if sp.key == "SHOP" && n == len(order)-3 && j.unknown != "" {
			is.who = "?" + j.unknown
		}
		is.est = math.Round(u.st.pts * (4.5 + 3*hashf(u.st.name)))
		if typ == "Bug" {
			is.est = math.Round(2 + 6*hashf(u.st.name))
		}
		is.desc = fmt.Sprintf("Kullanıcı olarak %s istiyorum, böylece işimi daha hızlı yapabilirim.", lowerFirst(u.st.name))
		if typ == "Bug" {
			is.desc = "Adımlar:\n1. Sayfayı aç\n2. İşlemi tekrarla\nBeklenen: doğru sonuç. Gerçekleşen: hata."
		}
		if u.st.loe {
			loe[idx] = true
		} else if !j.kanban {
			if load+is.pts > j.capacity && inSprint > 0 {
				sprint++
				load, inSprint = 0, 0
			}
			if sprint <= nSprints {
				is.sprint = sprint
				load += is.pts
				inSprint++
			}
		}
		if prev, ok := epicLast[u.epic]; ok && u.epic >= 0 && blk[prev] && out[prev].sprint > 0 && is.sprint > out[prev].sprint {
			out[prev].blocks = append(out[prev].blocks, is.key)
		}
		if u.epic >= 0 {
			epicLast[u.epic] = idx
			blk[idx] = u.st.blocks
		}
	}
	// Statuses and windows.
	activeNo := j.closed + 1
	for k, idx := range stories {
		is := &out[idx]
		switch {
		case loe[idx]:
			is.status = "In Progress"
			is.winStart = start
			is.winDays = workdaysBetween(start, s.today.AddDate(0, 0, 45))
			is.est = float64(is.winDays) * 2.5
			is.rem = math.Round(is.est * 0.3)
			continue
		case j.kanban:
			frac := float64(k) / float64(len(stories))
			span := int(s.today.Sub(start).Hours()/24) - 10
			is.winStart = start.AddDate(0, 0, int(frac*float64(span)))
			for weekend(is.winStart) {
				is.winStart = is.winStart.AddDate(0, 0, 1)
			}
			switch {
			case frac < 0.62:
				is.status = "Done"
			case frac < 0.70:
				is.status = "UAT"
			case frac < 0.84:
				is.status = "In Progress"
			case frac < 0.90:
				is.status = "Analysis"
			default:
				is.status = "To Do"
				is.winStart = monday(s.today).AddDate(0, 0, 7+k%3*7)
			}
		case is.sprint == 0:
			is.status = "Backlog"
			// Not planned yet: pencilled in after the last planned sprint.
			is.winStart = addWorkdays(sprintStart[len(sprintStart)-1], 10+k%5)
		case is.sprint < activeNo:
			is.status = "Done"
		case is.sprint == activeNo:
			is.status = "active" // from its dates below
		default:
			is.status = "To Do"
		}
		is.winDays = int(math.Min(9, math.Max(1, math.Ceil(is.est/8))))
		if is.sprint > 0 {
			is.winStart = sprintStart[is.sprint-1]
			if is.sprint >= activeNo && is.prio != "Medium" {
				is.due = ds(sprintStart[is.sprint-1].AddDate(0, 0, 11))
			}
		}
		// Work in progress has not reached its finish yet; in the active
		// sprint the dates decide: finished, under way or not started.
		next := addWorkdays(s.today, 1)
		if is.status == "active" {
			pos := sprintPos[is.sprint]
			sprintPos[is.sprint]++
			is.winStart = addWorkdays(is.winStart, []int{0, 3, 1, 5, 2, 6, 8, 4}[pos%8])
			is.winDays = max(is.winDays, 3)
			fin := addWorkdays(is.winStart, is.winDays-1)
			switch {
			case fin.Before(s.today):
				is.status = "Done"
			case is.winStart.After(s.today):
				is.status = "To Do"
			default:
				is.status = activeStatus[pos%len(activeStatus)]
			}
		}
		if j.kanban && is.status != "Done" && is.status != "To Do" {
			back := k%4 + 1
			is.winStart = addWorkdays(next, -back-1)
			is.winDays = back + 3
		}
		switch is.status {
		case "Done":
			is.rem = 0
		case "In Review", "UAT":
			is.rem = math.Round(is.est * 0.2)
		case "In Progress", "Analysis":
			is.rem = math.Round(is.est * 0.5)
		default:
			is.rem = is.est
		}
	}
	// Sub-tasks after their story.
	for _, u := range order {
		if len(u.st.subs) == 0 {
			continue
		}
		var parent *jIssue
		for i := range out {
			if out[i].summary == u.st.name {
				parent = &out[i]
			}
		}
		par := *parent
		for k, sub := range u.st.subs {
			is := newIssue("Sub-task", fmt.Sprintf("%s – %s", sub, par.key))
			is.parent, is.sprint, is.winStart, is.winDays = par.id, par.sprint, par.winStart, max(1, par.winDays/len(u.st.subs)+1)
			is.who = j.team[(k+int(hashf(par.key)*10))%len(j.team)]
			if k == 0 {
				is.who = par.who
			}
			if is.who != "" && is.who[0] == '?' {
				is.who = j.team[0]
			}
			if sub == "Test senaryoları" && sp.members["fatma"] != "" {
				is.who = "fatma"
			}
			is.est = math.Round(par.est / float64(len(u.st.subs)))
			is.status = "To Do"
			switch par.status {
			case "Done":
				is.status = "Done"
			case "In Progress", "In Review":
				is.status = []string{"Done", "In Progress", "To Do"}[k%3]
			}
			is.rem = map[string]float64{"Done": 0, "In Progress": math.Round(is.est / 2)}[is.status]
			if is.status == "To Do" {
				is.rem = is.est
			}
			is.winStart = is.winStart.AddDate(0, 0, 2*k)
			is.desc = ""
		}
	}
	// Epic status from its stories.
	for i := range out {
		if out[i].typ != "Epic" {
			continue
		}
		done, started, n := 0, 0, 0
		for _, o := range out {
			if o.parent == out[i].id {
				n++
				if o.status == "Done" {
					done++
				} else if o.status != "To Do" && o.status != "Backlog" {
					started++
				}
			}
		}
		switch {
		case n > 0 && done == n:
			out[i].status = "Done"
		case done+started > 0:
			out[i].status = "In Progress"
		default:
			out[i].status = "To Do"
		}
	}
	return out, sprintStart
}

func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) > 1 && r[1] >= 'a' {
		switch r[0] {
		case 'I':
			r[0] = 'ı'
		case 'İ':
			r[0] = 'i'
		default:
			r[0] = []rune(string(bytes.ToLower([]byte(string(r[0])))))[0]
		}
	}
	return string(r)
}

// jiraCSV writes the rows as a Jira "Export Excel CSV (all fields)" file.
func jiraCSV(sp projSpec, issues []jIssue, start time.Time) []byte {
	var b bytes.Buffer
	b.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"Summary", "Issue key", "Issue id", "Issue Type", "Status", "Project key", "Project name", "Priority", "Resolution",
		"Assignee", "Reporter", "Created", "Due date", "Sprint", "Description", "Original Estimate", "Remaining Estimate",
		"Parent id", "Custom field (Story Points)", "Outward issue link (Blocks)", "Outward issue link (Blocks)", "Labels"})
	jd := func(t time.Time) string { return t.Format("02/Jan/06 3:04 PM") }
	for i, is := range issues {
		who := nameOf(is.who)
		if is.who != "" && is.who[0] == '?' {
			who = is.who[1:]
		}
		sprintName := ""
		if is.sprint > 0 {
			sprintName = fmt.Sprintf("%s Sprint %d", sp.key, is.sprint)
		}
		res := ""
		if is.status == "Done" {
			res = "Done"
		}
		pts := ""
		if is.pts > 0 && is.typ != "Sub-task" && is.typ != "Epic" {
			pts = strconv.FormatFloat(is.pts, 'f', -1, 64)
		}
		est, rem := "", ""
		if is.est > 0 {
			est, rem = strconv.Itoa(int(is.est*3600)), strconv.Itoa(int(is.rem*3600))
		}
		due := ""
		if is.due != "" {
			due = jd(pd(is.due).Add(17 * time.Hour))
		}
		bl := []string{"", ""}
		copy(bl, is.blocks)
		label := map[string]string{"Bug": "hata", "Epic": ""}[is.typ]
		created := start.AddDate(0, 0, i%10).Add(9*time.Hour + time.Duration(i)*time.Minute)
		_ = w.Write([]string{is.summary, is.key, is.id, is.typ, is.status, sp.key, sp.name, is.prio, res, who, nameOf(sp.pm), jd(created), due,
			sprintName, is.desc, est, rem, is.parent, pts, bl[0], bl[1], label})
	}
	w.Flush()
	return b.Bytes()
}
