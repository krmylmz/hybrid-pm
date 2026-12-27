package project

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Month-end close of time entry (FR-506, ADR 0043). Admin / PMO close a
// month that has ended; time of a closed month cannot be logged, changed,
// submitted, approved, rejected or deleted until an admin reopens it with a
// reason. A database trigger (migration 0023) backs the checks here.
// time_policy.auto_close_day closes the previous month by itself on that
// day, unless someone already closed or reopened it.

// TimePeriod is one calendar month of time entry.
type TimePeriod struct {
	Month        string     `json:"month"` // YYYY-MM
	Closed       bool       `json:"closed"`
	Ended        bool       `json:"ended"` // the month is over (only ended months close)
	ClosedAt     *time.Time `json:"closed_at"`
	ClosedBy     *string    `json:"closed_by"` // display name; null with auto
	Auto         bool       `json:"auto"`
	ReopenedAt   *time.Time `json:"reopened_at"`
	ReopenedBy   *string    `json:"reopened_by"`
	ReopenReason *string    `json:"reopen_reason"`
	// Entries of the month by status, and their hours (all people).
	Draft     int     `json:"draft"`
	Submitted int     `json:"submitted"`
	Approved  int     `json:"approved"`
	Rejected  int     `json:"rejected"`
	Hours     float64 `json:"hours"`
	Overtime  float64 `json:"overtime"` // overtime hours (ADR 0044)
	// Projects with time in the month, and how many of them closed it
	// themselves (organization view only, ADR 0055).
	Projects       int `json:"projects"`
	ProjectsClosed int `json:"projects_closed"`
}

// TimePeriods is a year of months with the tenant's policy.
type TimePeriods struct {
	Year   int          `json:"year"`
	Policy TimePolicy   `json:"policy"`
	Months []TimePeriod `json:"months"`
}

// TimePolicy holds the tenant's time entry rules.
type TimePolicy struct {
	AutoCloseDay *int `json:"auto_close_day"` // 1-28, null = no automatic close
	// Overtime (ADR 0044): normal hours of a working day (null = the
	// resource's daily capacity), non-working days all overtime, cost
	// multiplier. Who approves overtime is an approval rule (ADR 0055).
	OvertimeDailyHours *float64 `json:"overtime_daily_hours"`
	OvertimeNonWorking bool     `json:"overtime_non_working"`
	OvertimeRate       float64  `json:"overtime_rate"`
}

func defaultPolicy() TimePolicy {
	return TimePolicy{OvertimeNonWorking: true, OvertimeRate: 1}
}

type TimePolicyPatch struct {
	AutoCloseDay       Opt[int]     `json:"auto_close_day"`
	OvertimeDailyHours Opt[float64] `json:"overtime_daily_hours"`
	OvertimeNonWorking Opt[bool]    `json:"overtime_non_working"`
	OvertimeRate       Opt[float64] `json:"overtime_rate"`
}

type PeriodClose struct {
	// Force closes although some entries are not approved yet; they stay
	// as they are (and out of actual cost) until the month is reopened.
	Force bool `json:"force"`
}

type PeriodReopen struct {
	Reason string `json:"reason"`
}

// periodErr is the answer to a write into a closed month.
func periodErr(month string) error {
	return apperr.Conflict("period_closed", "time of "+month+" is closed")
}

// monthOf parses YYYY-MM (or a date) into the first day of its month.
func monthOf(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01", time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil {
			return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC), nil
		}
	}
	return time.Time{}, apperr.Invalid("month", "must be a month in YYYY-MM form")
}

// checkOpenDay fails with period_closed when the day's month is closed for
// the organization or the project (ADR 0055).
func checkOpenDay(ctx context.Context, tx pgx.Tx, projectID, day string) error {
	closed, err := closedMonths(ctx, tx, projectID, day, day)
	if err != nil {
		return err
	}
	if len(closed) > 0 {
		return periodErr(day[:7])
	}
	return nil
}

// closedMonths lists the months from .. to (days) closed for the
// organization, or also for the project when one is given.
func closedMonths(ctx context.Context, tx pgx.Tx, projectID, from, to string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT to_char(month, 'YYYY-MM') FROM (
			SELECT month FROM time_period WHERE closed
			UNION SELECT month FROM project_period WHERE closed AND project_id = $1) m
		WHERE month BETWEEN date_trunc('month', $2::date)::date AND $3::date`, nilIfEmpty(projectID), from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// closedDays tells, for n days from start, which fall in a closed month.
func closedDays(ctx context.Context, tx pgx.Tx, projectID string, start time.Time, n int) ([]bool, error) {
	months, err := closedMonths(ctx, tx, projectID, start.Format(time.DateOnly), start.AddDate(0, 0, n-1).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	out := make([]bool, n)
	for i := range out {
		out[i] = slices.Contains(months, start.AddDate(0, 0, i).Format("2006-01"))
	}
	return out, nil
}

func loadPolicy(ctx context.Context, tx pgx.Tx) (TimePolicy, error) {
	p := defaultPolicy()
	err := tx.QueryRow(ctx, `SELECT auto_close_day, overtime_daily_hours::float8, overtime_non_working, overtime_rate::float8
		FROM time_policy`).Scan(&p.AutoCloseDay, &p.OvertimeDailyHours, &p.OvertimeNonWorking, &p.OvertimeRate)
	if err == pgx.ErrNoRows {
		return defaultPolicy(), nil
	}
	return p, err
}

func requireTenantWide(a Actor, refusal string) error {
	if !a.Can(perm.PeriodClose) {
		return apperr.Forbidden(refusal)
	}
	return nil
}

// TimePeriodsOf lists the twelve months of a year (period.close).
func (s *Service) TimePeriodsOf(ctx context.Context, a Actor, year int, now time.Time) (TimePeriods, error) {
	out := TimePeriods{Year: year, Months: []TimePeriod{}}
	if err := requireTenantWide(a, "your role cannot manage time periods"); err != nil {
		return out, err
	}
	if year < 2000 || year > 2200 {
		return out, apperr.Invalid("year", "must be a year between 2000 and 2200")
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		if out.Policy, err = loadPolicy(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			WITH m AS (SELECT generate_series(make_date($1, 1, 1), make_date($1, 12, 1), interval '1 month')::date AS month),
			e AS (SELECT date_trunc('month', entry_date)::date AS month,
			        count(*) FILTER (WHERE status = 'draft') AS draft, count(*) FILTER (WHERE status = 'submitted') AS submitted,
			        count(*) FILTER (WHERE status = 'approved') AS approved, count(*) FILTER (WHERE status = 'rejected') AS rejected,
			        coalesce(sum(hours), 0)::float8 AS hours, coalesce(sum(overtime_hours), 0)::float8 AS overtime
			      FROM time_entry WHERE entry_date >= make_date($1, 1, 1) AND entry_date < make_date($1 + 1, 1, 1) GROUP BY 1),
			j AS (SELECT x.month, count(*) AS projects, count(*) FILTER (WHERE EXISTS (SELECT 1 FROM project_period c
			        WHERE c.project_id = x.project_id AND c.month = x.month AND c.closed)) AS closed
			      FROM (SELECT DISTINCT date_trunc('month', t.entry_date)::date AS month, w.project_id
			            FROM time_entry t JOIN work_item w ON w.id = t.work_item_id
			            WHERE t.entry_date >= make_date($1, 1, 1) AND t.entry_date < make_date($1 + 1, 1, 1)) x GROUP BY 1)
			SELECT to_char(m.month, 'YYYY-MM'), coalesce(p.closed, false), p.closed_at, cu.display_name, coalesce(p.auto, false),
			       p.reopened_at, ru.display_name, p.reopen_reason,
			       coalesce(e.draft, 0), coalesce(e.submitted, 0), coalesce(e.approved, 0), coalesce(e.rejected, 0), coalesce(e.hours, 0), coalesce(e.overtime, 0),
			       coalesce(j.projects, 0), coalesce(j.closed, 0)
			FROM m LEFT JOIN time_period p ON p.month = m.month LEFT JOIN e ON e.month = m.month LEFT JOIN j ON j.month = m.month
			LEFT JOIN app_user cu ON cu.id = p.closed_by LEFT JOIN app_user ru ON ru.id = p.reopened_by
			ORDER BY m.month`, year)
		if err != nil {
			return err
		}
		defer rows.Close()
		cur := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
		for rows.Next() {
			var p TimePeriod
			if err := rows.Scan(&p.Month, &p.Closed, &p.ClosedAt, &p.ClosedBy, &p.Auto, &p.ReopenedAt, &p.ReopenedBy, &p.ReopenReason,
				&p.Draft, &p.Submitted, &p.Approved, &p.Rejected, &p.Hours, &p.Overtime, &p.Projects, &p.ProjectsClosed); err != nil {
				return err
			}
			p.Hours, p.Overtime = round2(p.Hours), round2(p.Overtime)
			p.Ended = p.Month < cur
			out.Months = append(out.Months, p)
		}
		return rows.Err()
	})
	return out, err
}

// ClosePeriod closes an ended month (admin / PMO). Without force it refuses
// while entries of the month are still draft, submitted or rejected.
func (s *Service) ClosePeriod(ctx context.Context, a Actor, month string, in PeriodClose, now time.Time) error {
	if err := requireTenantWide(a, "your role cannot close time periods"); err != nil {
		return err
	}
	m, err := monthOf(month)
	if err != nil {
		return err
	}
	if !m.Before(time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)) {
		return apperr.Invalid("month", "only a month that has ended can be closed")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		return closeMonth(ctx, tx, a, m, in.Force, false)
	})
}

func closeMonth(ctx context.Context, tx pgx.Tx, a Actor, m time.Time, force, auto bool) error {
	day := m.Format(time.DateOnly)
	var open int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM time_entry WHERE entry_date >= $1::date
		AND entry_date < ($1::date + interval '1 month') AND status <> 'approved'`, day).Scan(&open); err != nil {
		return err
	}
	if open > 0 && !force {
		return apperr.Conflict("period_has_open_time", fmt.Sprintf("%d entries of %s are not approved yet; close with force to lock them as they are", open, m.Format("2006-01")))
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO time_period (tenant_id, month, closed, closed_at, closed_by, auto)
		VALUES (app.current_tenant(), $1, true, now(), $2, $3)
		ON CONFLICT (tenant_id, month) DO UPDATE SET closed = true, closed_at = now(), closed_by = $2, auto = $3
		WHERE NOT time_period.closed
		RETURNING id`, day, nilIfEmpty(a.UserID), auto).Scan(&id)
	if err == pgx.ErrNoRows {
		return apperr.Conflict("period_closed", "time of "+m.Format("2006-01")+" is already closed")
	}
	if err != nil {
		return err
	}
	return audit(ctx, tx, a, "time_period", id, "close", nil, map[string]any{"month": m.Format("2006-01"), "auto": auto, "open_entries": open})
}

// ReopenPeriod opens a closed month again (admins only, with a reason).
func (s *Service) ReopenPeriod(ctx context.Context, a Actor, month string, in PeriodReopen) error {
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
		var id string
		err := tx.QueryRow(ctx, `UPDATE time_period SET closed = false, reopened_at = now(), reopened_by = $2, reopen_reason = $3
			WHERE month = $1 AND closed RETURNING id`, m.Format(time.DateOnly), nilIfEmpty(a.UserID), reason).Scan(&id)
		if err == pgx.ErrNoRows {
			return apperr.Conflict("period_open", "time of "+m.Format("2006-01")+" is not closed")
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, a, "time_period", id, "reopen", nil, map[string]any{"month": m.Format("2006-01"), "reason": reason})
	})
}

// TimePolicyOf returns the tenant's time rules (everyone signed in reads them).
func (s *Service) TimePolicyOf(ctx context.Context, a Actor) (TimePolicy, error) {
	var p TimePolicy
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		p, err = loadPolicy(ctx, tx)
		return err
	})
	return p, err
}

// UpdateTimePolicy changes the tenant's time rules (admin / PMO).
func (s *Service) UpdateTimePolicy(ctx context.Context, a Actor, in TimePolicyPatch) (TimePolicy, error) {
	if err := requireTenantWide(a, "your role cannot change time rules"); err != nil {
		return TimePolicy{}, err
	}
	var p TimePolicy
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := loadPolicy(ctx, tx)
		if err != nil {
			return err
		}
		p = before
		if in.AutoCloseDay.Set {
			if in.AutoCloseDay.Valid && (in.AutoCloseDay.V < 1 || in.AutoCloseDay.V > 28) {
				return apperr.Invalid("auto_close_day", "a day from 1 to 28, or null for no automatic close")
			}
			p.AutoCloseDay = ptrOf(in.AutoCloseDay)
		}
		if in.OvertimeDailyHours.Set {
			if in.OvertimeDailyHours.Valid && (in.OvertimeDailyHours.V <= 0 || in.OvertimeDailyHours.V > 24) {
				return apperr.Invalid("overtime_daily_hours", "more than 0 and at most 24 hours, or null for each person's daily capacity")
			}
			p.OvertimeDailyHours = ptrOf(in.OvertimeDailyHours)
		}
		if in.OvertimeNonWorking.Set {
			if !in.OvertimeNonWorking.Valid {
				return apperr.Invalid("overtime_non_working", "true or false")
			}
			p.OvertimeNonWorking = in.OvertimeNonWorking.V
		}
		if in.OvertimeRate.Set {
			if !in.OvertimeRate.Valid || in.OvertimeRate.V < 1 || in.OvertimeRate.V > 5 {
				return apperr.Invalid("overtime_rate", "a multiplier from 1 to 5")
			}
			p.OvertimeRate = round2(in.OvertimeRate.V)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO time_policy (tenant_id, auto_close_day, overtime_daily_hours, overtime_non_working,
				overtime_rate, updated_at, updated_by)
			VALUES (app.current_tenant(), $1, $3, $4, $5, now(), $2)
			ON CONFLICT (tenant_id) DO UPDATE SET auto_close_day = $1, overtime_daily_hours = $3, overtime_non_working = $4,
				overtime_rate = $5, updated_at = now(), updated_by = $2`,
			p.AutoCloseDay, nilIfEmpty(a.UserID), p.OvertimeDailyHours, p.OvertimeNonWorking, p.OvertimeRate); err != nil {
			return err
		}
		return audit(ctx, tx, a, "time_policy", "", "update", before, p)
	})
	return p, err
}

// autoClosePeriod closes the previous month on or after the tenant's
// auto_close_day, once: a month someone closed or reopened is left alone.
func (s *Service) autoClosePeriod(ctx context.Context, a Actor, now time.Time) (bool, error) {
	done := false
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := loadPolicy(ctx, tx)
		if err != nil || p.AutoCloseDay == nil || now.Day() < *p.AutoCloseDay {
			return err
		}
		prev := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
		var seen bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM time_period WHERE month = $1)`, prev.Format(time.DateOnly)).Scan(&seen); err != nil || seen {
			return err
		}
		done = true
		return closeMonth(ctx, tx, a, prev, true, true)
	})
	return done, err
}
