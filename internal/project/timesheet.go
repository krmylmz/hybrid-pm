package project

import (
	"context"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Timesheet (FR-503, FR-505..507, ADR 0017). People log hours on work
// items per day; the weekly sheet is submitted and a project manager (or
// admin / PMO) approves or rejects each entry. Approved time is locked
// (database trigger) and is the actual cost (AC) of earned value.
//
//   - Time is logged for the caller's own resource, created on first use.
//   - Logging needs write access to the item's project (members, not viewers).
//   - Cost is snapshotted when the hours are entered: the resource's own
//     cost rate valid on the day, else its role's; no rate = no cost (the
//     hours still count). Later rate changes never rewrite it.
//   - At most 24 hours per person and day.

// TimeEntry is hours on one work item and day.
type TimeEntry struct {
	ID            string     `json:"id"`
	WorkItemID    string     `json:"work_item_id"`
	WorkItemKey   string     `json:"work_item_key"`
	WorkItemTitle string     `json:"work_item_title"`
	ProjectKey    string     `json:"project_key"`
	ResourceID    string     `json:"resource_id"`
	Resource      string     `json:"resource"`
	Date          string     `json:"date"`
	Hours         float64    `json:"hours"`
	Note          *string    `json:"note"`
	ActivityType  string     `json:"activity_type"`
	Billable      bool       `json:"billable"`
	Status        string     `json:"status"` // draft, submitted, approved, rejected
	CostRate      *float64   `json:"cost_rate"`
	CostAmount    *float64   `json:"cost_amount"`
	Currency      *string    `json:"currency"`
	SubmittedAt   *time.Time `json:"submitted_at"`
	ApprovedAt    *time.Time `json:"approved_at"`
	ApprovedBy    *string    `json:"approved_by"` // display name
	RejectedNote  *string    `json:"rejected_note"`
	// OvertimeHours: the part of Hours above the person's normal hours
	// that day (ADR 0044); its cost carries the policy's multiplier.
	OvertimeHours float64 `json:"overtime_hours"`
}

type TimeEntryCreate struct {
	WorkItem     string   `json:"work_item"` // id or key (HPM-12)
	Date         string   `json:"date"`
	Hours        *float64 `json:"hours"`
	Note         *string  `json:"note"`
	ActivityType string   `json:"activity_type"` // default development
	Billable     *bool    `json:"billable"`      // default true
}

type TimeEntryPatch struct {
	Hours        Opt[float64] `json:"hours"`
	Note         Opt[string]  `json:"note"`
	ActivityType Opt[string]  `json:"activity_type"`
	Billable     Opt[bool]    `json:"billable"`
}

// TimesheetRow is one work item of the week.
type TimesheetRow struct {
	WorkItemID     string      `json:"work_item_id"`
	Key            string      `json:"key"`
	Title          string      `json:"title"`
	ProjectKey     string      `json:"project_key"`
	ItemStatus     string      `json:"item_status"`
	PlannedHours   *float64    `json:"planned_hours"` // the caller's assignment
	RemainingHours *float64    `json:"remaining_hours"`
	CanWrite       bool        `json:"can_write"`
	Entries        []TimeEntry `json:"entries"`
	// BilledUntil: the project's time up to this day is billed (ADR 0045).
	BilledUntil *string `json:"billed_until"`
}

// Timesheet is the caller's week, Monday to Sunday.
type Timesheet struct {
	WeekStart  string         `json:"week_start"`
	WeekEnd    string         `json:"week_end"`
	ResourceID *string        `json:"resource_id"`
	Rows       []TimesheetRow `json:"rows"`
	DayTotals  []float64      `json:"day_totals"` // Monday first
	Total      float64        `json:"total"`
	// Overtime hours per day (Monday first) and in all (ADR 0044).
	DayOvertime []float64 `json:"day_overtime"`
	Overtime    float64   `json:"overtime"`
	// Counts by entry status.
	Draft     int `json:"draft"`
	Submitted int `json:"submitted"`
	Approved  int `json:"approved"`
	Rejected  int `json:"rejected"`
	// Approvers: who decides the time of each project on the sheet
	// (pilot feedback: where does my submitted time go?).
	Approvers []ProjectApprovers `json:"approvers"`
	// Closed: the day (Monday first) is in a closed month (ADR 0043).
	Closed []bool `json:"closed"`
}

// ProjectApprovers names the people who approve time on one project: its
// project managers, else (no other manager) the tenant's admins and PMO.
type ProjectApprovers struct {
	ProjectKey  string   `json:"project_key"`
	ProjectName string   `json:"project_name"`
	Names       []string `json:"names"`
	// Fallback: no project manager other than the caller, so admins / PMO approve.
	Fallback bool     `json:"fallback"`
	userIDs  []string // notification recipients
}

// SubmitResult is what POST /timesheet/submit answers.
type SubmitResult struct {
	Submitted int                `json:"submitted"`
	Approvers []ProjectApprovers `json:"approvers"` // projects of the submitted entries
}

// approversOf finds who approves time of a project for the caller. Only an
// admin may approve their own time, so the caller is left out unless admin.
func approversOf(ctx context.Context, tx pgx.Tx, a Actor, projectID string) (ProjectApprovers, error) {
	var out ProjectApprovers
	if err := tx.QueryRow(ctx, `SELECT key, name FROM project WHERE id = $1`, projectID).Scan(&out.ProjectKey, &out.ProjectName); err != nil {
		return out, err
	}
	collect := func(q string, args ...any) error {
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			if id == a.UserID && !a.Can(perm.TimeSelfApprove) {
				continue
			}
			out.userIDs = append(out.userIDs, id)
			out.Names = append(out.Names, name)
		}
		return rows.Err()
	}
	// Project managers who can write (a read-only system role cannot approve).
	if err := collect(`SELECT u.id, u.display_name FROM project_member m JOIN app_user u ON u.id = m.user_id
		WHERE m.project_id = $1 AND m.role = 'pm' AND u.status = 'active' AND u.kind = 'human' AND app.role_has(u.role, 'data.write')
		  AND NOT app.project_blocked($1, u.id)
		ORDER BY lower(u.display_name)`, projectID); err != nil {
		return out, err
	}
	if len(out.userIDs) == 0 {
		out.Fallback = true
		if err := collect(`SELECT id, display_name FROM app_user
			WHERE app.role_has(role, 'time.approve_all') AND status = 'active' AND kind = 'human'
			  AND NOT app.project_blocked($1, id) ORDER BY lower(display_name)`, projectID); err != nil {
			return out, err
		}
	}
	if out.Names == nil {
		out.Names = []string{}
	}
	return out, nil
}

// ApprovalAction approves or rejects submitted entries.
type ApprovalAction struct {
	IDs    []string `json:"ids"`
	Action string   `json:"action"` // approve, reject
	Note   *string  `json:"note"`   // reason, for reject
}

var activityTypes = map[string]bool{"analysis": true, "development": true, "test": true, "meeting": true, "support": true, "other": true}

const entryCols = `t.id, t.work_item_id, p.key || '-' || w.seq, w.title, p.key, t.resource_id, r.display_name,
	to_char(t.entry_date, 'YYYY-MM-DD'), t.hours::float8, t.note, t.activity_type, t.billable, t.status,
	t.cost_rate::float8, t.cost_amount::float8, t.currency, t.submitted_at, t.approved_at, au.display_name, t.rejected_note, t.overtime_hours::float8`

const entryFrom = ` FROM time_entry t JOIN work_item w ON w.id = t.work_item_id JOIN project p ON p.id = w.project_id
	JOIN resource r ON r.id = t.resource_id LEFT JOIN app_user au ON au.id = t.approved_by`

func scanEntry(row pgx.Row, extra ...any) (TimeEntry, error) {
	var e TimeEntry
	err := row.Scan(append([]any{&e.ID, &e.WorkItemID, &e.WorkItemKey, &e.WorkItemTitle, &e.ProjectKey, &e.ResourceID, &e.Resource,
		&e.Date, &e.Hours, &e.Note, &e.ActivityType, &e.Billable, &e.Status,
		&e.CostRate, &e.CostAmount, &e.Currency, &e.SubmittedAt, &e.ApprovedAt, &e.ApprovedBy, &e.RejectedNote, &e.OvertimeHours}, extra...)...)
	return e, err
}

// weekOf returns the Monday of the week holding day ("" = today, UTC).
func weekOf(day string) (time.Time, error) {
	t := time.Now().UTC()
	if day != "" {
		var err error
		if t, err = time.Parse(time.DateOnly, day); err != nil {
			return t, apperr.Invalid("week", "must be a date in YYYY-MM-DD form")
		}
	}
	wd := (int(t.Weekday()) + 6) % 7 // Monday = 0
	return time.Date(t.Year(), t.Month(), t.Day()-wd, 0, 0, 0, 0, time.UTC), nil
}

// myResource returns the caller's own resource, creating it when asked.
func myResource(ctx context.Context, tx pgx.Tx, a Actor, create bool) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM resource WHERE user_id = $1`, a.UserID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		if !create {
			return "", nil
		}
		err = tx.QueryRow(ctx, `INSERT INTO resource (tenant_id, user_id, display_name, is_generic)
			SELECT app.current_tenant(), id, display_name, false FROM app_user WHERE id = $1 RETURNING id`, a.UserID).Scan(&id)
		if err == nil {
			err = audit(ctx, tx, a, "resource", id, "create", nil, map[string]any{"user_id": a.UserID, "reason": "first time entry"})
		}
	}
	return id, err
}

// costSnapshot is the cost rate of a resource on a day: its own, else its role's.
func costSnapshot(ctx context.Context, tx pgx.Tx, resourceID, day string) (*float64, *string, error) {
	var rate float64
	var cur string
	err := tx.QueryRow(ctx, `SELECT c.cost_rate::float8, c.currency FROM rate_card c JOIN resource r ON r.id = $1
		WHERE (c.resource_id = r.id OR (c.resource_id IS NULL AND c.role_name = r.role_name))
		  AND c.valid_during @> $2::date
		ORDER BY c.resource_id NULLS LAST LIMIT 1`, resourceID, day).Scan(&rate, &cur)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &rate, &cur, nil
}

func checkHours(h float64) error {
	if h <= 0 || h > 24 || math.Round(h*100) != h*100 {
		return apperr.Invalid("hours", "must be more than 0 and at most 24, in hundredths")
	}
	return nil
}

// dayRoom checks that a person's hours on a day stay within 24.
func dayRoom(ctx context.Context, tx pgx.Tx, resourceID, day, exceptID string, add float64) error {
	var sum float64
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(hours), 0)::float8 FROM time_entry
		WHERE resource_id = $1 AND entry_date = $2::date AND id::text <> $3`, resourceID, day, exceptID).Scan(&sum); err != nil {
		return err
	}
	if sum+add > 24 {
		return apperr.Invalid("hours", "more than 24 hours on %s (%.2f already logged)", day, sum)
	}
	return nil
}

func getEntry(ctx context.Context, tx pgx.Tx, id string, forUpdate bool) (TimeEntry, string, *string, error) {
	if !uuidRe.MatchString(id) {
		return TimeEntry{}, "", nil, apperr.NotFound("time entry")
	}
	q := `SELECT ` + entryCols + `, w.project_id, r.user_id` + entryFrom + ` WHERE t.id = $1`
	if forUpdate {
		q += ` FOR UPDATE OF t`
	}
	var projectID string
	var owner *string
	e, err := scanEntry(tx.QueryRow(ctx, q, id), &projectID, &owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, "", nil, apperr.NotFound("time entry")
	}
	return e, projectID, owner, err
}

// ownEntry loads one of the caller's own entries for a change; only
// draft and rejected entries change.
func ownEntry(ctx context.Context, tx pgx.Tx, a Actor, id string) (TimeEntry, error) {
	e, projectID, owner, err := getEntry(ctx, tx, id, true)
	if err != nil {
		return e, err
	}
	if owner == nil || *owner != a.UserID {
		return e, apperr.NotFound("time entry")
	}
	switch e.Status {
	case "submitted":
		return e, apperr.Conflict("time_submitted", "this entry is waiting for approval")
	case "approved":
		return e, apperr.Conflict("time_approved", "approved time is locked")
	}
	if err := checkOpenDay(ctx, tx, e.Date); err != nil {
		return e, err
	}
	return e, checkUnbilled(ctx, tx, projectID, e.Date)
}

func entryByID(ctx context.Context, tx pgx.Tx, id string) (TimeEntry, error) {
	e, _, _, err := getEntry(ctx, tx, id, false)
	return e, err
}

// CreateTimeEntry logs hours on a work item for the caller.
func (s *Service) CreateTimeEntry(ctx context.Context, a Actor, in TimeEntryCreate) (TimeEntry, error) {
	if err := checkDate("date", &in.Date); err != nil || in.Date == "" {
		return TimeEntry{}, apperr.Invalid("date", "must be a date in YYYY-MM-DD form")
	}
	if in.Hours == nil {
		return TimeEntry{}, apperr.Invalid("hours", "required")
	}
	if err := checkHours(*in.Hours); err != nil {
		return TimeEntry{}, err
	}
	if in.ActivityType == "" {
		in.ActivityType = "development"
	}
	if !activityTypes[in.ActivityType] {
		return TimeEntry{}, apperr.Invalid("activity_type", "one of analysis, development, test, meeting, support, other")
	}
	billable := true
	if in.Billable != nil {
		billable = *in.Billable
	}
	var e TimeEntry
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := getItem(ctx, tx, in.WorkItem, false)
		if err != nil {
			return apperr.Invalid("work_item", "no such work item")
		}
		if err := requireFor(ctx, tx, a, w.projectID, AccessWrite, "work item"); err != nil {
			if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindNotFound {
				return apperr.Invalid("work_item", "no such work item")
			}
			return err
		}
		if err := writableProject(ctx, tx, w.projectID); err != nil {
			return err
		}
		if err := checkOpenDay(ctx, tx, in.Date); err != nil {
			return err
		}
		if err := checkUnbilled(ctx, tx, w.projectID, in.Date); err != nil {
			return err
		}
		res, err := myResource(ctx, tx, a, true)
		if err != nil {
			return err
		}
		if err := dayRoom(ctx, tx, res, in.Date, "", *in.Hours); err != nil {
			return err
		}
		rate, cur, err := costSnapshot(ctx, tx, res, in.Date)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO time_entry (tenant_id, resource_id, work_item_id, entry_date, hours, activity_type, billable, note,
				cost_rate, cost_amount, currency)
			VALUES (app.current_tenant(), $1, $2, $3::date, $4, $5, $6, nullif(trim($7), ''), $8, round($4::numeric * $8, 2), $9)
			RETURNING id`, res, w.ID, in.Date, *in.Hours, in.ActivityType, billable, in.Note, rate, cur).Scan(&id); err != nil {
			return mapDBError(err)
		}
		if err := splitOvertime(ctx, tx, res, in.Date); err != nil {
			return err
		}
		if e, err = entryByID(ctx, tx, id); err != nil {
			return err
		}
		return audit(ctx, tx, a, "time_entry", e.ID, "create", nil, e)
	})
	return e, err
}

// UpdateTimeEntry changes one of the caller's draft or rejected entries; a
// rejected entry goes back to draft.
func (s *Service) UpdateTimeEntry(ctx context.Context, a Actor, id string, in TimeEntryPatch) (TimeEntry, error) {
	var e TimeEntry
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := ownEntry(ctx, tx, a, id)
		if err != nil {
			return err
		}
		u := &update{}
		if in.Hours.Set {
			if !in.Hours.Valid {
				return apperr.Invalid("hours", "required")
			}
			if err := checkHours(in.Hours.V); err != nil {
				return err
			}
			if err := dayRoom(ctx, tx, before.ResourceID, before.Date, before.ID, in.Hours.V); err != nil {
				return err
			}
			rate, cur, err := costSnapshot(ctx, tx, before.ResourceID, before.Date)
			if err != nil {
				return err
			}
			u.set("hours", "", in.Hours.V)
			u.set("cost_rate", "::numeric", rate)
			u.sets = append(u.sets, "cost_amount = round("+u.bind(in.Hours.V)+"::numeric * "+u.bind(rate)+"::numeric, 2)")
			u.set("currency", "", cur)
		}
		if in.Note.Set {
			u.set("note", "", nullIfBlank(ptrOf(in.Note)))
		}
		if in.ActivityType.Set {
			if !in.ActivityType.Valid || !activityTypes[in.ActivityType.V] {
				return apperr.Invalid("activity_type", "one of analysis, development, test, meeting, support, other")
			}
			u.set("activity_type", "", in.ActivityType.V)
		}
		if in.Billable.Set {
			if !in.Billable.Valid {
				return apperr.Invalid("billable", "true or false")
			}
			u.set("billable", "", in.Billable.V)
		}
		u.sets = append(u.sets, "status = 'draft'", "rejected_note = NULL", "updated_at = now()")
		if _, err := tx.Exec(ctx, `UPDATE time_entry SET `+u.clause()+` WHERE id = `+u.bind(before.ID), u.args...); err != nil {
			return mapDBError(err)
		}
		if err := splitOvertime(ctx, tx, before.ResourceID, before.Date); err != nil {
			return err
		}
		if e, err = entryByID(ctx, tx, before.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "time_entry", e.ID, "update", before, e)
	})
	return e, err
}

// DeleteTimeEntry removes one of the caller's draft or rejected entries.
func (s *Service) DeleteTimeEntry(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		e, err := ownEntry(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM time_entry WHERE id = $1`, e.ID); err != nil {
			return err
		}
		if err := splitOvertime(ctx, tx, e.ResourceID, e.Date); err != nil {
			return err
		}
		return audit(ctx, tx, a, "time_entry", e.ID, "delete", e, nil)
	})
}

// SubmitWeek sends the caller's draft and rejected entries of a week for
// approval and returns how many were sent.
func (s *Service) SubmitWeek(ctx context.Context, a Actor, week string) (SubmitResult, error) {
	out := SubmitResult{Approvers: []ProjectApprovers{}}
	start, err := weekOf(week)
	if err != nil {
		return out, err
	}
	n := 0
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		res, err := myResource(ctx, tx, a, false)
		if err != nil || res == "" {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE time_entry SET status = 'submitted', submitted_at = now(), rejected_note = NULL, updated_at = now()
			WHERE resource_id = $1 AND entry_date BETWEEN $2::date AND $2::date + 6 AND status IN ('draft', 'rejected')
			  AND NOT EXISTS (SELECT 1 FROM time_period p WHERE p.closed AND p.month = date_trunc('month', entry_date)::date)
			  AND NOT EXISTS (SELECT 1 FROM work_item w WHERE w.id = time_entry.work_item_id AND entry_date <= app.billed_until(w.project_id))`,
			res, start.Format(time.DateOnly))
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		if n == 0 {
			return nil
		}
		if err := audit(ctx, tx, a, "timesheet", res, "submit", nil, map[string]any{"week": start.Format(time.DateOnly), "entries": n}); err != nil {
			return err
		}
		// Tell each project's approvers (now() is the transaction time, so
		// submitted_at = now() picks exactly the entries sent here).
		rows, err := tx.Query(ctx, `SELECT w.project_id, count(*), sum(t.hours)::float8, r.display_name
			FROM time_entry t JOIN work_item w ON w.id = t.work_item_id JOIN resource r ON r.id = t.resource_id
			WHERE t.resource_id = $1 AND t.status = 'submitted' AND t.submitted_at = now()
			GROUP BY w.project_id, r.display_name ORDER BY w.project_id`, res)
		if err != nil {
			return err
		}
		type sent struct {
			projectID, who string
			count          int
			hours          float64
		}
		var ss []sent
		for rows.Next() {
			var x sent
			if err := rows.Scan(&x.projectID, &x.count, &x.hours, &x.who); err != nil {
				rows.Close()
				return err
			}
			ss = append(ss, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ws, we := start.Format("02.01"), start.AddDate(0, 0, 6).Format("02.01.2006")
		for _, x := range ss {
			ap, err := approversOf(ctx, tx, a, x.projectID)
			if err != nil {
				return err
			}
			out.Approvers = append(out.Approvers, ap)
			body := strconv.Itoa(x.count) + " × " + strconv.FormatFloat(round2(x.hours), 'f', -1, 64) + " h"
			nt := note{kind: "time_submitted", title: clip(x.who+" · "+ap.ProjectKey+" · "+ws+"–"+we, 300), body: &body, projectID: x.projectID,
				params: map[string]any{"who": x.who, "project": ap.ProjectKey, "from": start.Format(time.DateOnly),
					"to": start.AddDate(0, 0, 6).Format(time.DateOnly), "entries": x.count, "hours": round2(x.hours)}}
			if err := notify(ctx, tx, a, ap.userIDs, nt); err != nil {
				return err
			}
		}
		sort.Slice(out.Approvers, func(i, j int) bool { return out.Approvers[i].ProjectKey < out.Approvers[j].ProjectKey })
		return nil
	})
	out.Submitted = n
	return out, err
}

// MyTimesheet returns the caller's week: every item with an entry that week
// plus the live items the caller is assigned to.
func (s *Service) MyTimesheet(ctx context.Context, a Actor, week string) (Timesheet, error) {
	start, err := weekOf(week)
	if err != nil {
		return Timesheet{}, err
	}
	ws, we := start.Format(time.DateOnly), start.AddDate(0, 0, 6).Format(time.DateOnly)
	out := Timesheet{WeekStart: ws, WeekEnd: we, Rows: []TimesheetRow{}, DayTotals: make([]float64, 7), DayOvertime: make([]float64, 7), Closed: make([]bool, 7)}
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		if out.Closed, err = closedDays(ctx, tx, start, 7); err != nil {
			return err
		}
		res, err := myResource(ctx, tx, a, false)
		if err != nil || res == "" {
			return err
		}
		out.ResourceID = &res
		rows := map[string]*TimesheetRow{}
		projectOf := map[string]string{}
		var order []string
		access := map[string]Access{}
		accessOf := func(projectID string) (Access, error) {
			if v, ok := access[projectID]; ok {
				return v, nil
			}
			v, err := projectAccess(ctx, tx, a, projectID)
			access[projectID] = v
			return v, err
		}
		add := func(id, key, title, pkey, status, projectID string, remaining, planned *float64) error {
			if _, ok := rows[id]; ok {
				return nil
			}
			acc, err := accessOf(projectID)
			if err != nil {
				return err
			}
			projectOf[id] = projectID
			rows[id] = &TimesheetRow{WorkItemID: id, Key: key, Title: title, ProjectKey: pkey, ItemStatus: status,
				RemainingHours: remaining, PlannedHours: planned, CanWrite: acc >= AccessWrite, Entries: []TimeEntry{}}
			order = append(order, id)
			return nil
		}
		// Assigned live items of live projects.
		q, err := tx.Query(ctx, `SELECT w.id, p.key || '-' || w.seq, w.title, p.key, w.status, w.project_id,
				w.remaining_hours::float8, a.planned_hours::float8
			FROM assignment a JOIN work_item w ON w.id = a.work_item_id JOIN project p ON p.id = w.project_id
			WHERE a.resource_id = $1 AND w.deleted_at IS NULL AND p.archived_at IS NULL
			ORDER BY p.key, w.seq`, res)
		if err != nil {
			return err
		}
		type assigned struct {
			id, key, title, pkey, status, pid string
			rem, plan                         *float64
		}
		var as []assigned
		for q.Next() {
			var x assigned
			if err := q.Scan(&x.id, &x.key, &x.title, &x.pkey, &x.status, &x.pid, &x.rem, &x.plan); err != nil {
				q.Close()
				return err
			}
			as = append(as, x)
		}
		q.Close()
		if err := q.Err(); err != nil {
			return err
		}
		// Entries of the week.
		q, err = tx.Query(ctx, `SELECT `+entryCols+`, w.project_id, w.status, w.remaining_hours::float8`+entryFrom+`
			WHERE t.resource_id = $1 AND t.entry_date BETWEEN $2::date AND $3::date
			ORDER BY t.entry_date, t.created_at`, res, ws, we)
		if err != nil {
			return err
		}
		type logged struct {
			e      TimeEntry
			pid    string
			status string
			rem    *float64
		}
		var ls []logged
		for q.Next() {
			var l logged
			e, err := scanEntry(q, &l.pid, &l.status, &l.rem)
			if err != nil {
				q.Close()
				return err
			}
			l.e = e
			ls = append(ls, l)
		}
		q.Close()
		if err := q.Err(); err != nil {
			return err
		}
		for _, x := range as {
			if acc, err := accessOf(x.pid); err != nil {
				return err
			} else if acc == AccessNone {
				continue
			}
			if err := add(x.id, x.key, x.title, x.pkey, x.status, x.pid, x.rem, x.plan); err != nil {
				return err
			}
		}
		for _, l := range ls {
			if err := add(l.e.WorkItemID, l.e.WorkItemKey, l.e.WorkItemTitle, l.e.ProjectKey, l.status, l.pid, l.rem, nil); err != nil {
				return err
			}
			r := rows[l.e.WorkItemID]
			r.Entries = append(r.Entries, l.e)
			d, _ := time.Parse(time.DateOnly, l.e.Date)
			i := int(d.Sub(start).Hours() / 24)
			if i >= 0 && i < 7 {
				out.DayTotals[i] = round2(out.DayTotals[i] + l.e.Hours)
				out.DayOvertime[i] = round2(out.DayOvertime[i] + l.e.OvertimeHours)
			}
			out.Total = round2(out.Total + l.e.Hours)
			out.Overtime = round2(out.Overtime + l.e.OvertimeHours)
			switch l.e.Status {
			case "draft":
				out.Draft++
			case "submitted":
				out.Submitted++
			case "approved":
				out.Approved++
			case "rejected":
				out.Rejected++
			}
		}
		sort.SliceStable(order, func(i, j int) bool {
			a, b := rows[order[i]], rows[order[j]]
			if a.ProjectKey != b.ProjectKey {
				return a.ProjectKey < b.ProjectKey
			}
			return len(a.Key) < len(b.Key) || (len(a.Key) == len(b.Key) && a.Key < b.Key)
		})
		pids := map[string]bool{}
		out.Approvers = []ProjectApprovers{}
		billed := map[string]*string{}
		for _, id := range order {
			pid := projectOf[id]
			b, ok := billed[pid]
			if !ok {
				if err := tx.QueryRow(ctx, `SELECT to_char(app.billed_until($1), 'YYYY-MM-DD')`, pid).Scan(&b); err != nil {
					return err
				}
				billed[pid] = b
			}
			rows[id].BilledUntil = b
			out.Rows = append(out.Rows, *rows[id])
			if pids[pid] {
				continue
			}
			pids[pid] = true
			ap, err := approversOf(ctx, tx, a, pid)
			if err != nil {
				return err
			}
			out.Approvers = append(out.Approvers, ap)
		}
		sort.Slice(out.Approvers, func(i, j int) bool { return out.Approvers[i].ProjectKey < out.Approvers[j].ProjectKey })
		return nil
	})
	return out, err
}

// PendingApprovals lists submitted entries of the projects the caller
// manages (every project for admin and PMO), oldest first.
func (s *Service) PendingApprovals(ctx context.Context, a Actor) ([]TimeEntry, error) {
	out := []TimeEntry{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+entryCols+entryFrom+`
			WHERE t.status = 'submitted' AND p.archived_at IS NULL
			  AND ($1 OR EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = p.id AND m.user_id = $2 AND m.role = 'pm'))
			  AND NOT app.project_blocked(p.id, $2)
			ORDER BY r.display_name, t.entry_date, p.key, w.seq LIMIT 2000`, a.Can(perm.TimeApproveAll), nilIfEmpty(a.UserID))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			e, err := scanEntry(rows)
			if err != nil {
				return err
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}

// DecideEntries approves or rejects submitted entries. The caller must
// manage each entry's project; only admins approve their own time.
func (s *Service) DecideEntries(ctx context.Context, a Actor, in ApprovalAction) (int, error) {
	if in.Action != "approve" && in.Action != "reject" {
		return 0, apperr.Invalid("action", "approve or reject")
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1000 {
		return 0, apperr.Invalid("ids", "give 1 to 1000 entry ids")
	}
	if in.Action == "reject" && (in.Note == nil || trimmed(*in.Note) == "") {
		return 0, apperr.Invalid("note", "say why the time is rejected")
	}
	n := 0
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		pol, err := loadPolicy(ctx, tx)
		if err != nil {
			return err
		}
		// Approvals are told once per owner and project, not per entry.
		type key struct{ owner, projectID, projectKey string }
		approved := map[key][2]float64{} // entries, hours
		var keys []key
		for _, id := range in.IDs {
			e, projectID, owner, err := getEntry(ctx, tx, id, true)
			if err != nil {
				return err
			}
			if err := requireFor(ctx, tx, a, projectID, AccessManage, "time entry"); err != nil {
				return err
			}
			if err := checkOpenDay(ctx, tx, e.Date); err != nil {
				return err
			}
			if err := checkUnbilled(ctx, tx, projectID, e.Date); err != nil {
				return err
			}
			if e.Status != "submitted" {
				return apperr.Conflict("time_not_submitted", "entry "+e.WorkItemKey+" "+e.Date+" is "+e.Status+", not waiting for approval")
			}
			if owner != nil && *owner == a.UserID && !a.Can(perm.TimeSelfApprove) {
				return apperr.Forbidden("you cannot approve your own time")
			}
			if in.Action == "approve" && e.OvertimeHours > 0 && pol.OvertimeApproval == "admin_pmo" && !a.Can(perm.OvertimeApprove) {
				return apperr.Forbidden("entry " + e.WorkItemKey + " " + e.Date + " has overtime: admins or PMO approve it")
			}
			if in.Action == "approve" {
				_, err = tx.Exec(ctx, `UPDATE time_entry SET status = 'approved', approved_at = now(), approved_by = $2, updated_at = now() WHERE id = $1`, e.ID, nilIfEmpty(a.UserID))
			} else {
				_, err = tx.Exec(ctx, `UPDATE time_entry SET status = 'rejected', rejected_note = $2, updated_at = now() WHERE id = $1`, e.ID, trimmed(*in.Note))
			}
			if err != nil {
				return err
			}
			after, err := entryByID(ctx, tx, e.ID)
			if err != nil {
				return err
			}
			if err := audit(ctx, tx, a, "time_entry", e.ID, in.Action, e, after); err != nil {
				return err
			}
			if in.Action == "reject" {
				if err := onTimeRejected(ctx, tx, a, after, projectID, owner, trimmed(*in.Note)); err != nil {
					return err
				}
			} else if owner != nil {
				k := key{*owner, projectID, after.ProjectKey}
				if _, ok := approved[k]; !ok {
					keys = append(keys, k)
				}
				v := approved[k]
				approved[k] = [2]float64{v[0] + 1, v[1] + after.Hours}
			}
			n++
		}
		for _, k := range keys {
			v := approved[k]
			body := strconv.Itoa(int(v[0])) + " × " + strconv.FormatFloat(round2(v[1]), 'f', -1, 64) + " h"
			nt := note{kind: "time_approved", title: k.projectKey, body: &body, projectID: k.projectID,
				params: map[string]any{"entries": int(v[0]), "hours": round2(v[1])}}
			if err := notify(ctx, tx, a, []string{k.owner}, nt); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

// LoggableItem is a work item the caller can log time on (timesheet picker).
type LoggableItem struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Title       string `json:"title"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	ProjectKey  string `json:"project_key"`
	ProjectName string `json:"project_name"`
	Mine        bool   `json:"mine"` // assigned to the caller or their resource
}

// SearchLoggableItems finds work items the caller may log time on: live
// items of live projects where they have write access, matched by key,
// title or project name (pilot feedback: nobody remembers item keys). The
// caller's own items come first, then by project and number.
func (s *Service) SearchLoggableItems(ctx context.Context, a Actor, q string, limit int) ([]LoggableItem, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	out := []LoggableItem{}
	if !a.Can(perm.DataWrite) || !a.Can(perm.TimeLog) {
		return out, nil
	}
	q = trimmed(q)
	if len(q) > 100 {
		q = q[:100]
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			WITH me AS (SELECT id FROM resource WHERE user_id = $2)
			SELECT w.id, p.key || '-' || w.seq, w.title, w.item_type, w.status, p.key, p.name,
				(coalesce(w.assignee_id = $2, false) OR EXISTS (SELECT 1 FROM assignment a JOIN me ON me.id = a.resource_id WHERE a.work_item_id = w.id)) AS mine
			FROM work_item w JOIN project p ON p.id = w.project_id
			WHERE w.deleted_at IS NULL AND p.archived_at IS NULL
			  AND ($1 OR EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = p.id AND m.user_id = $2 AND m.role IN ('pm', 'member')))
			  AND NOT app.project_blocked(p.id, $2)
			  AND ($3 = '' OR p.key || '-' || w.seq ILIKE $3 || '%' OR w.title ILIKE '%' || $3 || '%' OR p.name ILIKE '%' || $3 || '%'
			       OR p.key || '-' || w.seq = upper($3))
			ORDER BY mine DESC, p.key, w.seq LIMIT $4`,
			a.Can(perm.ProjectAll), nilIfEmpty(a.UserID), likeEscape(q), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it LoggableItem
			var mine *bool
			if err := rows.Scan(&it.ID, &it.Key, &it.Title, &it.Type, &it.Status, &it.ProjectKey, &it.ProjectName, &mine); err != nil {
				return err
			}
			it.Mine = mine != nil && *mine
			out = append(out, it)
		}
		return rows.Err()
	})
	return out, err
}

// likeEscape escapes LIKE wildcards in user text.
func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
