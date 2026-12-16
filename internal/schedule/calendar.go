// Package schedule computes dates for work items from durations, dependencies
// and working calendars (critical path method). It is pure Go with no I/O so it
// can be tested exhaustively and reused by the API and background jobs.
package schedule

import (
	"fmt"
	"time"
)

// Day is a civil date counted in days since 1970-01-01. Using a plain integer
// avoids time-zone bugs: schedules are in working days, never instants.
type Day int32

func DayOf(y int, m time.Month, d int) Day {
	return Day(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// ParseDay parses an ISO date (YYYY-MM-DD).
func ParseDay(s string) (Day, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return 0, fmt.Errorf("parse day %q: %w", s, err)
	}
	return Day(t.Unix() / 86400), nil
}

func (d Day) Time() time.Time       { return time.Unix(int64(d)*86400, 0).UTC() }
func (d Day) String() string        { return d.Time().Format(time.DateOnly) }
func (d Day) Weekday() time.Weekday { return d.Time().Weekday() }

// Calendar decides which days are working days. Exceptions override the
// weekly pattern in both directions (a holiday on a weekday, or a working
// Saturday).
type Calendar struct {
	NonWorkingWeekdays map[time.Weekday]bool
	Exceptions         map[Day]bool // true = working, false = non-working
}

// StandardCalendar is Monday–Friday with no holidays.
func StandardCalendar() *Calendar {
	return &Calendar{
		NonWorkingWeekdays: map[time.Weekday]bool{time.Saturday: true, time.Sunday: true},
		Exceptions:         map[Day]bool{},
	}
}

// AddHoliday marks a day as non-working.
func (c *Calendar) AddHoliday(d Day) { c.Exceptions[d] = false }

func (c *Calendar) IsWorking(d Day) bool {
	if w, ok := c.Exceptions[d]; ok {
		return w
	}
	return !c.NonWorkingWeekdays[d.Weekday()]
}

// maxScan bounds calendar walks so a calendar with no working days fails
// loudly instead of looping forever.
const maxScan = 366 * 50

// Add moves n working days from d. The start is first normalised onto a
// working day (forward when n >= 0, backward when n < 0); that move does not
// count as a step.
func (c *Calendar) Add(d Day, n int) Day {
	step := Day(1)
	if n < 0 {
		step, n = -1, -n
	}
	scanned := 0
	for !c.IsWorking(d) {
		d += step
		if scanned++; scanned > maxScan {
			panic("schedule: calendar has no working days")
		}
	}
	for n > 0 {
		d += step
		if c.IsWorking(d) {
			n--
		}
		if scanned++; scanned > maxScan {
			panic("schedule: calendar has no working days")
		}
	}
	return d
}

// WorkingDaysBetween returns the signed number of working days in (a, b].
func (c *Calendar) WorkingDaysBetween(a, b Day) int {
	sign := 1
	if b < a {
		a, b, sign = b, a, -1
	}
	n := 0
	for d := a + 1; d <= b; d++ {
		if c.IsWorking(d) {
			n++
		}
	}
	return sign * n
}

// OnOrBefore returns d, or the last working day before it.
func (c *Calendar) OnOrBefore(d Day) Day {
	for scanned := 0; !c.IsWorking(d); scanned++ {
		if scanned > maxScan {
			panic("schedule: calendar has no working days")
		}
		d--
	}
	return d
}
