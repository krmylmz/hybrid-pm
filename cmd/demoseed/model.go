package main

// node is one item of a waterfall or hybrid plan. Leaves without an explicit
// predecessor follow their previous sibling finish-to-start (par: start with
// it); summaries follow their previous sibling summary.
type node struct {
	id       string
	name     string
	typ      string // "" = phase (summary) / task (leaf); epic, story, bug, milestone...
	dur      int
	who      []string // person or resource keys; the first one is the assignee
	hrs      float64  // planned hours; 0 = dur x 8 x people
	pts      float64
	after    []string // "id", "id:SS:2", "id:FF:0"
	par      bool
	free     bool // no automatic link
	slip     int  // days added after the first baseline (the plan slipped)
	late     int  // % complete although its finish has passed (behind schedule)
	sprint   int  // hybrid agile part: sprint number
	deadline int  // working days after the project start, 0 = none
	cons     string
	consAt   int // days after the project start for cons
	notes    string
	prio     int
	kids     []node
}

func ph(name string, kids ...node) node { return node{name: name, kids: kids} }
func tk(name string, dur int, who ...string) node {
	return node{name: name, dur: dur, who: who}
}
func ms(name string) node { return node{name: name, typ: "milestone"} }

func (n node) ID(id string) node          { n.id = id; return n }
func (n node) A(after ...string) node     { n.after = append(n.after, after...); return n }
func (n node) Par() node                  { n.par = true; return n }
func (n node) Free() node                 { n.free = true; return n }
func (n node) Slip(d int) node            { n.slip = d; return n }
func (n node) Late(pct int) node          { n.late = pct; return n }
func (n node) H(h float64) node           { n.hrs = h; return n }
func (n node) Note(s string) node         { n.notes = s; return n }
func (n node) DL(wd int) node             { n.deadline = wd; return n }
func (n node) T(typ string) node          { n.typ = typ; return n }
func (n node) Pr(p int) node              { n.prio = p; return n }
func (n node) Cons(c string, at int) node { n.cons, n.consAt = c, at; return n }

// story is an agile leaf in a hybrid plan: points, hours, sprint, people.
func story(name string, pts float64, hrs float64, sprint int, who ...string) node {
	return node{name: name, typ: "story", pts: pts, hrs: hrs, sprint: sprint, who: who, free: true}
}

// levelOfEffort is the project manager's part-time task over the whole plan.
func levelOfEffort(days int, pm string) node {
	return tk("Proje yönetimi ve raporlama", days, pm).H(float64(days) * 2.5).Free().Note("Haftalık durum raporu, risk takibi ve yönlendirme komitesi.")
}

func epic(name string, kids ...node) node { return node{name: name, typ: "epic", kids: kids} }

func (n node) summary() bool { return len(n.kids) > 0 }

func (n node) itemType() string {
	switch {
	case n.typ != "":
		return n.typ
	case n.summary():
		return "phase"
	default:
		return "task"
	}
}

func (n node) plannedHours() float64 {
	if n.hrs > 0 {
		return n.hrs
	}
	if n.itemType() == "milestone" || n.summary() {
		return 0
	}
	return float64(max(n.dur, 1) * 8 * max(len(n.who), 1))
}

// walk visits nodes in outline order with their level (1 = top).
func walk(ns []node, lvl int, fn func(n node, lvl int)) {
	for _, n := range ns {
		fn(n, lvl)
		walk(n.kids, lvl+1, fn)
	}
}

// ---------------------------------------------------------------- project specs

// contract: value, man-days and target day rate follow the plan (planned
// labor cost x margin); other = licences and other planned costs.
type contract struct {
	margin, other      float64
	currency, template string
	note               string
}

type projSpec struct {
	key, name, method, source string // source: msp, jira, api
	customer, currency        string
	pm                        string
	members                   map[string]string // person key -> pm/member/viewer
	startWeeks                int               // project start = this many weeks from this Monday
	portfolio, calendar       string
	tree                      []node
	jira                      *jiraSpec
	status, health            string
	sprintDays                int
	sprintCount, sprintFirst  int // hybrid sprints: count, first sprint start (weeks after project start)
	budget                    []budgetLine
	warn, alert               int
	contract                  *contract
	costs                     []costEntry
	baselines                 []string // names; the plan slips after the first
	budgetFactor              float64  // labor budget = planned labor cost x this (default 1.12)
	archived                  bool
}

type budgetLine struct {
	item, category, label string // item = node name ("" = project)
	amount, hours         float64
	currency, note        string
}

type costEntry struct {
	weeks          int // weeks from this Monday (negative = past)
	category, desc string
	amount         float64
	currency       string
}

// proj is a project as created.
type proj struct {
	spec  projSpec
	id    string
	start string
	items []item
	byKey map[string]*item
	// by title
	byName  map[string]*item
	sprints []sprint
}

type item struct {
	ID              string   `json:"id"`
	Key             string   `json:"key"`
	ParentID        *string  `json:"parent_id"`
	Type            string   `json:"type"`
	Title           string   `json:"title"`
	Status          string   `json:"status"`
	StartDate       *string  `json:"start_date"`
	FinishDate      *string  `json:"finish_date"`
	EstimateHours   *float64 `json:"estimate_hours"`
	StoryPoints     *float64 `json:"story_points"`
	PercentComplete *int     `json:"percent_complete"`
	SprintID        *string  `json:"sprint_id"`
	AssigneeID      *string  `json:"assignee_id"`
	WBS             string   `json:"wbs"`
	summary         bool
	spec            *node
}

type sprint struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	State     string `json:"state"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	num       int
}
