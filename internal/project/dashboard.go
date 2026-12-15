package project

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Project dashboard (FR-801, ADR 0026): progress, milestones, budget vs
// actual, late items, effort and the active sprint on one screen.
//
//   - Progress counts leaf items (items without live children) by board
//     category of their status; percent by count and by estimated hours.
//   - Late = not done and the due date (deadline, else saved finish) is
//     before today; at risk = saved finish after the deadline.
//   - Budget figures are the budget screen's totals (ADR 0018).

type DashboardItem struct {
	Key        string  `json:"key"`
	Title      string  `json:"title"`
	Type       string  `json:"type"`
	Status     string  `json:"status"`
	Done       bool    `json:"done"`
	FinishDate *string `json:"finish_date"`
	Deadline   *string `json:"deadline"`
	Due        *string `json:"due"`
	DaysLate   int     `json:"days_late"` // calendar days past due, 0 if not late
	AtRisk     bool    `json:"at_risk"`   // finish after deadline
	Assignee   *string `json:"assignee"`
}

type DashboardProgress struct {
	Items         int      `json:"items"`
	Todo          int      `json:"todo"`
	InProgress    int      `json:"in_progress"`
	Done          int      `json:"done"`
	DonePct       *float64 `json:"done_pct"`
	EstimateHours float64  `json:"estimate_hours"`
	DoneHours     float64  `json:"done_estimate_hours"`
	DoneHoursPct  *float64 `json:"done_hours_pct"`
	LoggedHours   float64  `json:"logged_hours"`
	ApprovedHours float64  `json:"approved_hours"`
	RemainingHrs  float64  `json:"remaining_hours"`
	StoryPoints   float64  `json:"story_points"`
	DonePoints    float64  `json:"done_points"`
}

type DashboardSprint struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	StartDate       string  `json:"start_date"`
	EndDate         string  `json:"end_date"`
	CommittedPoints float64 `json:"committed_points"`
	DonePoints      float64 `json:"done_points"`
	ScopePoints     float64 `json:"scope_points"`
	DaysLeft        int     `json:"days_left"`
}

type ProjectDashboard struct {
	Project    Project           `json:"project"`
	Today      string            `json:"today"`
	Progress   DashboardProgress `json:"progress"`
	Milestones []DashboardItem   `json:"milestones"`
	Late       []DashboardItem   `json:"late"` // first 20
	LateCount  int               `json:"late_count"`
	AtRisk     int               `json:"at_risk_count"`
	DueSoon    []DashboardItem   `json:"due_soon"` // due in the next 14 days
	Budget     *BudgetFigures    `json:"budget"`
	Currency   string            `json:"currency"`
	Sprint     *DashboardSprint  `json:"sprint"`
}

func daysBetween(a, b string) int {
	ta, err1 := time.Parse(time.DateOnly, a)
	tb, err2 := time.Parse(time.DateOnly, b)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(tb.Sub(ta).Hours() / 24)
}

// classify fills due, lateness and risk of an item.
func (it *DashboardItem) classify(today string) {
	it.Due = it.Deadline
	if it.Due == nil {
		it.Due = it.FinishDate
	}
	if !it.Done && it.Due != nil && *it.Due < today {
		it.DaysLate = daysBetween(*it.Due, today)
	}
	it.AtRisk = !it.Done && it.Deadline != nil && it.FinishDate != nil && *it.FinishDate > *it.Deadline
}

// ProjectDashboardOf builds the dashboard; today "" = today (UTC).
func (s *Service) ProjectDashboardOf(ctx context.Context, a Actor, key, today string) (ProjectDashboard, error) {
	if today == "" {
		today = time.Now().UTC().Format(time.DateOnly)
	} else if err := checkDate("today", &today); err != nil {
		return ProjectDashboard{}, err
	}
	out := ProjectDashboard{Today: today, Milestones: []DashboardItem{}, Late: []DashboardItem{}, DueSoon: []DashboardItem{}}
	soon := ""
	if t, err := time.Parse(time.DateOnly, today); err == nil {
		soon = t.AddDate(0, 0, 14).Format(time.DateOnly)
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessRead)
		if err != nil {
			return err
		}
		out.Project, out.Currency = p, p.Currency
		cols, err := boardColumns(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		cat := map[string]string{}
		for _, c := range cols {
			cat[c.Status] = c.Category
		}
		rows, err := tx.Query(ctx, `
			SELECT p.key || '-' || w.seq, w.title, w.item_type, w.status,
				to_char(w.finish_date, 'YYYY-MM-DD'), to_char(w.deadline, 'YYYY-MM-DD'), u.display_name,
				coalesce(w.estimate_hours, 0)::float8, coalesce(w.remaining_hours, 0)::float8, coalesce(w.story_points, 0)::float8,
				NOT EXISTS (SELECT 1 FROM work_item c WHERE c.parent_id = w.id AND c.deleted_at IS NULL)
			FROM work_item w JOIN project p ON p.id = w.project_id LEFT JOIN app_user u ON u.id = w.assignee_id
			WHERE w.project_id = $1 AND w.deleted_at IS NULL
			ORDER BY w.finish_date NULLS LAST, w.seq`, p.ID)
		if err != nil {
			return err
		}
		pr := &out.Progress
		var late []DashboardItem
		for rows.Next() {
			var it DashboardItem
			var est, rem, pts float64
			var leaf bool
			if err := rows.Scan(&it.Key, &it.Title, &it.Type, &it.Status, &it.FinishDate, &it.Deadline, &it.Assignee, &est, &rem, &pts, &leaf); err != nil {
				rows.Close()
				return err
			}
			c := cat[it.Status]
			it.Done = c == "done"
			it.classify(today)
			if it.Type == "milestone" {
				out.Milestones = append(out.Milestones, it)
			}
			if !leaf {
				continue
			}
			pr.Items++
			pr.EstimateHours += est
			pr.StoryPoints += pts
			switch c {
			case "done":
				pr.Done++
				pr.DoneHours += est
				pr.DonePoints += pts
			case "in_progress":
				pr.InProgress++
				pr.RemainingHrs += rem
			default:
				pr.Todo++
				pr.RemainingHrs += rem
			}
			if it.DaysLate > 0 {
				late = append(late, it)
			}
			if it.AtRisk {
				out.AtRisk++
			}
			if !it.Done && it.DaysLate == 0 && it.Due != nil && *it.Due >= today && *it.Due <= soon && it.Type != "milestone" {
				out.DueSoon = append(out.DueSoon, it)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		sort.SliceStable(late, func(i, j int) bool { return late[i].DaysLate > late[j].DaysLate })
		out.LateCount = len(late)
		if len(late) > 20 {
			late = late[:20]
		}
		out.Late = append(out.Late, late...)
		if len(out.DueSoon) > 20 {
			out.DueSoon = out.DueSoon[:20]
		}
		pr.DonePct = pct(float64(pr.Done), float64(pr.Items))
		pr.DoneHoursPct = pct(pr.DoneHours, pr.EstimateHours)
		pr.EstimateHours, pr.DoneHours, pr.RemainingHrs = round2(pr.EstimateHours), round2(pr.DoneHours), round2(pr.RemainingHrs)
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(t.hours), 0)::float8, coalesce(sum(t.hours) FILTER (WHERE t.status = 'approved'), 0)::float8
			FROM time_entry t JOIN work_item w ON w.id = t.work_item_id WHERE w.project_id = $1`, p.ID).
			Scan(&pr.LoggedHours, &pr.ApprovedHours); err != nil {
			return err
		}
		// Active sprint.
		var sp DashboardSprint
		var sid string
		err = tx.QueryRow(ctx, `SELECT id, name, to_char(start_date, 'YYYY-MM-DD'), to_char(end_date, 'YYYY-MM-DD'),
				coalesce(committed_points, 0)::float8 FROM sprint WHERE project_id = $1 AND state = 'active'`, p.ID).
			Scan(&sid, &sp.Name, &sp.StartDate, &sp.EndDate, &sp.CommittedPoints)
		if err == nil {
			sp.ID = sid
			done := setKeys(doneOf(cols))
			if err := tx.QueryRow(ctx, `SELECT coalesce(sum(story_points), 0)::float8,
					coalesce(sum(story_points) FILTER (WHERE status = ANY($2)), 0)::float8
				FROM work_item WHERE sprint_id = $1 AND deleted_at IS NULL`, sid, done).Scan(&sp.ScopePoints, &sp.DonePoints); err != nil {
				return err
			}
			sp.DaysLeft = max(0, daysBetween(today, sp.EndDate))
			out.Sprint = &sp
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	// Budget totals (own transaction; same access rule).
	b, err := s.ProjectBudget(ctx, a, key)
	if err != nil {
		var ae *apperr.Error
		if errors.As(err, &ae) {
			return out, nil
		}
		return out, err
	}
	if b.Total.Budget > 0 || b.Total.PlannedCost > 0 || b.Total.ActualCost > 0 {
		out.Budget = &b.Total
	}
	return out, nil
}

func doneOf(cols []BoardColumn) map[string]bool {
	out := map[string]bool{}
	for _, c := range cols {
		if c.Category == "done" {
			out[c.Status] = true
		}
	}
	return out
}
