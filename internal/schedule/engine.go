package schedule

import (
	"fmt"
	"sort"
	"strings"
)

// DepType is the dependency link type.
type DepType string

const (
	FS DepType = "FS" // finish-to-start
	SS DepType = "SS" // start-to-start
	FF DepType = "FF" // finish-to-finish
	SF DepType = "SF" // start-to-finish
)

// Task is the scheduling view of a work item. Duration is in working days;
// 0 means a milestone. A milestone's date is the end of that working day.
type Task struct {
	ID       string
	Duration int
	// NotBefore is a "start no earlier than" constraint (optional).
	NotBefore *Day
	// FinishNotBefore is a "finish no earlier than" constraint (optional).
	FinishNotBefore *Day
	// StartNotAfter and FinishNotAfter ("start/finish no later than") cap
	// the late dates, so a task pushed past them gets negative float.
	StartNotAfter, FinishNotAfter *Day
	// ALAP schedules the task as late as its float allows ("as late as
	// possible"), without moving the project finish.
	ALAP bool
}

// Dep links Pred to Succ. Lag is in working days; negative means lead.
type Dep struct {
	Pred, Succ string
	Type       DepType
	Lag        int
}

// Result holds computed dates for one task. Start and Finish are inclusive
// working days (for a milestone, Start == Finish).
type Result struct {
	EarlyStart, EarlyFinish Day
	LateStart, LateFinish   Day
	TotalFloat              int // working days
	Critical                bool
}

// Input is a full scheduling problem for one project (or a program, when
// cross-project links are included).
type Input struct {
	ProjectStart Day
	Calendar     *Calendar
	Tasks        []Task
	Deps         []Dep
}

// CycleError reports the tasks that take part in a dependency cycle.
type CycleError struct{ IDs []string }

func (e *CycleError) Error() string {
	return "schedule: dependency cycle among " + strings.Join(e.IDs, ", ")
}

// Run performs a forward and backward pass and returns results by task ID.
func Run(in Input) (map[string]Result, error) {
	cal := in.Calendar
	if cal == nil {
		cal = StandardCalendar()
	}
	tasks := make(map[string]Task, len(in.Tasks))
	for _, t := range in.Tasks {
		if t.ID == "" {
			return nil, fmt.Errorf("schedule: task with empty id")
		}
		if t.Duration < 0 {
			return nil, fmt.Errorf("schedule: task %s has negative duration", t.ID)
		}
		if _, dup := tasks[t.ID]; dup {
			return nil, fmt.Errorf("schedule: duplicate task %s", t.ID)
		}
		tasks[t.ID] = t
	}
	preds := map[string][]Dep{}
	succs := map[string][]Dep{}
	for _, d := range in.Deps {
		if _, ok := tasks[d.Pred]; !ok {
			return nil, fmt.Errorf("schedule: dependency references unknown task %s", d.Pred)
		}
		if _, ok := tasks[d.Succ]; !ok {
			return nil, fmt.Errorf("schedule: dependency references unknown task %s", d.Succ)
		}
		if d.Pred == d.Succ {
			return nil, &CycleError{IDs: []string{d.Pred}}
		}
		switch d.Type {
		case FS, SS, FF, SF:
		case "":
			d.Type = FS
		default:
			return nil, fmt.Errorf("schedule: unknown dependency type %q", d.Type)
		}
		preds[d.Succ] = append(preds[d.Succ], d)
		succs[d.Pred] = append(succs[d.Pred], d)
	}

	order, err := topoOrder(in.Tasks, succs, preds)
	if err != nil {
		return nil, err
	}

	res := make(map[string]Result, len(tasks))
	// finishFromStart / startFromFinish convert using the task's duration.
	finishFromStart := func(t Task, s Day) Day {
		if t.Duration == 0 {
			return cal.Add(s, 0)
		}
		return cal.Add(s, t.Duration-1)
	}
	startFromFinish := func(t Task, f Day) Day {
		if t.Duration == 0 {
			return cal.Add(f, 0)
		}
		return cal.Add(f, -(t.Duration - 1))
	}
	// gap is the working-day offset between a predecessor's finish and a FS
	// successor's start: 1 normally, 0 when the successor is a milestone
	// (it completes at the end of the same day the predecessor finishes).
	gap := func(succ Task) int {
		if succ.Duration == 0 {
			return 0
		}
		return 1
	}

	// Forward pass. fixed holds ALAP tasks' starts on the second pass.
	var fixed map[string]Day
	forward := func() {
		for _, id := range order {
			t := tasks[id]
			es := cal.Add(in.ProjectStart, 0)
			if t.NotBefore != nil {
				es = max(es, cal.Add(*t.NotBefore, 0))
			}
			if t.FinishNotBefore != nil {
				es = max(es, startFromFinish(t, cal.Add(*t.FinishNotBefore, 0)))
			}
			for _, d := range preds[id] {
				p := res[d.Pred]
				var s Day
				switch d.Type {
				case FS:
					s = cal.Add(p.EarlyFinish, gap(t)+d.Lag)
				case SS:
					s = cal.Add(p.EarlyStart, d.Lag)
				case FF:
					s = startFromFinish(t, cal.Add(p.EarlyFinish, d.Lag))
				case SF:
					s = startFromFinish(t, cal.Add(p.EarlyStart, d.Lag-1))
				}
				es = max(es, s)
			}
			if f, ok := fixed[id]; ok {
				es = max(es, f)
			}
			r := res[id]
			r.EarlyStart, r.EarlyFinish = es, finishFromStart(t, es)
			res[id] = r
		}
	}
	forward()

	// Project finish = latest early finish.
	var projectFinish Day
	for i, id := range order {
		if ef := res[id].EarlyFinish; i == 0 || ef > projectFinish {
			projectFinish = ef
		}
	}

	// Backward pass.
	for i := len(order) - 1; i >= 0; i-- {
		id := order[i]
		t := tasks[id]
		lf := projectFinish
		if t.FinishNotAfter != nil {
			lf = min(lf, cal.OnOrBefore(*t.FinishNotAfter))
		}
		if t.StartNotAfter != nil {
			lf = min(lf, finishFromStart(t, cal.OnOrBefore(*t.StartNotAfter)))
		}
		for _, d := range succs[id] {
			s := res[d.Succ]
			st := tasks[d.Succ]
			var f Day
			switch d.Type {
			case FS:
				f = cal.Add(s.LateStart, -(gap(st) + d.Lag))
			case SS:
				f = finishFromStart(t, cal.Add(s.LateStart, -d.Lag))
			case FF:
				f = cal.Add(s.LateFinish, -d.Lag)
			case SF:
				f = finishFromStart(t, cal.Add(s.LateFinish, 1-d.Lag))
			}
			lf = min(lf, f)
		}
		r := res[id]
		r.LateFinish = lf
		r.LateStart = startFromFinish(t, lf)
		r.TotalFloat = cal.WorkingDaysBetween(r.EarlyStart, r.LateStart)
		r.Critical = r.TotalFloat <= 0
		res[id] = r
	}

	// As late as possible: start ALAP tasks on their late start and run the
	// forward pass again so their successors follow. Late dates depend only
	// on the project finish, which this cannot move, so they stay valid.
	for _, t := range in.Tasks {
		if t.ALAP && res[t.ID].LateStart > res[t.ID].EarlyStart {
			if fixed == nil {
				fixed = map[string]Day{}
			}
			fixed[t.ID] = res[t.ID].LateStart
		}
	}
	if fixed != nil {
		forward()
		for id, r := range res {
			r.TotalFloat = cal.WorkingDaysBetween(r.EarlyStart, r.LateStart)
			r.Critical = r.TotalFloat <= 0
			res[id] = r
		}
	}
	return res, nil
}

// topoOrder returns task IDs so that every predecessor comes before its
// successors. Ties keep the input order, which keeps results deterministic.
func topoOrder(tasks []Task, succs, preds map[string][]Dep) ([]string, error) {
	indeg := make(map[string]int, len(tasks))
	pos := make(map[string]int, len(tasks))
	for i, t := range tasks {
		pos[t.ID] = i
		indeg[t.ID] = len(preds[t.ID])
	}
	var ready []string
	for _, t := range tasks {
		if indeg[t.ID] == 0 {
			ready = append(ready, t.ID)
		}
	}
	order := make([]string, 0, len(tasks))
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		order = append(order, id)
		var next []string
		for _, d := range succs[id] {
			if indeg[d.Succ]--; indeg[d.Succ] == 0 {
				next = append(next, d.Succ)
			}
		}
		sort.Slice(next, func(i, j int) bool { return pos[next[i]] < pos[next[j]] })
		ready = append(ready, next...)
	}
	if len(order) != len(tasks) {
		var cyc []string
		for _, t := range tasks {
			if indeg[t.ID] > 0 {
				cyc = append(cyc, t.ID)
			}
		}
		return nil, &CycleError{IDs: cyc}
	}
	return order, nil
}
