package project

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Backlog and sprints (FR-407, FR-408, ADR 0019).
//
//   - Backlog items are stories, tasks and bugs (subtasks travel with their
//     parent; phases, epics, features and milestones are containers). The
//     product backlog is ordered by backlog_rank across the project.
//   - A sprint is planned, then active (at most one per project), then
//     closed. Starting freezes the committed points and hours; closing
//     freezes the completed ones and moves unfinished items to a planned
//     sprint or back to the backlog.
//   - An item is finished when its status is in a done board column
//     (default: "done").
//   - The project's managers create, start, close and delete sprints;
//     members with write access plan items into sprints and order the backlog.

// backlogTypes are the item types that are planned into sprints.
var backlogTypes = []string{"story", "task", "bug"}

// Sprint is a time box with its live and frozen totals.
type Sprint struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Goal            *string    `json:"goal"`
	StartDate       string     `json:"start_date"`
	EndDate         string     `json:"end_date"`
	State           string     `json:"state"` // planned, active, closed
	CapacityPoints  *float64   `json:"capacity_points"`
	CapacityHours   *float64   `json:"capacity_hours"`
	CommittedPoints *float64   `json:"committed_points"` // frozen at start
	CommittedHours  *float64   `json:"committed_hours"`
	CompletedPoints *float64   `json:"completed_points"` // frozen at close
	CompletedHours  *float64   `json:"completed_hours"`
	StartedAt       *time.Time `json:"started_at"`
	ClosedAt        *time.Time `json:"closed_at"`
	// Live figures over the items in the sprint now.
	Items      int     `json:"items"`
	DoneItems  int     `json:"done_items"`
	Points     float64 `json:"points"`
	DonePoints float64 `json:"done_points"`
	Hours      float64 `json:"hours"`     // estimate hours
	Remaining  float64 `json:"remaining"` // remaining hours of unfinished items
}

type SprintCreate struct {
	Name           string   `json:"name"`
	Goal           *string  `json:"goal"`
	StartDate      string   `json:"start_date"`
	EndDate        string   `json:"end_date"`
	CapacityPoints *float64 `json:"capacity_points"`
	CapacityHours  *float64 `json:"capacity_hours"`
}

type SprintPatch struct {
	Name           Opt[string]  `json:"name"`
	Goal           Opt[string]  `json:"goal"`
	StartDate      Opt[string]  `json:"start_date"`
	EndDate        Opt[string]  `json:"end_date"`
	CapacityPoints Opt[float64] `json:"capacity_points"`
	CapacityHours  Opt[float64] `json:"capacity_hours"`
}

// SprintClose says where the unfinished items go: a planned sprint of the
// project, or the backlog when nil.
type SprintClose struct {
	MoveTo *string `json:"move_to"`
}

// SprintCloseResult reports a closed sprint and how many items moved.
type SprintCloseResult struct {
	Sprint Sprint `json:"sprint"`
	Moved  int    `json:"moved"`
}

// BacklogItem is one plannable work item.
type BacklogItem struct {
	ID             string   `json:"id"`
	Key            string   `json:"key"`
	Type           string   `json:"type"`
	Title          string   `json:"title"`
	Status         string   `json:"status"`
	StatusName     string   `json:"status_name"` // its board column
	Priority       int      `json:"priority"`
	StoryPoints    *float64 `json:"story_points"`
	EstimateHours  *float64 `json:"estimate_hours"`
	RemainingHours *float64 `json:"remaining_hours"`
	AssigneeID     *string  `json:"assignee_id"`
	Assignee       *string  `json:"assignee"`
	// Epic is the nearest epic or feature above the item, for grouping.
	EpicID    *string   `json:"epic_id"`
	EpicKey   *string   `json:"epic_key"`
	EpicTitle *string   `json:"epic_title"`
	SprintID  *string   `json:"sprint_id"`
	Done      bool      `json:"done"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SprintItems is a sprint with its items in backlog order.
type SprintItems struct {
	Sprint
	Entries []BacklogItem `json:"entries"`
}

// Backlog is the planning view: open sprints (active first) and the backlog.
type Backlog struct {
	ProjectKey   string        `json:"project_key"`
	DoneStatuses []string      `json:"done_statuses"`
	Sprints      []SprintItems `json:"sprints"`
	Backlog      []BacklogItem `json:"backlog"`
}

// BacklogMove puts items into a sprint (or the backlog when SprintID is
// nil) and places them, in the given order, before Before (at the end when
// nil) in the backlog order.
type BacklogMove struct {
	IDs      []string `json:"ids"`
	SprintID *string  `json:"sprint_id"`
	Before   *string  `json:"before"`
}

// doneStatuses returns the statuses that count as finished in a project:
// those of its done board columns (FR-409), else "done".
func doneStatuses(ctx context.Context, tx pgx.Tx, projectID string) (map[string]bool, error) {
	cols, err := boardColumns(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, c := range cols {
		if c.Category == "done" {
			out[c.Status] = true
		}
	}
	return out, nil
}

// StatusNames maps a project's status codes to their board column names.
type StatusNames map[string]string

// Of names a status; one without a column keeps its code.
func (n StatusNames) Of(status string) string {
	if v, ok := n[status]; ok {
		return v
	}
	return status
}

func statusNames(ctx context.Context, tx pgx.Tx, projectID string) (StatusNames, error) {
	cols, err := boardColumns(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	out := StatusNames{}
	for _, c := range cols {
		out[c.Status] = c.Name
	}
	return out, nil
}

// StatusNames returns the status names of a project the caller can see.
func (s *Service) StatusNames(ctx context.Context, a Actor, projectKey string) (StatusNames, error) {
	var out StatusNames
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		out, err = statusNames(ctx, tx, p.ID)
		return err
	})
	return out, err
}

func setKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

const sprintCols = `s.id, s.name, s.goal, to_char(s.start_date, 'YYYY-MM-DD'), to_char(s.end_date, 'YYYY-MM-DD'), s.state,
	s.capacity_points::float8, s.capacity_hours::float8, s.committed_points::float8, s.committed_hours::float8,
	s.completed_points::float8, s.completed_hours::float8, s.started_at, s.closed_at`

func scanSprint(row pgx.Row, extra ...any) (Sprint, error) {
	var s Sprint
	dst := append([]any{&s.ID, &s.Name, &s.Goal, &s.StartDate, &s.EndDate, &s.State,
		&s.CapacityPoints, &s.CapacityHours, &s.CommittedPoints, &s.CommittedHours,
		&s.CompletedPoints, &s.CompletedHours, &s.StartedAt, &s.ClosedAt}, extra...)
	err := row.Scan(dst...)
	return s, err
}

// getSprint loads a sprint and its project id, with live totals.
func getSprint(ctx context.Context, tx pgx.Tx, id string, forUpdate bool) (Sprint, string, error) {
	if !uuidRe.MatchString(id) {
		return Sprint{}, "", apperr.NotFound("sprint")
	}
	q := `SELECT ` + sprintCols + `, s.project_id FROM sprint s WHERE s.id = $1`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	var projectID string
	s, err := scanSprint(tx.QueryRow(ctx, q, id), &projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, "", apperr.NotFound("sprint")
	}
	if err != nil {
		return s, "", err
	}
	done, err := doneStatuses(ctx, tx, projectID)
	if err != nil {
		return s, "", err
	}
	all, err := sprintTotals(ctx, tx, projectID, done)
	if err != nil {
		return s, "", err
	}
	s.fill(all[s.ID])
	return s, projectID, nil
}

type sprintSum struct {
	items, doneItems                   int
	points, donePoints, hours, doneHrs float64
	remaining                          float64
}

func (s *Sprint) fill(t sprintSum) {
	s.Items, s.DoneItems = t.items, t.doneItems
	s.Points, s.DonePoints = round2(t.points), round2(t.donePoints)
	s.Hours, s.Remaining = round2(t.hours), round2(t.remaining)
}

// sprintTotals sums the live items of every sprint of a project.
func sprintTotals(ctx context.Context, tx pgx.Tx, projectID string, done map[string]bool) (map[string]sprintSum, error) {
	rows, err := tx.Query(ctx, `SELECT sprint_id, status, coalesce(story_points, 0)::float8,
			coalesce(estimate_hours, 0)::float8, coalesce(remaining_hours, estimate_hours, 0)::float8
		FROM work_item WHERE project_id = $1 AND sprint_id IS NOT NULL AND deleted_at IS NULL`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]sprintSum{}
	for rows.Next() {
		var id, status string
		var pts, est, rem float64
		if err := rows.Scan(&id, &status, &pts, &est, &rem); err != nil {
			return nil, err
		}
		t := out[id]
		t.items++
		t.points += pts
		t.hours += est
		if done[status] {
			t.doneItems++
			t.donePoints += pts
			t.doneHrs += est
		} else {
			t.remaining += rem
		}
		out[id] = t
	}
	return out, rows.Err()
}

func listSprints(ctx context.Context, tx pgx.Tx, projectID string) ([]Sprint, error) {
	done, err := doneStatuses(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	totals, err := sprintTotals(ctx, tx, projectID, done)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT `+sprintCols+` FROM sprint s WHERE s.project_id = $1
		ORDER BY CASE s.state WHEN 'active' THEN 0 WHEN 'planned' THEN 1 ELSE 2 END,
			CASE WHEN s.state = 'closed' THEN NULL ELSE s.start_date END, s.start_date DESC, s.created_at, s.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Sprint{}
	for rows.Next() {
		s, err := scanSprint(rows)
		if err != nil {
			return nil, err
		}
		s.fill(totals[s.ID])
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListSprints returns the project's sprints: active, planned (by start),
// then closed (newest first).
func (s *Service) ListSprints(ctx context.Context, a Actor, projectKey string) ([]Sprint, error) {
	var out []Sprint
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		out, err = listSprints(ctx, tx, p.ID)
		return err
	})
	return out, err
}

func validSprintName(n string) (string, error) {
	n = trimmed(n)
	if n == "" || len(n) > 200 {
		return "", apperr.Invalid("name", "required, at most 200 characters")
	}
	return n, nil
}

func checkSprintCapacity(field string, v *float64) error {
	if v != nil && (*v < 0 || *v > 99999999) {
		return apperr.Invalid(field, "must be between 0 and 99999999")
	}
	return nil
}

// manageSprints checks that the actor manages a writable project.
func manageSprints(ctx context.Context, tx pgx.Tx, a Actor, projectID string) error {
	if err := requireFor(ctx, tx, a, projectID, AccessManage, "sprint"); err != nil {
		return err
	}
	return writableProject(ctx, tx, projectID)
}

// CreateSprint plans a sprint (project managers).
func (s *Service) CreateSprint(ctx context.Context, a Actor, projectKey string, in SprintCreate) (Sprint, error) {
	name, err := validSprintName(in.Name)
	if err != nil {
		return Sprint{}, err
	}
	for f, d := range map[string]*string{"start_date": &in.StartDate, "end_date": &in.EndDate} {
		if *d == "" {
			return Sprint{}, apperr.Invalid(f, "required")
		}
		if err := checkDate(f, d); err != nil {
			return Sprint{}, err
		}
	}
	if in.EndDate < in.StartDate {
		return Sprint{}, apperr.Invalid("end_date", "must not be before start_date")
	}
	if err := checkSprintCapacity("capacity_points", in.CapacityPoints); err != nil {
		return Sprint{}, err
	}
	if err := checkSprintCapacity("capacity_hours", in.CapacityHours); err != nil {
		return Sprint{}, err
	}
	var out Sprint
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := getProject(ctx, tx, projectKey)
		if err != nil {
			return err
		}
		if err := manageSprints(ctx, tx, a, p.ID); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO sprint (tenant_id, project_id, name, goal, start_date, end_date,
				capacity_points, capacity_hours)
			VALUES (app.current_tenant(), $1, $2, $3, $4::date, $5::date, $6, $7) RETURNING id`,
			p.ID, name, nullIfBlank(in.Goal), in.StartDate, in.EndDate, in.CapacityPoints, in.CapacityHours).Scan(&id); err != nil {
			return mapDBError(err)
		}
		if out, _, err = getSprint(ctx, tx, id, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "sprint", out.ID, "create", nil, out)
	})
	return out, err
}

// UpdateSprint changes a planned or active sprint (project managers).
func (s *Service) UpdateSprint(ctx context.Context, a Actor, id string, in SprintPatch) (Sprint, error) {
	var out Sprint
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, projectID, err := getSprint(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := manageSprints(ctx, tx, a, projectID); err != nil {
			return err
		}
		if before.State == "closed" {
			return apperr.Conflict("sprint_closed", "a closed sprint cannot change")
		}
		u := &update{}
		if in.Name.Set {
			n, err := validSprintName(in.Name.V)
			if err != nil || !in.Name.Valid {
				return apperr.Invalid("name", "required, at most 200 characters")
			}
			u.set("name", "", n)
		}
		if in.Goal.Set {
			u.set("goal", "", nullIfBlank(ptrOf(in.Goal)))
		}
		start, end := before.StartDate, before.EndDate
		for _, d := range []struct {
			col string
			o   Opt[string]
			v   *string
		}{{"start_date", in.StartDate, &start}, {"end_date", in.EndDate, &end}} {
			if !d.o.Set {
				continue
			}
			if !d.o.Valid {
				return apperr.Invalid(d.col, "required")
			}
			if err := checkDate(d.col, &d.o.V); err != nil {
				return err
			}
			*d.v = d.o.V
			u.set(d.col, "::date", d.o.V)
		}
		if end < start {
			return apperr.Invalid("end_date", "must not be before start_date")
		}
		for _, c := range []struct {
			col string
			o   Opt[float64]
		}{{"capacity_points", in.CapacityPoints}, {"capacity_hours", in.CapacityHours}} {
			if !c.o.Set {
				continue
			}
			if err := checkSprintCapacity(c.col, ptrOf(c.o)); err != nil {
				return err
			}
			u.set(c.col, "::numeric", c.o.arg())
		}
		if len(u.sets) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE sprint SET `+u.clause()+` WHERE id = `+u.bind(before.ID), u.args...); err != nil {
				return mapDBError(err)
			}
		}
		if out, _, err = getSprint(ctx, tx, before.ID, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "sprint", out.ID, "update", before, out)
	})
	return out, err
}

// DeleteSprint removes a planned sprint; its items go back to the backlog.
func (s *Service) DeleteSprint(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		sp, projectID, err := getSprint(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := manageSprints(ctx, tx, a, projectID); err != nil {
			return err
		}
		if sp.State != "planned" {
			return apperr.Conflict("sprint_not_planned", "only a planned sprint can be deleted; close it instead")
		}
		if _, err := tx.Exec(ctx, `UPDATE work_item SET sprint_id = NULL, updated_at = now() WHERE sprint_id = $1`, sp.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sprint WHERE id = $1`, sp.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "sprint", sp.ID, "delete", sp, nil)
	})
}

// StartSprint makes a planned sprint active and freezes what it committed to.
func (s *Service) StartSprint(ctx context.Context, a Actor, id string) (Sprint, error) {
	var out Sprint
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, projectID, err := getSprint(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := manageSprints(ctx, tx, a, projectID); err != nil {
			return err
		}
		if before.State != "planned" {
			return apperr.Conflict("sprint_not_planned", "only a planned sprint can start")
		}
		var active bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sprint WHERE project_id = $1 AND state = 'active')`,
			projectID).Scan(&active); err != nil {
			return err
		}
		if active {
			return apperr.Conflict("sprint_active", "close the active sprint first")
		}
		if _, err := tx.Exec(ctx, `UPDATE sprint SET state = 'active', started_at = now(),
			committed_points = $2, committed_hours = $3 WHERE id = $1`, before.ID, before.Points, before.Hours); err != nil {
			return mapDBError(err)
		}
		if err := snapshotActiveSprint(ctx, tx, projectID); err != nil {
			return err
		}
		if out, _, err = getSprint(ctx, tx, before.ID, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "sprint", out.ID, "start", before, out)
	})
	return out, err
}

// CloseSprint closes the active sprint, freezes what it completed and moves
// its unfinished items to a planned sprint or the backlog.
func (s *Service) CloseSprint(ctx context.Context, a Actor, id string, in SprintClose) (SprintCloseResult, error) {
	var out SprintCloseResult
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, projectID, err := getSprint(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := manageSprints(ctx, tx, a, projectID); err != nil {
			return err
		}
		if before.State != "active" {
			return apperr.Conflict("sprint_not_active", "only the active sprint can close")
		}
		var target any
		if in.MoveTo != nil {
			to, toProject, err := getSprint(ctx, tx, *in.MoveTo, false)
			if err != nil || toProject != projectID || to.State != "planned" {
				return apperr.Invalid("move_to", "must be a planned sprint of this project")
			}
			target = to.ID
		}
		// The last point of the burn-down: the sprint as it ends.
		if err := snapshotActiveSprint(ctx, tx, projectID); err != nil {
			return err
		}
		done, err := doneStatuses(ctx, tx, projectID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE work_item SET sprint_id = $2, updated_at = now()
			WHERE sprint_id = $1 AND deleted_at IS NULL AND NOT (status = ANY($3::text[]))`, before.ID, target, setKeys(done))
		if err != nil {
			return err
		}
		out.Moved = int(tag.RowsAffected())
		var doneHours float64
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(estimate_hours), 0)::float8 FROM work_item
			WHERE sprint_id = $1 AND deleted_at IS NULL`, before.ID).Scan(&doneHours); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sprint SET state = 'closed', closed_at = now(),
			completed_points = $2, completed_hours = $3 WHERE id = $1`, before.ID, before.DonePoints, doneHours); err != nil {
			return mapDBError(err)
		}
		if out.Sprint, _, err = getSprint(ctx, tx, before.ID, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "sprint", before.ID, "close", before, out)
	})
	return out, err
}

const backlogCols = `w.id, p.key || '-' || w.seq, w.item_type, w.title, w.status, w.priority,
	w.story_points::float8, w.estimate_hours::float8, w.remaining_hours::float8, w.assignee_id, u.display_name,
	e.id, CASE WHEN e.id IS NULL THEN NULL ELSE p.key || '-' || e.seq END, e.title, w.sprint_id, w.updated_at`

// backlogFrom joins each item to its nearest epic or feature ancestor.
const backlogFrom = ` FROM work_item w JOIN project p ON p.id = w.project_id
	LEFT JOIN app_user u ON u.id = w.assignee_id
	LEFT JOIN LATERAL (SELECT a.id, a.seq, a.title FROM work_item a
		WHERE a.project_id = w.project_id AND a.path @> w.path AND a.id <> w.id AND a.deleted_at IS NULL
			AND a.item_type IN ('epic', 'feature')
		ORDER BY nlevel(a.path) DESC LIMIT 1) e ON true`

// loadBacklog reads the plannable items of a project in backlog order:
// rank, then priority, then creation.
func loadBacklog(ctx context.Context, tx pgx.Tx, projectID string, done map[string]bool) ([]BacklogItem, error) {
	names, err := statusNames(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT `+backlogCols+backlogFrom+`
		WHERE w.project_id = $1 AND w.deleted_at IS NULL AND w.item_type = ANY($2::text[])
		ORDER BY w.backlog_rank NULLS LAST, w.priority, w.seq`, projectID, backlogTypes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BacklogItem{}
	for rows.Next() {
		var b BacklogItem
		if err := rows.Scan(&b.ID, &b.Key, &b.Type, &b.Title, &b.Status, &b.Priority, &b.StoryPoints, &b.EstimateHours,
			&b.RemainingHours, &b.AssigneeID, &b.Assignee, &b.EpicID, &b.EpicKey, &b.EpicTitle, &b.SprintID, &b.UpdatedAt); err != nil {
			return nil, err
		}
		b.Done, b.StatusName = done[b.Status], names.Of(b.Status)
		out = append(out, b)
	}
	return out, rows.Err()
}

// ProjectBacklog returns the open sprints with their items and the backlog
// (unfinished items in no sprint).
func (s *Service) ProjectBacklog(ctx context.Context, a Actor, projectKey string) (Backlog, error) {
	var out Backlog
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		done, err := doneStatuses(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		out = Backlog{ProjectKey: p.Key, DoneStatuses: setKeys(done), Sprints: []SprintItems{}, Backlog: []BacklogItem{}}
		sprints, err := listSprints(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		pos := map[string]int{}
		for _, sp := range sprints {
			if sp.State == "closed" {
				continue
			}
			pos[sp.ID] = len(out.Sprints)
			out.Sprints = append(out.Sprints, SprintItems{Sprint: sp, Entries: []BacklogItem{}})
		}
		items, err := loadBacklog(ctx, tx, p.ID, done)
		if err != nil {
			return err
		}
		for _, it := range items {
			switch {
			case it.SprintID == nil:
				if !it.Done {
					out.Backlog = append(out.Backlog, it)
				}
			default:
				if i, ok := pos[*it.SprintID]; ok {
					out.Sprints[i].Entries = append(out.Sprints[i].Entries, it)
				}
			}
		}
		return nil
	})
	return out, err
}

// reorder places moved ids, in order, before `before` (at the end when "")
// in the current order and returns the new order.
func reorder(current, moved []string, before string) []string {
	skip := make(map[string]bool, len(moved))
	for _, id := range moved {
		skip[id] = true
	}
	out := make([]string, 0, len(current))
	placed := false
	for _, id := range current {
		if id == before && !placed {
			out = append(out, moved...)
			placed = true
		}
		if !skip[id] {
			out = append(out, id)
		}
	}
	if !placed {
		out = append(out, moved...)
	}
	return out
}

// MoveBacklogItems plans items into a sprint (or the backlog) and orders
// them. Needs write access to the project.
func (s *Service) MoveBacklogItems(ctx context.Context, a Actor, projectKey string, in BacklogMove) (Backlog, error) {
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		return Backlog{}, apperr.Invalid("ids", "between 1 and 500 work item ids")
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessWrite)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		if err := checkSprint(ctx, tx, p.ID, in.SprintID); err != nil {
			return err
		}
		done, err := doneStatuses(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		items, err := loadBacklog(ctx, tx, p.ID, done)
		if err != nil {
			return err
		}
		byID := make(map[string]BacklogItem, len(items))
		current := make([]string, len(items))
		for i, it := range items {
			byID[it.ID] = it
			current[i] = it.ID
		}
		seen := map[string]bool{}
		for _, id := range in.IDs {
			if _, ok := byID[id]; !ok || seen[id] {
				return apperr.Invalid("ids", "each must be a distinct story, task or bug of this project")
			}
			seen[id] = true
		}
		before := ""
		if in.Before != nil {
			if _, ok := byID[*in.Before]; !ok || seen[*in.Before] {
				return apperr.Invalid("before", "must be another story, task or bug of this project")
			}
			before = *in.Before
		}
		order := reorder(current, in.IDs, before)
		ranks := make([]float64, len(order))
		for i := range order {
			ranks[i] = float64(i + 1)
		}
		if _, err := tx.Exec(ctx, `UPDATE work_item w SET backlog_rank = o.rank
			FROM unnest($1::uuid[], $2::float8[]) AS o(id, rank) WHERE w.id = o.id`, order, ranks); err != nil {
			return err
		}
		for _, id := range in.IDs {
			it := byID[id]
			if eqPtr(it.SprintID, in.SprintID) {
				continue
			}
			// Subtasks follow their parent into the sprint.
			if _, err := tx.Exec(ctx, `UPDATE work_item SET sprint_id = $2, updated_at = now()
				WHERE (id = $1 OR (parent_id = $1 AND item_type = 'subtask')) AND deleted_at IS NULL`, id, in.SprintID); err != nil {
				return err
			}
			if err := audit(ctx, tx, a, "work_item", id, "plan", map[string]any{"sprint_id": it.SprintID},
				map[string]any{"sprint_id": in.SprintID}); err != nil {
				return err
			}
		}
		return snapshotActiveSprint(ctx, tx, p.ID)
	})
	if err != nil {
		return Backlog{}, err
	}
	return s.ProjectBacklog(ctx, a, projectKey)
}

func eqPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
