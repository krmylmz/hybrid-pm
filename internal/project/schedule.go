package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Scheduling (FR-401..404, FR-307) on top of internal/schedule (CPM).
//
// Leaves of the work breakdown are the scheduled tasks. A summary item
// (one with children) spans its children: its dates roll up (earliest
// start, latest finish), a link to or from a summary applies to all of its
// leaves, and start-no-earlier, finish caps and alap on a summary apply to
// all of its leaves.

// ScheduledItem is one row of a computed schedule.
type ScheduledItem struct {
	ID  string `json:"id"`
	Key string `json:"key"`
	// ProjectKey is set in the multi-project Gantt (FR-410).
	ProjectKey string  `json:"project_key,omitempty"`
	ParentID   *string `json:"parent_id"`
	WBS        string  `json:"wbs"`
	Title      string  `json:"title"`
	Type       string  `json:"type"`
	Summary    bool    `json:"summary"`
	Duration   int     `json:"duration_days"` // working days; summaries: span
	// DurationEstimated: the item has no duration_days, 1 day was assumed.
	DurationEstimated bool     `json:"duration_estimated,omitempty"`
	StartDate         string   `json:"start_date"`  // = early start
	FinishDate        string   `json:"finish_date"` // = early finish
	LateStart         string   `json:"late_start"`
	LateFinish        string   `json:"late_finish"`
	TotalFloat        int      `json:"total_float"` // working days
	Critical          bool     `json:"critical"`
	Deadline          *string  `json:"deadline"`
	Warnings          []string `json:"warnings,omitempty"`
}

// CalendarInfo is the project's working calendar, so a client can snap
// dates and count working days the way the server does (Gantt, FR-401).
type CalendarInfo struct {
	// NonWorkingWeekdays: ISO weekdays, 1 = Monday .. 7 = Sunday.
	NonWorkingWeekdays []int `json:"non_working_weekdays"`
	// Exceptions: date -> working (true) or not (false); they override the week.
	Exceptions map[string]bool `json:"exceptions"`
}

func calendarInfo(cal *schedule.Calendar) *CalendarInfo {
	ci := &CalendarInfo{NonWorkingWeekdays: []int{}, Exceptions: map[string]bool{}}
	for wd := time.Monday; ; wd = (wd + 1) % 7 {
		if cal.NonWorkingWeekdays[wd] {
			iso := int(wd)
			if wd == time.Sunday {
				iso = 7
			}
			ci.NonWorkingWeekdays = append(ci.NonWorkingWeekdays, iso)
		}
		if wd == time.Sunday {
			break
		}
	}
	for d, w := range cal.Exceptions {
		ci.Exceptions[d.String()] = w
	}
	return ci
}

// ScheduleResult is a computed schedule for a project.
type ScheduleResult struct {
	ProjectKey string          `json:"project_key"`
	StartDate  string          `json:"start_date"`
	FinishDate string          `json:"finish_date"` // computed, latest finish
	Items      []ScheduledItem `json:"items"`
	// Saved is true when the dates were written to the work items;
	// Changed counts the items whose dates changed.
	Saved    bool          `json:"saved"`
	Changed  int           `json:"changed"`
	Warning  []string      `json:"warnings,omitempty"`
	Calendar *CalendarInfo `json:"calendar"`
}

// network is the CPM view of a project's work breakdown.
type network struct {
	items     []WorkItem // tree order
	byID      map[string]int
	children  map[string][]string
	leaves    map[string][]string // item id -> its leaf ids (a leaf: itself)
	tasks     []schedule.Task     // leaves, tree order
	taskIdx   map[string]int
	deps      []schedule.Dep
	estimated map[string]bool
}

func buildNetwork(items []WorkItem, deps []Dependency) *network {
	n := &network{
		items: items, byID: map[string]int{}, children: map[string][]string{},
		leaves: map[string][]string{}, taskIdx: map[string]int{}, estimated: map[string]bool{},
	}
	for i, w := range items {
		n.byID[w.ID] = i
		if w.ParentID != nil {
			n.children[*w.ParentID] = append(n.children[*w.ParentID], w.ID)
		}
	}
	// items are in tree order (parents before children), so walking it
	// backwards sees every child before its parent.
	for i := len(items) - 1; i >= 0; i-- {
		w := items[i]
		kids := n.children[w.ID]
		if len(kids) == 0 {
			n.leaves[w.ID] = []string{w.ID}
			continue
		}
		for _, k := range kids {
			n.leaves[w.ID] = append(n.leaves[w.ID], n.leaves[k]...)
		}
	}
	for _, w := range items {
		if len(n.children[w.ID]) > 0 {
			continue
		}
		d := 1
		switch {
		case w.Type == "milestone":
			d = 0
		case w.DurationDays != nil:
			d = *w.DurationDays
		default:
			n.estimated[w.ID] = true
		}
		n.taskIdx[w.ID] = len(n.tasks)
		n.tasks = append(n.tasks, schedule.Task{ID: w.ID, Duration: d})
	}
	// Several links may map onto one leaf pair; the engine takes the
	// strongest (forward pass uses the max over all predecessors).
	for _, d := range deps {
		for _, p := range n.leaves[d.PredecessorID] {
			for _, s := range n.leaves[d.SuccessorID] {
				if p == s {
					continue
				}
				n.deps = append(n.deps, schedule.Dep{Pred: p, Succ: s, Type: schedule.DepType(d.Type), Lag: d.LagDays})
			}
		}
	}
	return n
}

func (n *network) key(id string) string {
	if i, ok := n.byID[id]; ok {
		return n.items[i].Key
	}
	return id
}

// cycleError turns the engine's cycle error into a 409 naming item keys.
func (n *network) cycleError(err error) error {
	var ce *schedule.CycleError
	if !errors.As(err, &ce) {
		return err
	}
	keys := make([]string, 0, len(ce.IDs))
	for _, id := range ce.IDs {
		keys = append(keys, n.key(id))
	}
	return apperr.Conflict("dependency_cycle", "dependencies form a cycle among "+strings.Join(keys, ", "))
}

// loadCalendar builds the working calendar of a project: its calendar
// (with parents; a child's exceptions win), else the tenant's default
// calendar (ADR 0024), else Monday–Friday.
func loadCalendar(ctx context.Context, tx pgx.Tx, calendarID *string) (*schedule.Calendar, error) {
	cal := schedule.StandardCalendar()
	if calendarID == nil {
		var def string
		err := tx.QueryRow(ctx, `SELECT id FROM calendar WHERE is_default`).Scan(&def)
		if errors.Is(err, pgx.ErrNoRows) {
			return cal, nil
		}
		if err != nil {
			return nil, err
		}
		calendarID = &def
	}
	// Chain from the project's calendar up to the root.
	var chain []string
	var workingDays []int16
	for id, depth := *calendarID, 0; id != ""; depth++ {
		if depth > 20 {
			return nil, apperr.Invalid("calendar_id", "calendar parent chain is too deep or cyclic")
		}
		var parent *string
		var days []int16
		if err := tx.QueryRow(ctx, `SELECT parent_id, working_days FROM calendar WHERE id = $1`, id).
			Scan(&parent, &days); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, apperr.Invalid("calendar_id", "project calendar not found")
			}
			return nil, err
		}
		if depth == 0 {
			workingDays = days // the weekly pattern is the project calendar's own
		}
		chain = append(chain, id)
		id = ""
		if parent != nil {
			id = *parent
		}
	}
	cal.NonWorkingWeekdays = map[time.Weekday]bool{}
	for wd := time.Sunday; wd <= time.Saturday; wd++ {
		iso := int16(wd)
		if wd == time.Sunday {
			iso = 7
		}
		if !slices.Contains(workingDays, iso) {
			cal.NonWorkingWeekdays[wd] = true
		}
	}
	// Apply exceptions root first, so nearer calendars override.
	for i := len(chain) - 1; i >= 0; i-- {
		rows, err := tx.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD'), is_working FROM calendar_exception
			WHERE calendar_id = $1`, chain[i])
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var ds string
			var working bool
			if err := rows.Scan(&ds, &working); err != nil {
				rows.Close()
				return nil, err
			}
			d, err := schedule.ParseDay(ds)
			if err != nil {
				rows.Close()
				return nil, err
			}
			cal.Exceptions[d] = working
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if len(cal.NonWorkingWeekdays) == 7 {
		return nil, apperr.Invalid("calendar_id", "project calendar has no working weekdays")
	}
	return cal, nil
}

// Schedule computes the project's schedule (forward and backward pass,
// float, critical path). With save it writes start_date and finish_date of
// every item; otherwise it only returns the result (preview).
func (s *Service) Schedule(ctx context.Context, a Actor, projectKey string, save bool) (ScheduleResult, error) {
	var out ScheduleResult
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		need := AccessRead
		if save {
			need = AccessManage // rewrites the dates of every item
		}
		p, err := projectFor(ctx, tx, a, projectKey, need)
		if err != nil {
			return err
		}
		if save {
			if err := writableProject(ctx, tx, p.ID); err != nil {
				return err
			}
		}
		out, _, _, err = planOf(ctx, tx, p)
		if err != nil || !save {
			return err
		}
		ids := make([]string, len(out.Items))
		starts := make([]string, len(out.Items))
		finishes := make([]string, len(out.Items))
		for i, it := range out.Items {
			ids[i], starts[i], finishes[i] = it.ID, it.StartDate, it.FinishDate
		}
		tag, err := tx.Exec(ctx, `
			UPDATE work_item w SET start_date = v.s, finish_date = v.f, updated_at = now()
			FROM unnest($1::uuid[], $2::date[], $3::date[]) AS v(id, s, f)
			WHERE w.id = v.id AND (w.start_date IS DISTINCT FROM v.s OR w.finish_date IS DISTINCT FROM v.f)`,
			ids, starts, finishes)
		if err != nil {
			return err
		}
		out.Saved, out.Changed = true, int(tag.RowsAffected())
		return audit(ctx, tx, a, "project", p.ID, "schedule", nil, map[string]any{
			"finish_date": out.FinishDate, "changed": out.Changed, "items": len(out.Items)})
	})
	return out, err
}

// planOf computes the project's current plan (as GET /schedule previews it)
// and returns the calendar and work items it was computed from.
func planOf(ctx context.Context, tx pgx.Tx, p Project) (ScheduleResult, *schedule.Calendar, []WorkItem, error) {
	if p.StartDate == nil {
		return ScheduleResult{}, nil, nil, apperr.Invalid("start_date", "set the project start date before scheduling")
	}
	start, err := schedule.ParseDay(*p.StartDate)
	if err != nil {
		return ScheduleResult{}, nil, nil, err
	}
	var calendarID *string
	if err := tx.QueryRow(ctx, `SELECT calendar_id FROM project WHERE id = $1`, p.ID).Scan(&calendarID); err != nil {
		return ScheduleResult{}, nil, nil, err
	}
	cal, err := loadCalendar(ctx, tx, calendarID)
	if err != nil {
		return ScheduleResult{}, nil, nil, err
	}
	items, err := loadTree(ctx, tx, p.ID)
	if err != nil {
		return ScheduleResult{}, nil, nil, err
	}
	deps, err := loadDeps(ctx, tx, p.ID)
	if err != nil {
		return ScheduleResult{}, nil, nil, err
	}
	out, err := computeSchedule(p, start, cal, items, deps)
	return out, cal, items, err
}

// computeSchedule is the pure part of Schedule.
func computeSchedule(p Project, start schedule.Day, cal *schedule.Calendar, items []WorkItem, deps []Dependency) (ScheduleResult, error) {
	out := ScheduleResult{ProjectKey: p.Key, StartDate: start.String(), Items: []ScheduledItem{}, Calendar: calendarInfo(cal)}
	if len(items) == 0 {
		out.FinishDate = out.StartDate
		return out, nil
	}
	n := buildNetwork(items, deps)

	// Constraints (as in MS Project). Start-no-earlier (snet, mso), the
	// finish cap (fnlt, mfo) and alap also apply to all leaves under a
	// summary; finish-no-earlier and the start cap only to the item's own
	// bar. Must-start/finish-on are a floor plus a cap: when the network
	// pushes them later the item gets negative float and a warning.
	type bounds struct {
		notBefore, finishNotBefore, startNotAfter, finishNotAfter *schedule.Day
		alap                                                       bool
	}
	cons := map[string]bounds{}
	later := func(a *schedule.Day, b schedule.Day) *schedule.Day {
		if a == nil || b > *a {
			return &b
		}
		return a
	}
	earlier := func(a *schedule.Day, b schedule.Day) *schedule.Day {
		if a == nil || b < *a {
			return &b
		}
		return a
	}
	for _, w := range items { // tree order: parents first
		var b bounds
		if w.ParentID != nil {
			pb := cons[*w.ParentID]
			b.notBefore, b.finishNotAfter, b.alap = pb.notBefore, pb.finishNotAfter, pb.alap
		}
		if w.ConstraintType == "alap" {
			b.alap = true
		}
		if w.ConstraintDate != nil {
			d, err := schedule.ParseDay(*w.ConstraintDate)
			if err != nil {
				return out, err
			}
			switch w.ConstraintType {
			case "start_no_earlier_than":
				b.notBefore = later(b.notBefore, d)
			case "must_start_on":
				b.notBefore, b.startNotAfter = later(b.notBefore, d), earlier(b.startNotAfter, d)
			case "start_no_later_than":
				b.startNotAfter = earlier(b.startNotAfter, d)
			case "finish_no_earlier_than":
				b.finishNotBefore = later(b.finishNotBefore, d)
			case "must_finish_on":
				b.finishNotBefore, b.finishNotAfter = later(b.finishNotBefore, d), earlier(b.finishNotAfter, d)
			case "finish_no_later_than":
				b.finishNotAfter = earlier(b.finishNotAfter, d)
			}
		}
		cons[w.ID] = b
	}
	for i := range n.tasks {
		if b, ok := cons[n.tasks[i].ID]; ok {
			n.tasks[i].NotBefore, n.tasks[i].FinishNotBefore = b.notBefore, b.finishNotBefore
			n.tasks[i].StartNotAfter, n.tasks[i].FinishNotAfter = b.startNotAfter, b.finishNotAfter
			n.tasks[i].ALAP = b.alap
		}
	}

	// Links from other projects (FR-208): the predecessor's saved date
	// becomes a zero-length task that only pushes its successors here.
	extWarn := map[string][]string{}
	tasks, edges := n.tasks, n.deps
	extSeen := map[string]bool{}
	for _, d := range deps {
		if _, here := n.byID[d.SuccessorID]; !d.External || !here {
			continue // inside the project, or outgoing: the other project schedules it
		}
		if d.PredecessorFinish == nil {
			extWarn[d.SuccessorID] = append(extWarn[d.SuccessorID],
				"predecessor "+d.PredecessorKey+" in "+d.PredecessorProject+" has no date yet; save that project's schedule")
			continue
		}
		at, err := schedule.ParseDay(*d.PredecessorFinish)
		if err != nil {
			return out, err
		}
		ext := "ext:" + d.PredecessorID
		if !extSeen[ext] {
			extSeen[ext] = true
			tasks = append(tasks, schedule.Task{ID: ext, Duration: 0, NotBefore: &at})
		}
		for _, s := range n.leaves[d.SuccessorID] {
			edges = append(edges, schedule.Dep{Pred: ext, Succ: s, Type: schedule.DepType(d.Type), Lag: d.LagDays})
		}
	}

	res, err := schedule.Run(schedule.Input{ProjectStart: start, Calendar: cal, Tasks: tasks, Deps: edges})
	if err != nil {
		return out, n.cycleError(err)
	}

	// Roll results up: leaves from the engine, summaries from their leaves.
	type span struct {
		es, ef, ls, lf schedule.Day
		float          int
		critical       bool
	}
	spans := make(map[string]span, len(items))
	var finish schedule.Day
	for i := len(items) - 1; i >= 0; i-- {
		w := items[i]
		if r, ok := res[w.ID]; ok && len(n.children[w.ID]) == 0 {
			spans[w.ID] = span{r.EarlyStart, r.EarlyFinish, r.LateStart, r.LateFinish, r.TotalFloat, r.Critical}
			finish = max(finish, r.EarlyFinish)
			continue
		}
		var sp span
		for j, k := range n.children[w.ID] {
			c := spans[k]
			if j == 0 {
				sp = c
				continue
			}
			sp.es, sp.ef = min(sp.es, c.es), max(sp.ef, c.ef)
			sp.ls, sp.lf = min(sp.ls, c.ls), max(sp.lf, c.lf)
			sp.float = min(sp.float, c.float)
			sp.critical = sp.critical || c.critical
		}
		spans[w.ID] = sp
	}
	out.FinishDate = finish.String()
	if p.FinishDate != nil && out.FinishDate > *p.FinishDate {
		out.Warning = append(out.Warning, fmt.Sprintf("computed finish %s is after the project finish date %s", out.FinishDate, *p.FinishDate))
	}

	for _, w := range items {
		sp := spans[w.ID]
		it := ScheduledItem{
			ID: w.ID, Key: w.Key, ParentID: w.ParentID, WBS: w.WBS, Title: w.Title, Type: w.Type, Deadline: w.Deadline,
			Summary:   len(n.children[w.ID]) > 0,
			StartDate: sp.es.String(), FinishDate: sp.ef.String(),
			LateStart: sp.ls.String(), LateFinish: sp.lf.String(),
			TotalFloat: sp.float, Critical: sp.critical,
			DurationEstimated: n.estimated[w.ID],
		}
		if idx, ok := n.taskIdx[w.ID]; ok {
			it.Duration = n.tasks[idx].Duration
		} else {
			it.Duration = cal.WorkingDaysBetween(sp.es, sp.ef) + 1
		}
		if w.ConstraintDate != nil {
			switch w.ConstraintType {
			case "must_start_on":
				if it.StartDate != *w.ConstraintDate {
					it.Warnings = append(it.Warnings, "must_start_on "+*w.ConstraintDate+" not met: dependencies push the start to "+it.StartDate)
				}
			case "must_finish_on":
				if it.FinishDate != *w.ConstraintDate {
					it.Warnings = append(it.Warnings, "must_finish_on "+*w.ConstraintDate+" not met: the finish is "+it.FinishDate)
				}
			case "start_no_later_than":
				if it.StartDate > *w.ConstraintDate {
					it.Warnings = append(it.Warnings, "start_no_later_than "+*w.ConstraintDate+" missed: the start is "+it.StartDate)
				}
			case "finish_no_earlier_than":
				if it.FinishDate < *w.ConstraintDate {
					it.Warnings = append(it.Warnings, "finish_no_earlier_than "+*w.ConstraintDate+" not met: the finish is "+it.FinishDate)
				}
			case "finish_no_later_than":
				if it.FinishDate > *w.ConstraintDate {
					it.Warnings = append(it.Warnings, "finish_no_later_than "+*w.ConstraintDate+" missed")
				}
			}
		}
		it.Warnings = append(it.Warnings, extWarn[w.ID]...)
		if w.Deadline != nil && it.FinishDate > *w.Deadline {
			it.Warnings = append(it.Warnings, "finishes after its deadline "+*w.Deadline)
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}
