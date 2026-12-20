package main

import (
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

// backfillHistory writes what a real team would have accumulated over the
// months but the API can only record "today": percent-complete history
// (ADR 0041), sprint start/close times and burn-down days (ADR 0021), and
// when the baselines were taken. Only history tables are touched.
func (s *seeder) backfillHistory() {
	s.step("history: progress snapshots, burn-down days, sprint and baseline dates")
	yesterday := s.today.AddDate(0, 0, -1)
	for _, p := range s.order {
		s.loadItems(p)
		s.loadSprints(p)
		var rows [][]any
		for _, it := range p.items {
			if it.summary || it.StartDate == nil || it.FinishDate == nil || it.Status == "todo" {
				continue
			}
			st, fi := pd(*it.StartDate), pd(*it.FinishDate)
			if !st.Before(s.today) {
				continue
			}
			done := it.Status == "done"
			final := 50.0
			if it.PercentComplete != nil {
				final = float64(*it.PercentComplete)
			} else if done {
				final = 100
			}
			end := fi
			if !done || end.After(yesterday) {
				end = yesterday
			}
			total := float64(max(1, workdaysBetween(st, end)))
			for d := st; !d.After(end); d = d.AddDate(0, 0, 1) {
				last := d.Equal(end)
				if d.Weekday() != time.Friday && !last {
					continue
				}
				frac := float64(workdaysBetween(st, d)) / total
				pct := int(math.Round(final*frac/5)) * 5
				status := "in_progress"
				if last && done {
					status, pct = "done", int(final)
				} else if pct >= 100 {
					pct = 95
				}
				if pct == 0 {
					status = "todo"
				}
				rows = append(rows, []any{it.ID, ds(d), pct, status})
			}
		}
		s.sql(func(tx pgx.Tx) error {
			for _, r := range rows {
				if _, err := tx.Exec(s.ctx, `INSERT INTO progress_snapshot (tenant_id, work_item_id, day, percent_complete, status)
					VALUES (app.current_tenant(), $1, $2::date, $3, $4) ON CONFLICT (work_item_id, day) DO NOTHING`, r...); err != nil {
					return err
				}
			}
			return nil
		})
		s.sprintHistory(p)
	}
	// Baselines were taken when the plan was approved, not today.
	s.sql(func(tx pgx.Tx) error {
		_, err := tx.Exec(s.ctx, `UPDATE baseline b SET created_at = CASE
				WHEN b.name ILIKE 'Revize%' THEN $1::date + time '10:30'
				ELSE p.start_date - 3 + time '16:00' END
			FROM project p WHERE p.id = b.project_id`, ds(s.today.AddDate(0, -2, 0)))
		return err
	})
}

// sprintHistory dates the sprints' start and close and draws their days:
// scope at commitment, done points rising to what was completed.
func (s *seeder) sprintHistory(p *proj) {
	if len(p.sprints) == 0 {
		return
	}
	type sums struct {
		pts, hrs  float64
		items     int
		donePts   float64
		doneItems int
		remHrs    float64
	}
	for _, sp := range p.sprints {
		if sp.State == "planned" {
			continue
		}
		var sm sums
		for _, it := range p.items {
			if it.SprintID == nil || *it.SprintID != sp.ID {
				continue
			}
			sm.items++
			pts := 0.0
			if it.StoryPoints != nil {
				pts = *it.StoryPoints
			}
			hrs := 0.0
			if it.EstimateHours != nil {
				hrs = *it.EstimateHours
			}
			sm.pts += pts
			sm.hrs += hrs
			if it.Status == "done" {
				sm.donePts += pts
				sm.doneItems++
			} else {
				sm.remHrs += hrs * 0.6
			}
		}
		start, end := pd(sp.StartDate), pd(sp.EndDate)
		closed := sp.State == "closed"
		// A closed sprint committed a little more than it finished: the
		// spill-over went on to the next sprint.
		spill := 0.0
		if closed {
			spill = math.Round(hashf(sp.ID)*3) + map[bool]float64{true: 0, false: 2}[hashf(sp.Name+p.spec.key) < 0.3]
		}
		scopePts, scopeHrs := sm.pts+spill, sm.hrs+spill*6
		scopeItems := sm.items + int(spill/3+0.5)
		last := end
		if !closed {
			last = s.today.AddDate(0, 0, -1)
		}
		days := workdaysBetween(start, end)
		var rows [][]any
		i := 0
		for d := start; !d.After(last); d = d.AddDate(0, 0, 1) {
			if weekend(d) {
				continue
			}
			i++
			frac := float64(i) / float64(days)
			if !closed {
				frac = float64(i) / float64(max(1, workdaysBetween(start, last))+1)
			}
			// Work lands in steps: little in the first days, most late.
			f := math.Pow(frac, 1.35) + 0.08*(hashf(sp.ID+ds(d))-0.5)
			f = math.Min(1, math.Max(0, f))
			if closed && d.Equal(lastWorkday(end)) {
				f = 1
			}
			donePts := math.Round(sm.donePts*f*2) / 2
			doneItems := int(math.Round(float64(sm.doneItems) * f))
			rem := math.Max(sm.remHrs, scopeHrs-(scopeHrs-sm.remHrs)*f)
			rows = append(rows, []any{sp.ID, ds(d), scopePts, donePts, scopeHrs, round2(rem), scopeItems, doneItems})
		}
		committedPts, committedHrs := scopePts, scopeHrs
		s.sql(func(tx pgx.Tx) error {
			if closed {
				if _, err := tx.Exec(s.ctx, `DELETE FROM sprint_day WHERE sprint_id = $1`, sp.ID); err != nil {
					return err
				}
			}
			for _, r := range rows {
				if _, err := tx.Exec(s.ctx, `INSERT INTO sprint_day (tenant_id, sprint_id, day, scope_points, done_points, scope_hours, remaining_hours, scope_items, done_items)
					VALUES (app.current_tenant(), $1, $2::date, $3, $4, $5, $6, $7, $8) ON CONFLICT (sprint_id, day) DO NOTHING`, r...); err != nil {
					return err
				}
			}
			if closed {
				_, err := tx.Exec(s.ctx, `UPDATE sprint SET started_at = start_date + time '09:30', closed_at = end_date + time '16:00',
					committed_points = $2, committed_hours = $3 WHERE id = $1`, sp.ID, committedPts, committedHrs)
				return err
			}
			_, err := tx.Exec(s.ctx, `UPDATE sprint SET started_at = start_date + time '09:30' WHERE id = $1`, sp.ID)
			return err
		})
	}
}

func lastWorkday(d time.Time) time.Time {
	for weekend(d) {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// finish: project states that block writes come last, then people.
func (s *seeder) finish() {
	s.step("final states: closed and archived projects, blocked user, notifications")
	for _, p := range s.order {
		sp := p.spec
		pm := s.as(sp.pm)
		if sp.status != "" && sp.status != "active" {
			s.must(pm, "PATCH", "/projects/"+sp.key, map[string]any{"status": sp.status}, nil)
		}
		if sp.archived {
			s.must(s.as("ahmet"), "POST", "/projects/"+sp.key+"/archive", map[string]any{}, nil)
		}
	}
	for _, p := range people {
		if p.blocked != "" {
			s.must(s.as("ahmet"), "PATCH", "/users/"+s.users[p.key].id, map[string]any{"status": "disabled", "blocked_reason": p.blocked}, nil)
		}
	}
	// Seeding writes thousands of notifications at once: keep the latest few
	// per person unread and do not e-mail any of them.
	var unread int
	s.sql(func(tx pgx.Tx) error {
		if _, err := tx.Exec(s.ctx, `UPDATE notification SET email_state = 'sent' WHERE email_state = 'pending'`); err != nil {
			return err
		}
		if _, err := tx.Exec(s.ctx, `UPDATE notification n SET read_at = now() FROM (
				SELECT id, row_number() OVER (PARTITION BY user_id ORDER BY created_at DESC, id) AS rn FROM notification) r
			WHERE r.id = n.id AND r.rn > 8 AND n.read_at IS NULL`); err != nil {
			return err
		}
		return tx.QueryRow(s.ctx, `SELECT count(*) FROM notification WHERE read_at IS NULL`).Scan(&unread)
	})
	s.printf("    %d unread notifications left\n", unread)
}
