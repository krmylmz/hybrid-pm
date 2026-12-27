package project

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Month close per project (ADR 0055), next to the organization-wide close
// of ADR 0043: whoever the project's "period" rule names closes an ended
// month for that project only. The organization's close still covers every
// project. Reopening needs period.reopen and a reason, like there.

// ProjectPeriod is one month of a project's time.
type ProjectPeriod struct {
	TimePeriod
	// OrgClosed: the month is closed for the whole organization too.
	OrgClosed bool `json:"org_closed"`
}

type ProjectPeriods struct {
	Year      int             `json:"year"`
	CanClose  bool            `json:"can_close"`
	CanReopen bool            `json:"can_reopen"`
	Months    []ProjectPeriod `json:"months"`
}

// ProjectPeriodsOf lists a year's months of a project.
func (s *Service) ProjectPeriodsOf(ctx context.Context, a Actor, key string, year int, now time.Time) (ProjectPeriods, error) {
	out := ProjectPeriods{Year: year, Months: []ProjectPeriod{}}
	if year < 2000 || year > 2200 {
		return out, apperr.Invalid("year", "must be a year between 2000 and 2200")
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessRead)
		if err != nil {
			return err
		}
		if out.CanClose, err = canDecide(ctx, tx, a, p.ID, StepPeriod); err != nil {
			return err
		}
		out.CanClose = out.CanClose && p.ArchivedAt == nil
		out.CanReopen = a.Can(perm.PeriodReopen) && p.ArchivedAt == nil
		rows, err := tx.Query(ctx, `
			WITH m AS (SELECT generate_series(make_date($1, 1, 1), make_date($1, 12, 1), interval '1 month')::date AS month),
			e AS (SELECT date_trunc('month', t.entry_date)::date AS month,
			        count(*) FILTER (WHERE t.status = 'draft') AS draft, count(*) FILTER (WHERE t.status = 'submitted') AS submitted,
			        count(*) FILTER (WHERE t.status = 'approved') AS approved, count(*) FILTER (WHERE t.status = 'rejected') AS rejected,
			        coalesce(sum(t.hours), 0)::float8 AS hours, coalesce(sum(t.overtime_hours), 0)::float8 AS overtime
			      FROM time_entry t JOIN work_item w ON w.id = t.work_item_id
			      WHERE w.project_id = $2 AND t.entry_date >= make_date($1, 1, 1) AND t.entry_date < make_date($1 + 1, 1, 1) GROUP BY 1)
			SELECT to_char(m.month, 'YYYY-MM'), coalesce(p.closed, false), p.closed_at, cu.display_name, p.reopened_at, ru.display_name, p.reopen_reason,
			       coalesce(e.draft, 0), coalesce(e.submitted, 0), coalesce(e.approved, 0), coalesce(e.rejected, 0), coalesce(e.hours, 0), coalesce(e.overtime, 0),
			       EXISTS (SELECT 1 FROM time_period o WHERE o.month = m.month AND o.closed)
			FROM m LEFT JOIN project_period p ON p.month = m.month AND p.project_id = $2 LEFT JOIN e ON e.month = m.month
			LEFT JOIN app_user cu ON cu.id = p.closed_by LEFT JOIN app_user ru ON ru.id = p.reopened_by
			ORDER BY m.month`, year, p.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		cur := now.UTC().Format("2006-01")
		for rows.Next() {
			var m ProjectPeriod
			if err := rows.Scan(&m.Month, &m.Closed, &m.ClosedAt, &m.ClosedBy, &m.ReopenedAt, &m.ReopenedBy, &m.ReopenReason,
				&m.Draft, &m.Submitted, &m.Approved, &m.Rejected, &m.Hours, &m.Overtime, &m.OrgClosed); err != nil {
				return err
			}
			m.Hours, m.Overtime = round2(m.Hours), round2(m.Overtime)
			m.Ended = m.Month < cur
			out.Months = append(out.Months, m)
		}
		return rows.Err()
	})
	return out, err
}

// CloseProjectPeriod closes an ended month for one project. Without force it
// refuses while the project's entries of the month are not all approved.
func (s *Service) CloseProjectPeriod(ctx context.Context, a Actor, key, month string, in PeriodClose, now time.Time) error {
	m, err := monthOf(month)
	if err != nil {
		return err
	}
	if !m.Before(time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)) {
		return apperr.Invalid("month", "only a month that has ended can be closed")
	}
	day, name := m.Format(time.DateOnly), m.Format("2006-01")
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := getProject(ctx, tx, key)
		if err != nil {
			return err
		}
		if err := requireDecide(ctx, tx, a, p.ID, StepPeriod, "project"); err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM time_entry t JOIN work_item w ON w.id = t.work_item_id
			WHERE w.project_id = $1 AND t.entry_date >= $2::date AND t.entry_date < ($2::date + interval '1 month') AND t.status <> 'approved'`,
			p.ID, day).Scan(&open); err != nil {
			return err
		}
		if open > 0 && !in.Force {
			return apperr.Conflict("period_has_open_time", fmt.Sprintf("%d entries of %s are not approved yet; close with force to lock them as they are", open, name))
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO project_period (tenant_id, project_id, month, closed, closed_at, closed_by)
			VALUES (app.current_tenant(), $1, $2, true, now(), $3)
			ON CONFLICT (project_id, month) DO UPDATE SET closed = true, closed_at = now(), closed_by = $3
			WHERE NOT project_period.closed
			RETURNING id`, p.ID, day, nilIfEmpty(a.UserID)).Scan(&id)
		if err == pgx.ErrNoRows {
			return apperr.Conflict("period_closed", "time of "+name+" is already closed for this project")
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, a, "project_period", id, "close", nil, map[string]any{"project": p.Key, "month": name, "open_entries": open})
	})
}

// ReopenProjectPeriod opens a project's closed month again, with a reason.
func (s *Service) ReopenProjectPeriod(ctx context.Context, a Actor, key, month string, in PeriodReopen) error {
	if !a.Can(perm.PeriodReopen) {
		return apperr.Forbidden("your role cannot reopen a closed month")
	}
	m, err := monthOf(month)
	if err != nil {
		return err
	}
	reason := trimmed(in.Reason)
	if reason == "" || len(reason) > 2000 {
		return apperr.Invalid("reason", "say why the month is reopened (at most 2000 characters)")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessRead)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, `UPDATE project_period SET closed = false, reopened_at = now(), reopened_by = $3, reopen_reason = $4
			WHERE project_id = $1 AND month = $2 AND closed RETURNING id`, p.ID, m.Format(time.DateOnly), nilIfEmpty(a.UserID), reason).Scan(&id)
		if err == pgx.ErrNoRows {
			return apperr.Conflict("period_open", "time of "+m.Format("2006-01")+" is not closed for this project")
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, a, "project_period", id, "reopen", nil, map[string]any{"project": p.Key, "month": m.Format("2006-01"), "reason": reason})
	})
}
