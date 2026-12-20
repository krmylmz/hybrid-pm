package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Working calendars and personal leave (FR-404, ADR 0024).
//
//   - Admin and PMO define calendars: working weekdays, hours per day,
//     exceptions (holidays, extra working days), an optional parent whose
//     exceptions apply unless the child overrides the day.
//   - One calendar per tenant may be the default: projects and resources
//     without a calendar use it (else Monday–Friday, 8 h).
//   - Built-in holidays: the fixed-date national holidays of TR and KR can be
//     added for a year. Movable religious / lunar holidays are entered by hand.
//   - Leave: whole or part days per resource. People record their own leave;
//     admin and PMO record anyone's.

type Calendar struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	ParentID    *string   `json:"parent_id"`
	WorkingDays []int     `json:"working_days"` // ISO, 1 = Monday .. 7 = Sunday
	HoursPerDay float64   `json:"hours_per_day"`
	IsDefault   bool      `json:"is_default"`
	Country     *string   `json:"country"`
	CreatedAt   time.Time `json:"created_at"`
	Exceptions  int       `json:"exception_count"`
}

type CalendarInput struct {
	Name        string   `json:"name"`
	ParentID    *string  `json:"parent_id"`
	WorkingDays []int    `json:"working_days"`  // default Monday–Friday
	HoursPerDay *float64 `json:"hours_per_day"` // default 8
	IsDefault   bool     `json:"is_default"`
	Country     *string  `json:"country"`
}

type CalendarPatch struct {
	Name        Opt[string]  `json:"name"`
	ParentID    Opt[string]  `json:"parent_id"`
	WorkingDays Opt[[]int]   `json:"working_days"`
	HoursPerDay Opt[float64] `json:"hours_per_day"`
	IsDefault   Opt[bool]    `json:"is_default"`
	Country     Opt[string]  `json:"country"`
}

// CalendarException is one day that differs from the weekly pattern.
type CalendarException struct {
	Day     string   `json:"day"`
	Working bool     `json:"working"`
	Hours   *float64 `json:"hours"` // working hours on a working exception day
	Note    *string  `json:"note"`
}

// CalendarDetail is a calendar with its own exceptions in a year.
type CalendarDetail struct {
	Calendar
	Year       int                 `json:"year"`
	Exceptions []CalendarException `json:"exceptions"`
}

// Leave is time off of one resource.
type Leave struct {
	ID         string    `json:"id"`
	ResourceID string    `json:"resource_id"`
	Resource   string    `json:"resource"`
	StartDate  string    `json:"start_date"`
	EndDate    string    `json:"end_date"`
	Hours      *float64  `json:"hours"` // per day; nil = whole days
	Kind       string    `json:"kind"`
	Note       *string   `json:"note"`
	CreatedAt  time.Time `json:"created_at"`
}

type LeaveInput struct {
	StartDate string   `json:"start_date"`
	EndDate   string   `json:"end_date"` // default: start date
	Hours     *float64 `json:"hours"`
	Kind      string   `json:"kind"` // default annual
	Note      *string  `json:"note"`
}

var leaveKinds = map[string]bool{"annual": true, "sick": true, "training": true, "other": true}

// fixedHolidays are the national holidays on the same date every year.
// Movable ones (Ramazan / Kurban Bayramı, Seollal, Chuseok, Buddha's
// Birthday, substitute holidays) change yearly and are entered by hand.
var fixedHolidays = map[string][]struct{ md, name string }{
	"TR": {
		{"01-01", "Yılbaşı"},
		{"04-23", "Ulusal Egemenlik ve Çocuk Bayramı"},
		{"05-01", "Emek ve Dayanışma Günü"},
		{"05-19", "Atatürk'ü Anma, Gençlik ve Spor Bayramı"},
		{"07-15", "Demokrasi ve Millî Birlik Günü"},
		{"08-30", "Zafer Bayramı"},
		{"10-29", "Cumhuriyet Bayramı"},
	},
	"KR": {
		{"01-01", "New Year's Day"},
		{"03-01", "Independence Movement Day"},
		{"05-05", "Children's Day"},
		{"06-06", "Memorial Day"},
		{"08-15", "Liberation Day"},
		{"10-03", "National Foundation Day"},
		{"10-09", "Hangul Day"},
		{"12-25", "Christmas Day"},
	},
}

// holidaysOf lists the built-in holidays of a country in a year.
func holidaysOf(country string, year int) []CalendarException {
	out := []CalendarException{}
	for _, h := range fixedHolidays[country] {
		name := h.name
		out = append(out, CalendarException{Day: fmt.Sprintf("%04d-%s", year, h.md), Note: &name})
	}
	return out
}

func requireCalendarAdmin(a Actor) error {
	if !a.Can(perm.CalendarsManage) {
		return apperr.Forbidden("only admins and the PMO manage calendars")
	}
	return nil
}

func checkWorkingDays(days []int) error {
	if len(days) == 0 {
		return apperr.Invalid("working_days", "needs at least one working weekday")
	}
	for _, d := range days {
		if d < 1 || d > 7 {
			return apperr.Invalid("working_days", "weekdays are 1 (Monday) to 7 (Sunday)")
		}
	}
	return nil
}

func checkDayHours(field string, h *float64) error {
	if h != nil && (*h <= 0 || *h > 24) {
		return apperr.Invalid(field, "must be more than 0 and at most 24")
	}
	return nil
}

func checkCountry(c *string) error {
	if c != nil && fixedHolidays[*c] == nil {
		return apperr.Invalid("country", "supported countries: TR, KR")
	}
	return nil
}

const calendarCols = `c.id, c.name, c.parent_id, c.working_days, c.hours_per_day::float8, c.is_default, c.country, c.created_at,
	(SELECT count(*) FROM calendar_exception e WHERE e.calendar_id = c.id)`

func scanCalendar(row pgx.Row) (Calendar, error) {
	var c Calendar
	var days []int16
	err := row.Scan(&c.ID, &c.Name, &c.ParentID, &days, &c.HoursPerDay, &c.IsDefault, &c.Country, &c.CreatedAt, &c.Exceptions)
	for _, d := range days {
		c.WorkingDays = append(c.WorkingDays, int(d))
	}
	slices.Sort(c.WorkingDays)
	return c, err
}

func getCalendar(ctx context.Context, tx pgx.Tx, id string) (Calendar, error) {
	if !uuidRe.MatchString(id) {
		return Calendar{}, apperr.NotFound("calendar")
	}
	c, err := scanCalendar(tx.QueryRow(ctx, `SELECT `+calendarCols+` FROM calendar c WHERE c.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperr.NotFound("calendar")
	}
	return c, err
}

// checkCalendarParent rejects a missing parent and a parent chain that comes back to id.
func checkCalendarParent(ctx context.Context, tx pgx.Tx, id string, parent *string) error {
	if err := checkRef(ctx, tx, "parent_id", `SELECT 1 FROM calendar WHERE id = $1`, parent); err != nil || parent == nil {
		return err
	}
	for p, depth := *parent, 0; p != ""; depth++ {
		if p == id || depth > 20 {
			return apperr.Invalid("parent_id", "calendar parents must not form a cycle")
		}
		var next *string
		if err := tx.QueryRow(ctx, `SELECT parent_id FROM calendar WHERE id = $1`, p).Scan(&next); err != nil {
			return err
		}
		p = ""
		if next != nil {
			p = *next
		}
	}
	return nil
}

func calendarErr(err error) error {
	if isUnique(err) {
		return apperr.Conflict("calendar_name_taken", "a calendar with this name exists")
	}
	return mapDBError(err)
}

// ListCalendars returns every calendar of the tenant (everyone reads them).
func (s *Service) ListCalendars(ctx context.Context, a Actor) ([]Calendar, error) {
	out := []Calendar{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+calendarCols+` FROM calendar c ORDER BY c.is_default DESC, lower(c.name)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanCalendar(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// GetCalendar returns a calendar with its own exceptions in a year (0 = this year).
func (s *Service) GetCalendar(ctx context.Context, a Actor, id string, year int) (CalendarDetail, error) {
	if year == 0 {
		year = time.Now().UTC().Year()
	}
	if year < 1900 || year > 2200 {
		return CalendarDetail{}, apperr.Invalid("year", "must be between 1900 and 2200")
	}
	out := CalendarDetail{Year: year, Exceptions: []CalendarException{}}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		c, err := getCalendar(ctx, tx, id)
		if err != nil {
			return err
		}
		out.Calendar = c
		rows, err := tx.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD'), is_working, hours::float8, note FROM calendar_exception
			WHERE calendar_id = $1 AND extract(year FROM day) = $2 ORDER BY day`, c.ID, year)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e CalendarException
			if err := rows.Scan(&e.Day, &e.Working, &e.Hours, &e.Note); err != nil {
				return err
			}
			out.Exceptions = append(out.Exceptions, e)
		}
		return rows.Err()
	})
	return out, err
}

// CreateCalendar adds a calendar (admin / PMO).
func (s *Service) CreateCalendar(ctx context.Context, a Actor, in CalendarInput) (Calendar, error) {
	if err := requireCalendarAdmin(a); err != nil {
		return Calendar{}, err
	}
	in.Name = trimmed(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return Calendar{}, apperr.Invalid("name", "required, at most 100 characters")
	}
	if in.WorkingDays == nil {
		in.WorkingDays = []int{1, 2, 3, 4, 5}
	}
	if err := checkWorkingDays(in.WorkingDays); err != nil {
		return Calendar{}, err
	}
	hpd := 8.0
	if in.HoursPerDay != nil {
		hpd = *in.HoursPerDay
	}
	if err := checkDayHours("hours_per_day", &hpd); err != nil {
		return Calendar{}, err
	}
	if err := checkCountry(in.Country); err != nil {
		return Calendar{}, err
	}
	var c Calendar
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if err := checkRef(ctx, tx, "parent_id", `SELECT 1 FROM calendar WHERE id = $1`, in.ParentID); err != nil {
			return err
		}
		if in.IsDefault {
			if _, err := tx.Exec(ctx, `UPDATE calendar SET is_default = false WHERE is_default`); err != nil {
				return err
			}
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO calendar (tenant_id, name, parent_id, working_days, hours_per_day, is_default, country)
			VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $6) RETURNING id`,
			in.Name, in.ParentID, in.WorkingDays, hpd, in.IsDefault, in.Country).Scan(&id); err != nil {
			return calendarErr(err)
		}
		var err error
		if c, err = getCalendar(ctx, tx, id); err != nil {
			return err
		}
		return audit(ctx, tx, a, "calendar", id, "create", nil, c)
	})
	return c, err
}

// UpdateCalendar changes a calendar (admin / PMO).
func (s *Service) UpdateCalendar(ctx context.Context, a Actor, id string, in CalendarPatch) (Calendar, error) {
	if err := requireCalendarAdmin(a); err != nil {
		return Calendar{}, err
	}
	var c Calendar
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := getCalendar(ctx, tx, id)
		if err != nil {
			return err
		}
		u := &update{}
		if in.Name.Set {
			n := trimmed(in.Name.V)
			if !in.Name.Valid || n == "" || len(n) > 100 {
				return apperr.Invalid("name", "required, at most 100 characters")
			}
			u.set("name", "", n)
		}
		if in.ParentID.Set {
			if err := checkCalendarParent(ctx, tx, before.ID, ptrOf(in.ParentID)); err != nil {
				return err
			}
			u.set("parent_id", "::uuid", in.ParentID.arg())
		}
		if in.WorkingDays.Set {
			if err := checkWorkingDays(in.WorkingDays.V); err != nil {
				return err
			}
			u.set("working_days", "", in.WorkingDays.V)
		}
		if in.HoursPerDay.Set {
			if !in.HoursPerDay.Valid {
				return apperr.Invalid("hours_per_day", "required")
			}
			if err := checkDayHours("hours_per_day", &in.HoursPerDay.V); err != nil {
				return err
			}
			u.set("hours_per_day", "", in.HoursPerDay.V)
		}
		if in.Country.Set {
			if err := checkCountry(ptrOf(in.Country)); err != nil {
				return err
			}
			u.set("country", "", in.Country.arg())
		}
		if in.IsDefault.Set {
			on := in.IsDefault.Valid && in.IsDefault.V
			if on {
				if _, err := tx.Exec(ctx, `UPDATE calendar SET is_default = false WHERE is_default AND id <> $1`, before.ID); err != nil {
					return err
				}
			}
			u.set("is_default", "", on)
		}
		if len(u.sets) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE calendar SET `+u.clause()+` WHERE id = `+u.bind(before.ID), u.args...); err != nil {
				return calendarErr(err)
			}
		}
		if c, err = getCalendar(ctx, tx, before.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "calendar", c.ID, "update", before, c)
	})
	return c, err
}

// DeleteCalendar removes a calendar that no project, resource or calendar uses.
func (s *Service) DeleteCalendar(ctx context.Context, a Actor, id string) error {
	if err := requireCalendarAdmin(a); err != nil {
		return err
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := getCalendar(ctx, tx, id)
		if err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM project WHERE calendar_id = $1)
			OR EXISTS (SELECT 1 FROM resource WHERE calendar_id = $1)
			OR EXISTS (SELECT 1 FROM calendar WHERE parent_id = $1)`, before.ID).Scan(&used); err != nil {
			return err
		}
		if used {
			return apperr.Conflict("calendar_in_use", "a project, resource or calendar uses this calendar")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM calendar WHERE id = $1`, before.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "calendar", before.ID, "delete", before, nil)
	})
}

// SetCalendarDay stores an exception day (holiday or extra working day).
func (s *Service) SetCalendarDay(ctx context.Context, a Actor, id string, in CalendarException) (CalendarException, error) {
	if err := requireCalendarAdmin(a); err != nil {
		return in, err
	}
	if err := checkDate("day", &in.Day); err != nil || in.Day == "" {
		return in, apperr.Invalid("day", "must be a date in YYYY-MM-DD form")
	}
	if !in.Working {
		in.Hours = nil
	}
	if err := checkDayHours("hours", in.Hours); err != nil {
		return in, err
	}
	if in.Note != nil {
		n := trimmed(*in.Note)
		if len(n) > 200 {
			return in, apperr.Invalid("note", "at most 200 characters")
		}
		in.Note = &n
		if n == "" {
			in.Note = nil
		}
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		c, err := getCalendar(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO calendar_exception (tenant_id, calendar_id, day, is_working, hours, note)
			VALUES (app.current_tenant(), $1, $2, $3, $4, $5)
			ON CONFLICT (calendar_id, day) DO UPDATE SET is_working = EXCLUDED.is_working, hours = EXCLUDED.hours, note = EXCLUDED.note`,
			c.ID, in.Day, in.Working, in.Hours, in.Note); err != nil {
			return mapDBError(err)
		}
		return audit(ctx, tx, a, "calendar_exception", c.ID, "set", nil, map[string]any{"calendar_id": c.ID, "day": in.Day, "working": in.Working, "hours": in.Hours, "note": in.Note})
	})
	return in, err
}

// DeleteCalendarDay removes an exception day.
func (s *Service) DeleteCalendarDay(ctx context.Context, a Actor, id, day string) error {
	if err := requireCalendarAdmin(a); err != nil {
		return err
	}
	if err := checkDate("day", &day); err != nil {
		return err
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		c, err := getCalendar(ctx, tx, id)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM calendar_exception WHERE calendar_id = $1 AND day = $2`, c.ID, day)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("calendar day")
		}
		return audit(ctx, tx, a, "calendar_exception", c.ID, "delete", map[string]any{"calendar_id": c.ID, "day": day}, nil)
	})
}

// AddHolidays adds the built-in holidays of the calendar's country for a
// year; days already set are kept. Returns how many were added.
func (s *Service) AddHolidays(ctx context.Context, a Actor, id string, year int) (int, error) {
	if err := requireCalendarAdmin(a); err != nil {
		return 0, err
	}
	if year < 1900 || year > 2200 {
		return 0, apperr.Invalid("year", "must be between 1900 and 2200")
	}
	added := 0
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		c, err := getCalendar(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Country == nil {
			return apperr.Invalid("country", "set the calendar's country first")
		}
		for _, h := range holidaysOf(*c.Country, year) {
			tag, err := tx.Exec(ctx, `INSERT INTO calendar_exception (tenant_id, calendar_id, day, is_working, note)
				VALUES (app.current_tenant(), $1, $2, false, $3) ON CONFLICT (calendar_id, day) DO NOTHING`, c.ID, h.Day, h.Note)
			if err != nil {
				return err
			}
			added += int(tag.RowsAffected())
		}
		return audit(ctx, tx, a, "calendar", c.ID, "holidays", nil, map[string]any{"country": *c.Country, "year": year, "added": added})
	})
	return added, err
}

// leaveResource resolves a resource for leave: "me" is the caller's own
// (created on first use); others need admin / PMO.
func leaveResource(ctx context.Context, tx pgx.Tx, a Actor, ref string, create bool) (string, error) {
	if ref == "me" {
		return myResource(ctx, tx, a, create)
	}
	r, err := getResource(ctx, tx, ref)
	if err != nil {
		return "", err
	}
	if a.Can(perm.CalendarsManage) || (r.UserID != nil && *r.UserID == a.UserID) {
		return r.ID, nil
	}
	return "", apperr.NotFound("resource")
}

const leaveCols = `l.id, l.resource_id, r.display_name, to_char(l.start_date, 'YYYY-MM-DD'), to_char(l.end_date, 'YYYY-MM-DD'),
	l.hours::float8, l.kind, l.note, l.created_at`

func scanLeave(row pgx.Row) (Leave, error) {
	var l Leave
	err := row.Scan(&l.ID, &l.ResourceID, &l.Resource, &l.StartDate, &l.EndDate, &l.Hours, &l.Kind, &l.Note, &l.CreatedAt)
	return l, err
}

// ListLeaves returns leave overlapping [from, to]: one resource ("me" or an
// id), or everyone's for admin / PMO when resource is "".
func (s *Service) ListLeaves(ctx context.Context, a Actor, resource, from, to string) ([]Leave, error) {
	for _, d := range []struct{ f, v string }{{"from", from}, {"to", to}} {
		if d.v != "" {
			if err := checkDate(d.f, &d.v); err != nil {
				return nil, err
			}
		}
	}
	out := []Leave{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var rid *string
		if resource != "" {
			id, err := leaveResource(ctx, tx, a, resource, false)
			if err != nil || id == "" {
				return err
			}
			rid = &id
		} else if !a.Can(perm.CalendarsManage) {
			return apperr.Forbidden("only admins and the PMO see everyone's leave")
		}
		rows, err := tx.Query(ctx, `SELECT `+leaveCols+` FROM resource_leave l JOIN resource r ON r.id = l.resource_id
			WHERE ($1::uuid IS NULL OR l.resource_id = $1) AND ($2 = '' OR l.end_date >= $2::date) AND ($3 = '' OR l.start_date <= $3::date)
			ORDER BY l.start_date, r.display_name LIMIT 2000`, rid, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			l, err := scanLeave(rows)
			if err != nil {
				return err
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

// CreateLeave records leave; overlapping leave of the same resource is refused.
func (s *Service) CreateLeave(ctx context.Context, a Actor, resource string, in LeaveInput) (Leave, error) {
	if err := checkDate("start_date", &in.StartDate); err != nil || in.StartDate == "" {
		return Leave{}, apperr.Invalid("start_date", "must be a date in YYYY-MM-DD form")
	}
	if in.EndDate == "" {
		in.EndDate = in.StartDate
	}
	if err := checkDate("end_date", &in.EndDate); err != nil {
		return Leave{}, err
	}
	sd, _ := time.Parse(time.DateOnly, in.StartDate)
	ed, _ := time.Parse(time.DateOnly, in.EndDate)
	if ed.Before(sd) || ed.Sub(sd) > 366*24*time.Hour {
		return Leave{}, apperr.Invalid("end_date", "must be on or after the start date, at most a year later")
	}
	if err := checkDayHours("hours", in.Hours); err != nil {
		return Leave{}, err
	}
	if in.Kind == "" {
		in.Kind = "annual"
	}
	if !leaveKinds[in.Kind] {
		return Leave{}, apperr.Invalid("kind", "must be annual, sick, training or other")
	}
	if in.Note != nil && len(trimmed(*in.Note)) > 200 {
		return Leave{}, apperr.Invalid("note", "at most 200 characters")
	}
	var l Leave
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rid, err := leaveResource(ctx, tx, a, resource, true)
		if err != nil {
			return err
		}
		var overlap bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM resource_leave WHERE resource_id = $1
			AND start_date <= $3::date AND end_date >= $2::date)`, rid, in.StartDate, in.EndDate).Scan(&overlap); err != nil {
			return err
		}
		if overlap {
			return apperr.Conflict("leave_overlap", "leave already recorded on some of these days")
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO resource_leave (tenant_id, resource_id, start_date, end_date, hours, kind, note, created_by)
			VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			rid, in.StartDate, in.EndDate, in.Hours, in.Kind, nullIfBlank(in.Note), nilIfEmpty(a.UserID)).Scan(&id); err != nil {
			return mapDBError(err)
		}
		if l, err = scanLeave(tx.QueryRow(ctx, `SELECT `+leaveCols+` FROM resource_leave l JOIN resource r ON r.id = l.resource_id WHERE l.id = $1`, id)); err != nil {
			return err
		}
		return audit(ctx, tx, a, "resource_leave", id, "create", nil, l)
	})
	return l, err
}

// DeleteLeave removes leave (own, or anyone's for admin / PMO).
func (s *Service) DeleteLeave(ctx context.Context, a Actor, id string) error {
	if !uuidRe.MatchString(id) {
		return apperr.NotFound("leave")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var l Leave
		var owner *string
		err := tx.QueryRow(ctx, `SELECT `+leaveCols+`, r.user_id FROM resource_leave l JOIN resource r ON r.id = l.resource_id WHERE l.id = $1`, id).
			Scan(&l.ID, &l.ResourceID, &l.Resource, &l.StartDate, &l.EndDate, &l.Hours, &l.Kind, &l.Note, &l.CreatedAt, &owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("leave")
		}
		if err != nil {
			return err
		}
		if !a.Can(perm.CalendarsManage) && (owner == nil || *owner != a.UserID) {
			return apperr.NotFound("leave")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM resource_leave WHERE id = $1`, l.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "resource_leave", l.ID, "delete", l, nil)
	})
}
