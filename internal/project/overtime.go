package project

import (
	"context"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Overtime rules (FR-508, ADR 0044). The hours of a person-day above its
// normal hours are overtime. Normal hours are the policy's daily hours, else
// the resource's daily capacity, capped by a shorter exception day of its
// calendar; on a non-working day of that calendar they are 0 when the policy
// counts non-working days as overtime. The overtime part is stored on each
// entry (time_entry.overtime_hours) and costs rate x hours x the policy's
// multiplier. Entries already submitted or approved keep their split; the
// open (draft / rejected) ones of the day are split again after every write,
// in the order they were logged.

// normalHours is how many hours of a person's day are not overtime.
func normalHours(ctx context.Context, tx pgx.Tx, p TimePolicy, resourceID, day string) (float64, error) {
	var calID *string
	var capacity float64
	if err := tx.QueryRow(ctx, `SELECT calendar_id, daily_capacity_hours::float8 FROM resource WHERE id = $1`, resourceID).
		Scan(&calID, &capacity); err != nil {
		return 0, err
	}
	d, err := schedule.ParseDay(day)
	if err != nil {
		return 0, err
	}
	cal, err := loadCalendar(ctx, tx, calID)
	if err != nil {
		return 0, err
	}
	if !cal.IsWorking(d) && p.OvertimeNonWorking {
		return 0, nil
	}
	daily := capacity
	if p.OvertimeDailyHours != nil {
		daily = *p.OvertimeDailyHours
	}
	dh, _, err := calendarExceptions(ctx, tx, calID)
	if err != nil {
		return 0, err
	}
	if h, ok := dh[d]; ok && h < daily {
		daily = h
	}
	return daily, nil
}

// splitOvertime splits a person-day's hours into normal and overtime: the
// submitted / approved entries count first as they are, then the open ones
// in the order they were logged take the rest of the normal hours. Open
// entries get their overtime_hours and cost (rate x (hours + (m-1) x ot)).
func splitOvertime(ctx context.Context, tx pgx.Tx, resourceID, day string) error {
	p, err := loadPolicy(ctx, tx)
	if err != nil {
		return err
	}
	normal, err := normalHours(ctx, tx, p, resourceID, day)
	if err != nil {
		return err
	}
	// Entries locked by their project's closed month or hakediş count as they
	// are, like submitted ones.
	const open = `(status IN ('draft', 'rejected') AND NOT app.time_closed(tenant_id, work_item_id, entry_date)
		AND NOT EXISTS (SELECT 1 FROM work_item w WHERE w.id = time_entry.work_item_id AND time_entry.entry_date <= app.billed_until(w.project_id)))`
	rows, err := tx.Query(ctx, `SELECT id, hours::float8, overtime_hours::float8, `+open+`
		FROM time_entry WHERE resource_id = $1 AND entry_date = $2::date
		ORDER BY (`+open+`), created_at, id FOR UPDATE`, resourceID, day)
	if err != nil {
		return err
	}
	type ent struct {
		id        string
		hours, ot float64
		open      bool
	}
	var es []ent
	for rows.Next() {
		var e ent
		if err := rows.Scan(&e.id, &e.hours, &e.ot, &e.open); err != nil {
			rows.Close()
			return err
		}
		es = append(es, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	used := 0.0
	for _, e := range es {
		if !e.open {
			used += e.hours - e.ot
			continue
		}
		left := math.Max(0, normal-used)
		ot := round2(math.Max(0, e.hours-left))
		used += e.hours - ot
		if _, err := tx.Exec(ctx, `UPDATE time_entry SET overtime_hours = $2, overtime = $2 > 0,
				cost_amount = round((hours + ($3::numeric - 1) * $2::numeric) * cost_rate, 2)
			WHERE id = $1 AND (overtime_hours <> $2 OR cost_amount IS DISTINCT FROM round((hours + ($3::numeric - 1) * $2::numeric) * cost_rate, 2))`,
			e.id, ot, p.OvertimeRate); err != nil {
			return err
		}
	}
	return nil
}
