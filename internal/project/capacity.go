package project

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Capacity and resource load (FR-701, FR-702, ADR 0025).
//
//   - Capacity of a person on a day = the resource's daily capacity on a
//     working day of its calendar (resource calendar, else the default, else
//     Monday–Friday), capped by the exception day's hours if set, minus leave
//     (whole day = all of it, else the leave hours).
//   - Load = assignment planned hours spread evenly over the working days of
//     the item's saved start..finish in its project's calendar. Items without
//     saved dates count as unscheduled. Deleted items and archived projects
//     are left out; done items still count (the plan is what was booked).
//   - Weeks start on Monday. Admin and PMO see every resource, others their own.

const (
	maxCapacityWeeks     = 26
	maxCapacityResources = 500
)

// CapacityWeek is one resource-week cell of the heatmap.
type CapacityWeek struct {
	Capacity float64  `json:"capacity_hours"`
	Leave    float64  `json:"leave_hours"`
	Load     float64  `json:"load_hours"`
	Percent  *float64 `json:"load_pct"` // nil when there is no capacity
}

// ProjectLoad is one project's hours per week for a resource.
type ProjectLoad struct {
	ProjectKey string    `json:"project_key"`
	Name       string    `json:"project_name"`
	Hours      []float64 `json:"hours"`
	Total      float64   `json:"total"`
}

// CapacityRow is one resource.
type CapacityRow struct {
	ResourceID  string         `json:"resource_id"`
	Name        string         `json:"name"`
	RoleName    *string        `json:"role_name"`
	Department  *string        `json:"department"`
	Generic     bool           `json:"generic"`
	DailyHours  float64        `json:"daily_capacity_hours"`
	Weeks       []CapacityWeek `json:"weeks"`
	Capacity    float64        `json:"capacity_hours"`
	Load        float64        `json:"load_hours"`
	Percent     *float64       `json:"load_pct"`
	Overloaded  int            `json:"overloaded_weeks"` // weeks over 100 %
	Unscheduled float64        `json:"unscheduled_hours"`
	Projects    []ProjectLoad  `json:"projects"`
}

// CapacityReport is the heatmap.
type CapacityReport struct {
	From  string        `json:"from"`
	To    string        `json:"to"`
	Weeks []string      `json:"weeks"` // Monday of each week
	Rows  []CapacityRow `json:"rows"`
}

// capLeave is leave of a resource: whole days (hours nil) or hours per day.
type capLeave struct {
	start, end schedule.Day
	hours      *float64
}

// capAssignment is planned hours on one item.
type capAssignment struct {
	projectKey, projectName string
	start, finish           *schedule.Day
	hours                   float64
	cal                     *schedule.Calendar
}

// dayCapacity is a resource's capacity on a day.
func dayCapacity(cal *schedule.Calendar, dayHours map[schedule.Day]float64, daily float64, leaves []capLeave, d schedule.Day) (capacity, leave float64) {
	if !cal.IsWorking(d) {
		return 0, 0
	}
	c := daily
	if h, ok := dayHours[d]; ok && h < c {
		c = h
	}
	for _, l := range leaves {
		if d >= l.start && d <= l.end {
			off := c
			if l.hours != nil && *l.hours < c {
				off = *l.hours
			}
			return c - off, off
		}
	}
	return c, 0
}

// days are the working days of start..finish in the project's calendar (just
// the start when there is none).
func (a capAssignment) days() []schedule.Day {
	if a.start == nil {
		return nil
	}
	finish := *a.start
	if a.finish != nil && *a.finish > finish {
		finish = *a.finish
	}
	var days []schedule.Day
	for d := *a.start; d <= finish; d++ {
		if a.cal.IsWorking(d) {
			days = append(days, d)
		}
	}
	if len(days) == 0 {
		return []schedule.Day{*a.start}
	}
	return days
}

// spread returns an assignment's hours per day over the working days of
// start..finish (all on start when there is none).
func spread(a capAssignment) map[schedule.Day]float64 {
	out := map[schedule.Day]float64{}
	if a.start == nil || a.hours == 0 {
		return out
	}
	days := a.days()
	per := a.hours / float64(len(days))
	for _, d := range days {
		out[d] += per
	}
	return out
}

// capacityRow computes one resource over the weeks starting at from.
func capacityRow(from schedule.Day, weeks int, cal *schedule.Calendar, dayHours map[schedule.Day]float64, daily float64, leaves []capLeave, as []capAssignment) CapacityRow {
	row := CapacityRow{Weeks: make([]CapacityWeek, weeks), Projects: []ProjectLoad{}}
	to := from + schedule.Day(weeks*7) - 1
	for d := from; d <= to; d++ {
		c, l := dayCapacity(cal, dayHours, daily, leaves, d)
		w := &row.Weeks[int(d-from)/7]
		w.Capacity += c
		w.Leave += l
	}
	byProject := map[string]*ProjectLoad{}
	for _, a := range as {
		if a.start == nil {
			row.Unscheduled += a.hours
			continue
		}
		for d, h := range spread(a) {
			if d < from || d > to {
				continue
			}
			i := int(d-from) / 7
			row.Weeks[i].Load += h
			p := byProject[a.projectKey]
			if p == nil {
				p = &ProjectLoad{ProjectKey: a.projectKey, Name: a.projectName, Hours: make([]float64, weeks)}
				byProject[a.projectKey] = p
			}
			p.Hours[i] += h
		}
	}
	for i := range row.Weeks {
		w := &row.Weeks[i]
		w.Capacity, w.Leave, w.Load = round2(w.Capacity), round2(w.Leave), round2(w.Load)
		w.Percent = pct(w.Load, w.Capacity)
		row.Capacity += w.Capacity
		row.Load += w.Load
		if w.Load > w.Capacity+0.005 {
			row.Overloaded++
		}
	}
	row.Capacity, row.Load, row.Unscheduled = round2(row.Capacity), round2(row.Load), round2(row.Unscheduled)
	row.Percent = pct(row.Load, row.Capacity)
	for _, p := range byProject {
		for i := range p.Hours {
			p.Hours[i] = round2(p.Hours[i])
			p.Total += p.Hours[i]
		}
		p.Total = round2(p.Total)
		row.Projects = append(row.Projects, *p)
	}
	sort.Slice(row.Projects, func(i, j int) bool { return row.Projects[i].ProjectKey < row.Projects[j].ProjectKey })
	return row
}

// defaultCalendarID is the tenant's default calendar, if any.
func defaultCalendarID(ctx context.Context, tx pgx.Tx) (*string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM calendar WHERE is_default`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &id, err
}

// calendarExceptions returns the exception days of a calendar and its parents
// (the nearest calendar's entry wins): working hours set on working days, and
// the note of each day off ("" = none).
func calendarExceptions(ctx context.Context, tx pgx.Tx, calendarID *string) (hours map[schedule.Day]float64, holidays map[schedule.Day]string, err error) {
	hours, holidays = map[schedule.Day]float64{}, map[schedule.Day]string{}
	if calendarID == nil {
		return hours, holidays, nil
	}
	rows, err := tx.Query(ctx, `
		WITH RECURSIVE chain(id, depth) AS (
			SELECT $1::uuid, 0
			UNION ALL
			SELECT c.parent_id, chain.depth + 1 FROM calendar c JOIN chain ON c.id = chain.id
			WHERE c.parent_id IS NOT NULL AND chain.depth < 20
		)
		SELECT DISTINCT ON (e.day) to_char(e.day, 'YYYY-MM-DD'), e.is_working, e.hours::float8, coalesce(e.note, '')
		FROM calendar_exception e JOIN chain ON chain.id = e.calendar_id
		ORDER BY e.day, chain.depth`, *calendarID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ds, note string
		var working bool
		var h *float64
		if err := rows.Scan(&ds, &working, &h, &note); err != nil {
			return nil, nil, err
		}
		d, err := schedule.ParseDay(ds)
		if err != nil {
			return nil, nil, err
		}
		if !working {
			holidays[d] = note
		} else if h != nil {
			hours[d] = *h
		}
	}
	return hours, holidays, rows.Err()
}

func parseDayPtr(s *string) (*schedule.Day, error) {
	if s == nil {
		return nil, nil
	}
	d, err := schedule.ParseDay(*s)
	return &d, err
}

// Capacity returns the resource load heatmap for weeks weeks from the week
// holding from ("" = this week).
func (s *Service) Capacity(ctx context.Context, a Actor, from string, weeks int) (CapacityReport, error) {
	if weeks == 0 {
		weeks = 12
	}
	if weeks < 1 || weeks > maxCapacityWeeks {
		return CapacityReport{}, apperr.Invalid("weeks", "must be between 1 and 26")
	}
	start, err := weekOf(from)
	if err != nil {
		return CapacityReport{}, apperr.Invalid("from", "must be a date in YYYY-MM-DD form")
	}
	first := schedule.DayOf(start.Year(), start.Month(), start.Day())
	last := first + schedule.Day(weeks*7) - 1
	out := CapacityReport{From: first.String(), To: last.String(), Rows: []CapacityRow{}}
	for i := 0; i < weeks; i++ {
		out.Weeks = append(out.Weeks, start.AddDate(0, 0, 7*i).Format(time.DateOnly))
	}
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		def, err := defaultCalendarID(ctx, tx)
		if err != nil {
			return err
		}
		type res struct {
			r     Resource
			calID *string
		}
		q := `SELECT ` + resourceCols + ` FROM resource`
		var args []any
		if !a.Can(perm.ReportsAll) {
			q += ` WHERE user_id = $1`
			args = append(args, a.UserID)
		}
		rows, err := tx.Query(ctx, q+` ORDER BY lower(display_name), id LIMIT `+strconv.Itoa(maxCapacityResources), args...)
		if err != nil {
			return err
		}
		var rs []res
		for rows.Next() {
			r, err := scanResource(rows)
			if err != nil {
				rows.Close()
				return err
			}
			cal := r.CalendarID
			if cal == nil {
				cal = def
			}
			rs = append(rs, res{r, cal})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(rs) == 0 {
			return nil
		}
		ids := make([]string, len(rs))
		for i, r := range rs {
			ids[i] = r.r.ID
		}
		// Leave in range.
		leaves := map[string][]capLeave{}
		lr, err := tx.Query(ctx, `SELECT resource_id, to_char(start_date, 'YYYY-MM-DD'), to_char(end_date, 'YYYY-MM-DD'), hours::float8
			FROM resource_leave WHERE resource_id = ANY($1) AND end_date >= $2::date AND start_date <= $3::date`, ids, out.From, out.To)
		if err != nil {
			return err
		}
		for lr.Next() {
			var rid, sd, ed string
			var l capLeave
			if err := lr.Scan(&rid, &sd, &ed, &l.hours); err != nil {
				lr.Close()
				return err
			}
			if l.start, err = schedule.ParseDay(sd); err == nil {
				l.end, err = schedule.ParseDay(ed)
			}
			if err != nil {
				lr.Close()
				return err
			}
			leaves[rid] = append(leaves[rid], l)
		}
		lr.Close()
		if err := lr.Err(); err != nil {
			return err
		}
		// Assignments overlapping the range, or without dates.
		type asgRow struct {
			rid, pid, pkey, pname string
			pcal                  *string
			start, finish         *string
			hours                 float64
		}
		ar, err := tx.Query(ctx, `SELECT asg.resource_id, p.id, p.key, p.name, p.calendar_id,
				to_char(w.start_date, 'YYYY-MM-DD'), to_char(w.finish_date, 'YYYY-MM-DD'), asg.planned_hours::float8
			FROM assignment asg JOIN work_item w ON w.id = asg.work_item_id JOIN project p ON p.id = w.project_id
			WHERE asg.resource_id = ANY($1) AND w.deleted_at IS NULL AND p.archived_at IS NULL AND asg.planned_hours > 0
			  AND (w.start_date IS NULL OR (w.start_date <= $3::date AND coalesce(w.finish_date, w.start_date) >= $2::date))`, ids, out.From, out.To)
		if err != nil {
			return err
		}
		var asgs []asgRow
		for ar.Next() {
			var x asgRow
			if err := ar.Scan(&x.rid, &x.pid, &x.pkey, &x.pname, &x.pcal, &x.start, &x.finish, &x.hours); err != nil {
				ar.Close()
				return err
			}
			asgs = append(asgs, x)
		}
		ar.Close()
		if err := ar.Err(); err != nil {
			return err
		}
		cals := map[string]*schedule.Calendar{}
		calOf := func(id *string) (*schedule.Calendar, error) {
			k := ""
			if id != nil {
				k = *id
			}
			if c, ok := cals[k]; ok {
				return c, nil
			}
			c, err := loadCalendar(ctx, tx, id)
			cals[k] = c
			return c, err
		}
		byRes := map[string][]capAssignment{}
		for _, x := range asgs {
			cal, err := calOf(x.pcal)
			if err != nil {
				return err
			}
			c := capAssignment{projectKey: x.pkey, projectName: x.pname, hours: x.hours, cal: cal}
			if c.start, err = parseDayPtr(x.start); err != nil {
				return err
			}
			if c.finish, err = parseDayPtr(x.finish); err != nil {
				return err
			}
			byRes[x.rid] = append(byRes[x.rid], c)
		}
		hours := map[string]map[schedule.Day]float64{}
		for _, r := range rs {
			cal, err := calOf(r.calID)
			if err != nil {
				return err
			}
			k := ""
			if r.calID != nil {
				k = *r.calID
			}
			dh, ok := hours[k]
			if !ok {
				if dh, _, err = calendarExceptions(ctx, tx, r.calID); err != nil {
					return err
				}
				hours[k] = dh
			}
			row := capacityRow(first, weeks, cal, dh, r.r.DailyCapacityHours, leaves[r.r.ID], byRes[r.r.ID])
			row.ResourceID, row.Name, row.RoleName, row.Department, row.Generic, row.DailyHours =
				r.r.ID, r.r.DisplayName, r.r.RoleName, r.r.Department, r.r.Generic, r.r.DailyCapacityHours
			out.Rows = append(out.Rows, row)
		}
		return nil
	})
	return out, err
}
