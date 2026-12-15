package project

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Sprint reports (FR-803, ADR 0021): burn-down, burn-up and velocity.
//
//   - Every write that can change the active sprint's items (work item
//     create / update / delete, backlog moves, sprint start and close)
//     rewrites today's sprint_day row (UTC) from the live items, so the
//     chart has one point per day that saw a change; other days carry the
//     previous point.
//   - The ideal line burns the committed points (or hours) down to zero over
//     the working days of the sprint (project calendar).
//   - Velocity: committed vs completed points of the latest closed sprints,
//     average of the last three.
//   - Points and hours are separate series; never converted (ADR 0004).

// SprintDay is one day of a sprint's burn charts.
type SprintDay struct {
	Date        string  `json:"date"`
	Working     bool    `json:"working"`
	IdealPoints float64 `json:"ideal_points"`
	IdealHours  float64 `json:"ideal_hours"`
	// Recorded values; nil before the first snapshot and after today / close.
	ScopePoints     *float64 `json:"scope_points"`
	DonePoints      *float64 `json:"done_points"`
	RemainingPoints *float64 `json:"remaining_points"`
	RemainingHours  *float64 `json:"remaining_hours"`
}

// SprintReport is a sprint's burn-down / burn-up and summary.
type SprintReport struct {
	Sprint      Sprint        `json:"sprint"`
	Days        []SprintDay   `json:"days"`
	AddedPoints float64       `json:"added_points"` // scope change since start
	Items       []BacklogItem `json:"items"`        // items in the sprint now
	Warnings    []string      `json:"warnings,omitempty"`
}

// VelocityPoint is one closed sprint.
type VelocityPoint struct {
	SprintID        string  `json:"sprint_id"`
	Name            string  `json:"name"`
	EndDate         string  `json:"end_date"`
	CommittedPoints float64 `json:"committed_points"`
	CompletedPoints float64 `json:"completed_points"`
	CommittedHours  float64 `json:"committed_hours"`
	CompletedHours  float64 `json:"completed_hours"`
}

// Velocity is a project's sprint velocity.
type Velocity struct {
	ProjectKey string          `json:"project_key"`
	Sprints    []VelocityPoint `json:"sprints"` // oldest first
	// Average completed points of the last three closed sprints.
	Average *float64 `json:"average"`
}

type dayRow struct {
	day                               schedule.Day
	scope, done, scopeHours, remHours float64
}

func today() schedule.Day { return schedule.Day(time.Now().UTC().Unix() / 86400) }

// snapshotActiveSprint rewrites today's row of the project's active sprint.
func snapshotActiveSprint(ctx context.Context, tx pgx.Tx, projectID string) error {
	var sprintID string
	err := tx.QueryRow(ctx, `SELECT id FROM sprint WHERE project_id = $1 AND state = 'active'`, projectID).Scan(&sprintID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	done, err := doneStatuses(ctx, tx, projectID)
	if err != nil {
		return err
	}
	all, err := sprintTotals(ctx, tx, projectID, done)
	if err != nil {
		return err
	}
	t := all[sprintID]
	_, err = tx.Exec(ctx, `INSERT INTO sprint_day (tenant_id, sprint_id, day, scope_points, done_points,
			scope_hours, remaining_hours, scope_items, done_items)
		VALUES (app.current_tenant(), $1, $2::date, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (sprint_id, day) DO UPDATE SET scope_points = excluded.scope_points,
			done_points = excluded.done_points, scope_hours = excluded.scope_hours,
			remaining_hours = excluded.remaining_hours, scope_items = excluded.scope_items,
			done_items = excluded.done_items`,
		sprintID, today().String(), round2(t.points), round2(t.donePoints), round2(t.hours), round2(t.remaining),
		t.items, t.doneItems)
	return err
}

// burnDays is the pure part of the burn charts: the days from start to end
// with the ideal lines and the recorded values carried forward up to last
// (today, or the close day).
func burnDays(cal *schedule.Calendar, start, end, last schedule.Day, committedPts, committedHrs float64, rows []dayRow) []SprintDay {
	out := []SprintDay{}
	j := 0
	var cur *dayRow
	for d := start; d <= end; d++ {
		share := plannedShare(cal, start, end, d)
		sd := SprintDay{Date: d.String(), Working: cal.IsWorking(d),
			IdealPoints: round2(committedPts * (1 - share)), IdealHours: round2(committedHrs * (1 - share))}
		for j < len(rows) && rows[j].day <= d {
			cur = &rows[j]
			j++
		}
		if cur != nil && d <= last {
			scope, done, rem, hrs := cur.scope, cur.done, round2(cur.scope-cur.done), cur.remHours
			sd.ScopePoints, sd.DonePoints, sd.RemainingPoints, sd.RemainingHours = &scope, &done, &rem, &hrs
		}
		out = append(out, sd)
	}
	return out
}

// SprintReport returns a sprint's burn-down / burn-up and its items.
func (s *Service) SprintReport(ctx context.Context, a Actor, id string) (SprintReport, error) {
	var out SprintReport
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		sp, projectID, err := getSprint(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if err := requireFor(ctx, tx, a, projectID, AccessRead, "sprint"); err != nil {
			return err
		}
		out = SprintReport{Sprint: sp, Items: []BacklogItem{}}
		var calendarID *string
		if err := tx.QueryRow(ctx, `SELECT calendar_id FROM project WHERE id = $1`, projectID).Scan(&calendarID); err != nil {
			return err
		}
		cal, err := loadCalendar(ctx, tx, calendarID)
		if err != nil {
			return err
		}
		start, err := schedule.ParseDay(sp.StartDate)
		if err != nil {
			return err
		}
		end, err := schedule.ParseDay(sp.EndDate)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD'), scope_points::float8, done_points::float8,
			scope_hours::float8, remaining_hours::float8 FROM sprint_day WHERE sprint_id = $1 ORDER BY day`, sp.ID)
		if err != nil {
			return err
		}
		var days []dayRow
		for rows.Next() {
			var r dayRow
			var d string
			if err := rows.Scan(&d, &r.scope, &r.done, &r.scopeHours, &r.remHours); err != nil {
				rows.Close()
				return err
			}
			if r.day, err = schedule.ParseDay(d); err != nil {
				rows.Close()
				return err
			}
			days = append(days, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		last := today()
		if sp.ClosedAt != nil {
			last = schedule.Day(sp.ClosedAt.UTC().Unix() / 86400)
		}
		// Days recorded outside the planned dates stretch the chart.
		if len(days) > 0 {
			start = min(start, days[0].day)
			end = max(end, days[len(days)-1].day)
		}
		committedPts, committedHrs := sp.Points, sp.Hours
		if sp.CommittedPoints != nil {
			committedPts = *sp.CommittedPoints
		}
		if sp.CommittedHours != nil {
			committedHrs = *sp.CommittedHours
		}
		switch sp.State {
		case "planned":
			out.Warnings = append(out.Warnings, "the sprint has not started; the chart shows the ideal line only")
		default:
			if len(days) == 0 {
				out.Warnings = append(out.Warnings, "no daily snapshots recorded for this sprint")
			}
			if len(days) > 0 && sp.CommittedPoints != nil {
				out.AddedPoints = round2(days[len(days)-1].scope - *sp.CommittedPoints)
			}
		}
		if sp.State == "planned" {
			last = start - 1
		}
		out.Days = burnDays(cal, start, end, last, committedPts, committedHrs, days)
		done, err := doneStatuses(ctx, tx, projectID)
		if err != nil {
			return err
		}
		all, err := loadBacklog(ctx, tx, projectID, done)
		if err != nil {
			return err
		}
		for _, it := range all {
			if it.SprintID != nil && *it.SprintID == sp.ID {
				out.Items = append(out.Items, it)
			}
		}
		return nil
	})
	return out, err
}

// ProjectVelocity returns the latest ten closed sprints and the average
// completed points of the last three.
func (s *Service) ProjectVelocity(ctx context.Context, a Actor, projectKey string) (Velocity, error) {
	var out Velocity
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		out = Velocity{ProjectKey: p.Key, Sprints: []VelocityPoint{}}
		rows, err := tx.Query(ctx, `SELECT id, name, to_char(end_date, 'YYYY-MM-DD'),
				coalesce(committed_points, 0)::float8, coalesce(completed_points, 0)::float8,
				coalesce(committed_hours, 0)::float8, coalesce(completed_hours, 0)::float8
			FROM (SELECT * FROM sprint WHERE project_id = $1 AND state = 'closed'
				ORDER BY closed_at DESC, end_date DESC LIMIT 10) s
			ORDER BY closed_at, end_date`, p.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v VelocityPoint
			if err := rows.Scan(&v.SprintID, &v.Name, &v.EndDate, &v.CommittedPoints, &v.CompletedPoints,
				&v.CommittedHours, &v.CompletedHours); err != nil {
				return err
			}
			out.Sprints = append(out.Sprints, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if n := len(out.Sprints); n > 0 {
			k := min(3, n)
			sum := 0.0
			for _, v := range out.Sprints[n-k:] {
				sum += v.CompletedPoints
			}
			avg := round2(sum / float64(k))
			out.Average = &avg
		}
		return nil
	})
	return out, err
}
