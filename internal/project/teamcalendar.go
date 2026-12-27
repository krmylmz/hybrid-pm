package project

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Team calendar (ADR 0051): person x day, which project each person works on,
// days off and leave, and the free days left.
//
//   - Work = resource assignments and items the person is the assignee of,
//     over the working days of the item's saved start..finish. Assignments
//     carry hours (spread evenly, as in the capacity heatmap).
//   - A day off or a whole day of leave hides the planned work of that day;
//     the absence says so (planned) because the plan needs attention.
//   - A trip (ADR 0052; active or completed) shows as such on every day,
//     weekends too, and keeps the day's work. It is never a free day. Where
//     it goes is for the person and those who see the project's trips.
//   - Who sees whom: roles with reports.all or project.all see everyone;
//     others themselves and the people of the projects they can see. Projects
//     the caller cannot see are masked ("busy elsewhere"), and the kind of
//     leave is only for the person and those who manage leave.

const (
	maxTeamCalendarDays = 371
	// Item titles are only sent for ranges a person reads day by day.
	maxTeamCalendarItemDays = 31
)

// TeamBar is work on one project over consecutive days with the same hours.
type TeamBar struct {
	ProjectKey string     `json:"project_key"` // "" = a project the caller cannot see
	From       string     `json:"from"`
	To         string     `json:"to"`
	Hours      *float64   `json:"hours"` // per day; nil = no planned hours
	Items      []TeamItem `json:"items,omitempty"`
}

// TeamItem is one work item behind a bar (ranges up to 31 days).
type TeamItem struct {
	Key   string   `json:"key"`
	Title string   `json:"title"`
	Hours *float64 `json:"hours"`
}

// TeamAbsence is consecutive days off, on holiday or on leave.
type TeamAbsence struct {
	Kind      string   `json:"kind"` // off (weekly pattern), holiday, leave, trip
	From      string   `json:"from"`
	To        string   `json:"to"`
	Note      string   `json:"note"`       // holiday name, or where the trip goes
	LeaveKind *string  `json:"leave_kind"` // nil when the caller may not know
	Hours     *float64 `json:"hours"`      // part-day leave, hours per day
	Planned   bool     `json:"planned"`    // work is planned on these days
}

// TeamRow is one resource.
type TeamRow struct {
	ResourceID string        `json:"resource_id"`
	Name       string        `json:"name"`
	RoleName   *string       `json:"role_name"`
	Department *string       `json:"department"`
	Generic    bool          `json:"generic"`
	Me         bool          `json:"me"`
	Bars       []TeamBar     `json:"bars"`
	Absences   []TeamAbsence `json:"absences"`
	BusyDays   int           `json:"busy_days"`
	FreeDays   int           `json:"free_days"`
	LeaveDays  int           `json:"leave_days"` // whole days
}

// TeamProject is a project on the calendar; slot picks its colour.
type TeamProject struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Slot int    `json:"slot"`
}

// TeamCalendar is the whole view.
type TeamCalendar struct {
	From     string        `json:"from"`
	To       string        `json:"to"`
	Scope    string        `json:"scope"` // all, team, own
	Projects []TeamProject `json:"projects"`
	Rows     []TeamRow     `json:"rows"`
}

// teamLeave is a leave record with its kind ("" = not shown to the caller).
type teamLeave struct {
	capLeave
	kind string
}

// teamTrip is a trip; place "" = not for the caller.
type teamTrip struct {
	start, end schedule.Day
	place      string
}

// teamWork is one item a person works on; projectKey "" = masked.
type teamWork struct {
	capAssignment
	itemKey, title string
}

// teamDay is the work of one project on one day.
type teamDay struct {
	hours *float64
	items []TeamItem
}

func addHours(a, b *float64) *float64 {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	v := *a + *b
	return &v
}

func sameHours(a, b *float64) bool {
	return a == b || (a != nil && b != nil && round2(*a) == round2(*b))
}

// teamRow lays out one person's days in from..to.
func teamRow(from, to schedule.Day, cal *schedule.Calendar, dayHours map[schedule.Day]float64, holidays map[schedule.Day]string, daily float64, leaves []teamLeave, trips []teamTrip, work []teamWork, withItems bool) TeamRow {
	row := TeamRow{Bars: []TeamBar{}, Absences: []TeamAbsence{}}
	byDay := map[schedule.Day]map[string]*teamDay{}
	for _, w := range work {
		days := w.days()
		var per *float64
		if w.hours > 0 {
			v := w.hours / float64(len(days))
			per = &v
		}
		for _, d := range days {
			if d < from || d > to {
				continue
			}
			if byDay[d] == nil {
				byDay[d] = map[string]*teamDay{}
			}
			x := byDay[d][w.projectKey]
			if x == nil {
				x = &teamDay{}
				byDay[d][w.projectKey] = x
			}
			x.hours = addHours(x.hours, per)
			if withItems && w.projectKey != "" {
				x.items = append(x.items, TeamItem{Key: w.itemKey, Title: w.title, Hours: per})
			}
		}
	}

	lastAbsence := -1        // index of the absence that ended yesterday
	open := map[string]int{} // project -> index of the bar that ended yesterday
	for d := from; d <= to; d++ {
		planned := len(byDay[d]) > 0
		a, whole := absenceOn(cal, dayHours, holidays, daily, leaves, d)
		trip := false
		if a == nil || a.Kind == "off" || a.Kind == "holiday" {
			for _, t := range trips {
				if d >= t.start && d <= t.end {
					a, trip = &TeamAbsence{Kind: "trip", Note: t.place}, true
					break
				}
			}
		}
		if a == nil {
			lastAbsence = -1
		} else {
			a.Planned = planned && !trip
			if n := lastAbsence; n >= 0 && row.Absences[n].Kind == a.Kind && row.Absences[n].Note == a.Note && row.Absences[n].Planned == a.Planned &&
				sameHours(row.Absences[n].Hours, a.Hours) && equalPtr(row.Absences[n].LeaveKind, a.LeaveKind) {
				row.Absences[n].To = d.String()
			} else {
				a.From, a.To = d.String(), d.String()
				row.Absences = append(row.Absences, *a)
				lastAbsence = len(row.Absences) - 1
			}
		}
		if whole {
			if a.Kind == "leave" {
				row.LeaveDays++
			}
			open = map[string]int{}
			continue
		}
		if !planned {
			if trip {
				row.BusyDays++
			} else {
				row.FreeDays++
			}
			open = map[string]int{}
			continue
		}
		row.BusyDays++
		next := map[string]int{}
		keys := make([]string, 0, len(byDay[d]))
		for k := range byDay[d] {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			x := byDay[d][k]
			for i := range x.items {
				x.items[i].Hours = roundPtr(x.items[i].Hours)
			}
			if i, ok := open[k]; ok && sameHours(row.Bars[i].Hours, x.hours) && slices.EqualFunc(row.Bars[i].Items, x.items, sameItem) {
				row.Bars[i].To = d.String()
				next[k] = i
				continue
			}
			row.Bars = append(row.Bars, TeamBar{ProjectKey: k, From: d.String(), To: d.String(), Hours: roundPtr(x.hours), Items: x.items})
			next[k] = len(row.Bars) - 1
		}
		open = next
	}
	return row
}

func sameItem(a, b TeamItem) bool { return a.Key == b.Key && sameHours(a.Hours, b.Hours) }

func roundPtr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	r := round2(*v)
	return &r
}

func equalPtr(a, b *string) bool { return a == b || (a != nil && b != nil && *a == *b) }

// absenceOn returns why a person does not (fully) work on a day, nil when
// they do; whole = no work at all that day.
func absenceOn(cal *schedule.Calendar, dayHours map[schedule.Day]float64, holidays map[schedule.Day]string, daily float64, leaves []teamLeave, d schedule.Day) (a *TeamAbsence, whole bool) {
	if !cal.IsWorking(d) {
		if note, ok := holidays[d]; ok {
			return &TeamAbsence{Kind: "holiday", Note: note}, true
		}
		return &TeamAbsence{Kind: "off"}, true
	}
	c := daily
	if h, ok := dayHours[d]; ok && h < c {
		c = h
	}
	for _, l := range leaves {
		if d < l.start || d > l.end {
			continue
		}
		a = &TeamAbsence{Kind: "leave"}
		if l.kind != "" {
			a.LeaveKind = &l.kind
		}
		if l.hours != nil && *l.hours < c {
			a.Hours = l.hours
			return a, false
		}
		return a, true
	}
	return nil, false
}

// TeamCalendar returns who works on what in from..to (defaults: today and
// the six days after from).
func (s *Service) TeamCalendar(ctx context.Context, a Actor, from, to string) (TeamCalendar, error) {
	first := schedule.DayOf(time.Now().UTC().Date())
	var err error
	if from != "" {
		if first, err = schedule.ParseDay(from); err != nil {
			return TeamCalendar{}, apperr.Invalid("from", "must be a date in YYYY-MM-DD form")
		}
	}
	last := first + 6
	if to != "" {
		if last, err = schedule.ParseDay(to); err != nil {
			return TeamCalendar{}, apperr.Invalid("to", "must be a date in YYYY-MM-DD form")
		}
	}
	if last < first || last-first >= maxTeamCalendarDays {
		return TeamCalendar{}, apperr.Invalid("to", "must be on or after from, at most 371 days")
	}
	out := TeamCalendar{From: first.String(), To: last.String(), Projects: []TeamProject{}, Rows: []TeamRow{}}
	reports := a.Can(perm.ReportsAll)
	all := reports || a.Can(perm.ProjectAll)
	switch {
	case all:
		out.Scope = "all"
	case a.Can(perm.UsersView):
		out.Scope = "team"
	default:
		out.Scope = "own"
	}
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		// Projects the caller may see by name.
		projects := map[string]TeamProject{}
		var visible []string
		rows, err := tx.Query(ctx, `SELECT id, key, name, slot FROM (
				SELECT id, key, name, archived_at, (row_number() OVER (ORDER BY created_at, id) - 1)::int AS slot FROM project) p
			WHERE archived_at IS NULL AND (app.project_visible(id, $1) OR ($2 AND NOT app.project_blocked(id, $1)))`, nilIfEmpty(a.UserID), reports)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			var p TeamProject
			if err := rows.Scan(&id, &p.Key, &p.Name, &p.Slot); err != nil {
				rows.Close()
				return err
			}
			projects[id] = p
			visible = append(visible, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// People: disabled accounts have left.
		rows, err = tx.Query(ctx, `SELECT `+resourceCols+` FROM resource
			WHERE NOT EXISTS (SELECT 1 FROM app_user u WHERE u.id = resource.user_id AND u.status = 'disabled')
			  AND ($1 OR user_id = $2 OR ($3 AND (
				EXISTS (SELECT 1 FROM project_member m WHERE m.user_id = resource.user_id AND m.project_id = ANY($4))
				OR EXISTS (SELECT 1 FROM assignment asg JOIN work_item w ON w.id = asg.work_item_id
					WHERE asg.resource_id = resource.id AND w.deleted_at IS NULL AND w.project_id = ANY($4)))))
			ORDER BY lower(display_name), id LIMIT `+strconv.Itoa(maxCapacityResources), all, nilIfEmpty(a.UserID), out.Scope == "team", visible)
		if err != nil {
			return err
		}
		var rs []Resource
		var ids []string
		for rows.Next() {
			r, err := scanResource(rows)
			if err != nil {
				rows.Close()
				return err
			}
			rs = append(rs, r)
			ids = append(ids, r.ID)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(rs) == 0 {
			return nil
		}

		mine := func(r Resource) bool { return r.UserID != nil && *r.UserID == a.UserID }
		leaves, err := teamLeaves(ctx, tx, ids, out.From, out.To)
		if err != nil {
			return err
		}
		for _, r := range rs {
			if !mine(r) && !a.Can(perm.CalendarsManage) {
				for i := range leaves[r.ID] {
					leaves[r.ID][i].kind = ""
				}
			}
		}

		trips, err := teamTrips(ctx, tx, ids, out.From, out.To, func(rid, project string) bool {
			_, sees := projects[project]
			return sees && a.Can(perm.TabTravel) || slices.ContainsFunc(rs, func(r Resource) bool { return r.ID == rid && mine(r) })
		})
		if err != nil {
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
		work, err := teamWorkOf(ctx, tx, ids, out.From, out.To, projects, calOf)
		if err != nil {
			return err
		}
		def, err := defaultCalendarID(ctx, tx)
		if err != nil {
			return err
		}
		type exceptions struct {
			hours    map[schedule.Day]float64
			holidays map[schedule.Day]string
		}
		exc := map[string]exceptions{}
		used := map[string]bool{}
		for _, r := range rs {
			calID := r.CalendarID
			if calID == nil {
				calID = def
			}
			cal, err := calOf(calID)
			if err != nil {
				return err
			}
			k := ""
			if calID != nil {
				k = *calID
			}
			x, ok := exc[k]
			if !ok {
				if x.hours, x.holidays, err = calendarExceptions(ctx, tx, calID); err != nil {
					return err
				}
				exc[k] = x
			}
			row := teamRow(first, last, cal, x.hours, x.holidays, r.DailyCapacityHours, leaves[r.ID], trips[r.ID], work[r.ID], last-first < maxTeamCalendarItemDays)
			row.ResourceID, row.Name, row.RoleName, row.Department, row.Generic, row.Me = r.ID, r.DisplayName, r.RoleName, r.Department, r.Generic, mine(r)
			for _, b := range row.Bars {
				used[b.ProjectKey] = true
			}
			out.Rows = append(out.Rows, row)
		}
		for _, p := range projects {
			if used[p.Key] {
				out.Projects = append(out.Projects, p)
			}
		}
		slices.SortFunc(out.Projects, func(x, y TeamProject) int { return cmp.Compare(x.Key, y.Key) })
		return nil
	})
	return out, err
}

// teamLeaves reads the leave of resources overlapping from..to.
func teamLeaves(ctx context.Context, tx pgx.Tx, ids []string, from, to string) (map[string][]teamLeave, error) {
	rows, err := tx.Query(ctx, `SELECT resource_id, to_char(start_date, 'YYYY-MM-DD'), to_char(end_date, 'YYYY-MM-DD'), hours::float8, kind
		FROM resource_leave WHERE resource_id = ANY($1) AND end_date >= $2::date AND start_date <= $3::date ORDER BY start_date`, ids, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]teamLeave{}
	for rows.Next() {
		var rid, sd, ed string
		var l teamLeave
		if err := rows.Scan(&rid, &sd, &ed, &l.hours, &l.kind); err != nil {
			return nil, err
		}
		if l.start, err = schedule.ParseDay(sd); err != nil {
			return nil, err
		}
		if l.end, err = schedule.ParseDay(ed); err != nil {
			return nil, err
		}
		out[rid] = append(out[rid], l)
	}
	return out, rows.Err()
}

// teamTrips reads the active and completed trips of resources overlapping
// from..to; sees says whether the caller may know where a trip goes.
func teamTrips(ctx context.Context, tx pgx.Tx, ids []string, from, to string, sees func(resource, project string) bool) (map[string][]teamTrip, error) {
	rows, err := tx.Query(ctx, `SELECT x.resource_id, t.project_id, t.city, to_char(x.start_date, 'YYYY-MM-DD'), to_char(x.end_date, 'YYYY-MM-DD')
		FROM trip_traveller x JOIN trip t ON t.id = x.trip_id
		WHERE x.resource_id = ANY($1) AND x.status IN ('active', 'done') AND x.end_date >= $2::date AND x.start_date <= $3::date
		ORDER BY x.start_date, x.id`, ids, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]teamTrip{}
	for rows.Next() {
		var rid, project, city, sd, ed string
		if err := rows.Scan(&rid, &project, &city, &sd, &ed); err != nil {
			return nil, err
		}
		var t teamTrip
		if t.start, err = schedule.ParseDay(sd); err != nil {
			return nil, err
		}
		if t.end, err = schedule.ParseDay(ed); err != nil {
			return nil, err
		}
		if sees(rid, project) {
			t.place = city
		}
		out[rid] = append(out[rid], t)
	}
	return out, rows.Err()
}

// teamWorkOf reads the dated items each resource works on: its assignments,
// and leaf items whose assignee is the person without an assignment.
func teamWorkOf(ctx context.Context, tx pgx.Tx, ids []string, from, to string, projects map[string]TeamProject, calOf func(*string) (*schedule.Calendar, error)) (map[string][]teamWork, error) {
	rows, err := tx.Query(ctx, `
		SELECT x.rid, p.id, p.calendar_id, p.key || '-' || w.seq, w.title,
			to_char(w.start_date, 'YYYY-MM-DD'), to_char(w.finish_date, 'YYYY-MM-DD'), x.hours
		FROM (
			SELECT asg.resource_id AS rid, asg.work_item_id AS item, asg.planned_hours::float8 AS hours
			FROM assignment asg WHERE asg.resource_id = ANY($1)
			UNION ALL
			SELECT r.id, i.id, 0 FROM resource r JOIN work_item i ON i.assignee_id = r.user_id
			WHERE r.id = ANY($1)
			  AND NOT EXISTS (SELECT 1 FROM assignment asg WHERE asg.work_item_id = i.id AND asg.resource_id = r.id)
			  AND NOT EXISTS (SELECT 1 FROM work_item c WHERE c.parent_id = i.id AND c.deleted_at IS NULL)
		) x JOIN work_item w ON w.id = x.item JOIN project p ON p.id = w.project_id
		WHERE w.deleted_at IS NULL AND p.archived_at IS NULL
		  AND w.start_date <= $3::date AND coalesce(w.finish_date, w.start_date) >= $2::date
		ORDER BY w.start_date, p.key, w.seq`, ids, from, to)
	if err != nil {
		return nil, err
	}
	type raw struct {
		rid, pid, start string
		cal, finish     *string
		w               teamWork
	}
	var raws []raw
	for rows.Next() {
		var x raw
		if err := rows.Scan(&x.rid, &x.pid, &x.cal, &x.w.itemKey, &x.w.title, &x.start, &x.finish, &x.w.hours); err != nil {
			rows.Close()
			return nil, err
		}
		raws = append(raws, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string][]teamWork{}
	for _, x := range raws {
		x.w.projectKey = projects[x.pid].Key
		if x.w.start, err = parseDayPtr(&x.start); err != nil {
			return nil, err
		}
		if x.w.finish, err = parseDayPtr(x.finish); err != nil {
			return nil, err
		}
		if x.w.cal, err = calOf(x.cal); err != nil {
			return nil, err
		}
		out[x.rid] = append(out[x.rid], x.w)
	}
	return out, nil
}
