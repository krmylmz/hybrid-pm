package project

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Multi-project Gantt (FR-410, ADR 0015): several projects' plans in one
// read-only view, for a program or portfolio or any chosen set. Each
// project is the current preview (as its own Gantt shows it) under a
// summary row for the project; links between the shown projects are drawn
// as ordinary links.

// Limits keep one response within the Gantt's tested size (5,000 rows
// open in about half a second).
const (
	maxGanttProjects = 50
	maxGanttItems    = 20000
)

// MultiProject is one project in a multi-project Gantt.
type MultiProject struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	StartDate  string   `json:"start_date"`
	FinishDate string   `json:"finish_date"`
	Items      int      `json:"items"`
	Warnings   []string `json:"warnings,omitempty"`
}

// MultiGantt is the combined plan. Items are in display order: each
// project's summary row (type "project", id = project id) and then its
// items with their WBS prefixed by the project's position.
type MultiGantt struct {
	StartDate    string          `json:"start_date"`
	FinishDate   string          `json:"finish_date"`
	Projects     []MultiProject  `json:"projects"`
	Items        []ScheduledItem `json:"items"`
	Dependencies []Dependency    `json:"dependencies"`
	Calendar     *CalendarInfo   `json:"calendar"`
	Warnings     []string        `json:"warnings,omitempty"`
}

// MultiGanttFilter picks the projects: Keys, else every live project of a
// portfolio or program (and its programs), else every live project the
// caller can see.
type MultiGanttFilter struct {
	Keys        []string
	PortfolioID string
}

// MultiGantt computes the combined plan of the projects the filter picks.
// Projects the caller cannot see are left out (named keys: 404).
func (s *Service) MultiGantt(ctx context.Context, a Actor, f MultiGanttFilter) (MultiGantt, error) {
	out := MultiGantt{Projects: []MultiProject{}, Items: []ScheduledItem{}, Dependencies: []Dependency{}}
	if len(f.Keys) > maxGanttProjects {
		return out, apperr.Invalid("projects", "at most %d projects", maxGanttProjects)
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		projects, err := ganttProjects(ctx, tx, a, f)
		if err != nil {
			return err
		}
		if len(projects) > maxGanttProjects {
			return apperr.Invalid("projects", "%d projects match; choose at most %d", len(projects), maxGanttProjects)
		}
		var cal *schedule.Calendar
		seenDep := map[string]bool{}
		var lo, hi string
		for _, p := range projects {
			mp := MultiProject{Key: p.Key, Name: p.Name}
			if p.StartDate == nil {
				mp.Warnings = append(mp.Warnings, "no start date: not scheduled")
				out.Projects = append(out.Projects, mp)
				continue
			}
			plan, pcal, _, err := planOf(ctx, tx, p)
			if e, ok := apperr.As(err); ok { // e.g. a cycle: show the project, unscheduled
				mp.Warnings = append(mp.Warnings, e.Error())
				out.Projects = append(out.Projects, mp)
				continue
			}
			if err != nil {
				return err
			}
			if len(out.Items)+len(plan.Items)+1 > maxGanttItems {
				return apperr.Invalid("projects", "more than %d rows; choose fewer projects", maxGanttItems)
			}
			if cal == nil {
				cal = pcal
			}
			mp.StartDate, mp.FinishDate, mp.Items, mp.Warnings = plan.StartDate, plan.FinishDate, len(plan.Items), plan.Warning
			n := strconv.Itoa(len(out.Projects) + 1)
			out.Items = append(out.Items, projectRow(p, n, plan, pcal))
			for _, it := range plan.Items {
				it.ProjectKey = p.Key
				it.WBS = n + "." + it.WBS
				if it.ParentID == nil {
					id := p.ID
					it.ParentID = &id
				}
				out.Items = append(out.Items, it)
			}
			deps, err := loadDeps(ctx, tx, p.ID)
			if err != nil {
				return err
			}
			for _, d := range deps {
				if !seenDep[d.ID] {
					seenDep[d.ID] = true
					out.Dependencies = append(out.Dependencies, d)
				}
			}
			if lo == "" || plan.StartDate < lo {
				lo = plan.StartDate
			}
			hi = max(hi, plan.FinishDate)
			out.Projects = append(out.Projects, mp)
		}
		if cal == nil {
			cal = schedule.StandardCalendar()
		}
		out.StartDate, out.FinishDate, out.Calendar = lo, hi, calendarInfo(cal)
		return nil
	})
	return out, err
}

// projectRow is the summary row of one project: its plan's span; critical
// when any item is.
func projectRow(p Project, wbs string, plan ScheduleResult, cal *schedule.Calendar) ScheduledItem {
	row := ScheduledItem{ID: p.ID, Key: p.Key, ProjectKey: p.Key, WBS: wbs, Title: p.Name, Type: "project", Summary: true,
		StartDate: plan.StartDate, FinishDate: plan.FinishDate, LateStart: plan.StartDate, LateFinish: plan.FinishDate}
	first := true
	for _, it := range plan.Items {
		if it.ParentID != nil {
			continue
		}
		if first || it.StartDate < row.StartDate {
			row.StartDate, row.LateStart = it.StartDate, it.LateStart
		}
		first = false
		row.Critical = row.Critical || it.Critical
	}
	if s, err1 := schedule.ParseDay(row.StartDate); err1 == nil {
		if f, err2 := schedule.ParseDay(row.FinishDate); err2 == nil {
			row.Duration = cal.WorkingDaysBetween(s, f) + 1
		}
	}
	if p.FinishDate != nil {
		d := *p.FinishDate
		row.Deadline = &d
	}
	return row
}

// ganttProjects resolves the filter to projects the caller can read, by key.
func ganttProjects(ctx context.Context, tx pgx.Tx, a Actor, f MultiGanttFilter) ([]Project, error) {
	if len(f.Keys) > 0 {
		out := make([]Project, 0, len(f.Keys))
		seen := map[string]bool{}
		for _, k := range f.Keys {
			if seen[k] {
				continue
			}
			seen[k] = true
			p, err := projectFor(ctx, tx, a, k, AccessRead)
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
		return out, nil
	}
	q := `SELECT ` + projectCols + ` FROM project WHERE archived_at IS NULL`
	var args []any
	if f.PortfolioID != "" {
		if !uuidRe.MatchString(f.PortfolioID) {
			return nil, apperr.NotFound("portfolio")
		}
		var one int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM portfolio WHERE id = $1`, f.PortfolioID).Scan(&one); err != nil {
			return nil, err
		}
		if one == 0 {
			return nil, apperr.NotFound("portfolio")
		}
		q += ` AND portfolio_id IN (WITH RECURSIVE t AS (SELECT id FROM portfolio WHERE id = $1
			UNION SELECT c.id FROM portfolio c JOIN t ON c.parent_id = t.id) SELECT id FROM t)`
		args = append(args, f.PortfolioID)
	}
	rows, err := tx.Query(ctx, q+` ORDER BY start_date NULLS LAST, key`, args...)
	if err != nil {
		return nil, err
	}
	var all []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := all[:0]
	for _, p := range all {
		acc, err := projectAccess(ctx, tx, a, p.ID)
		if err != nil {
			return nil, err
		}
		if acc >= AccessRead {
			p.Access = acc
			out = append(out, p)
		}
	}
	return out, nil
}
