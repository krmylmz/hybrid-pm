package project

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// My work (FR-502, ADR 0023): the work items of the caller, from every
// project they can see, with planned, spent and remaining effort and a
// due bucket (overdue, today, this week, later, none).
//
//   - "Mine" = the caller is the item's assignee, or the caller's resource
//     has an assignment on it. Deleted items and archived projects are left out.
//   - Done items (status in a done board column, ADR 0020) are left out
//     unless asked for.
//   - Due = the deadline, else the saved planned finish.
//   - Remaining = the item's remaining hours, else estimate − all logged
//     hours (never below 0), marked as estimated.

// MyWorkItem is one row of the list.
type MyWorkItem struct {
	ID                 string   `json:"id"`
	Key                string   `json:"key"`
	Title              string   `json:"title"`
	Type               string   `json:"type"`
	ProjectKey         string   `json:"project_key"`
	ProjectName        string   `json:"project_name"`
	Status             string   `json:"status"`
	StatusName         string   `json:"status_name"` // its board column
	Done               bool     `json:"done"`
	Priority           int      `json:"priority"`
	StartDate          *string  `json:"start_date"`
	FinishDate         *string  `json:"finish_date"`
	Deadline           *string  `json:"deadline"`
	Due                *string  `json:"due"`
	DueBucket          string   `json:"due_bucket"` // overdue, today, this_week, later, none
	AssignedToMe       bool     `json:"assigned_to_me"`
	EstimateHours      *float64 `json:"estimate_hours"`
	MyPlannedHours     *float64 `json:"my_planned_hours"` // the caller's assignment
	MySpentHours       float64  `json:"my_spent_hours"`   // all of the caller's entries
	MySpentToday       float64  `json:"my_spent_today"`
	SpentHours         float64  `json:"spent_hours"` // everyone
	RemainingHours     *float64 `json:"remaining_hours"`
	RemainingEstimated bool     `json:"remaining_estimated"`
	StoryPoints        *float64 `json:"story_points"`
	PercentComplete    *int     `json:"percent_complete"`
	Sprint             *string  `json:"sprint"`
	CanWrite           bool     `json:"can_write"`
}

// MyWork is the caller's list.
type MyWork struct {
	Today    string         `json:"today"`
	WeekEnd  string         `json:"week_end"` // Sunday
	Items    []MyWorkItem   `json:"items"`
	Counts   map[string]int `json:"counts"` // by due bucket
	Planned  float64        `json:"planned_hours"`
	Spent    float64        `json:"spent_hours"`
	Remain   float64        `json:"remaining_hours"`
	Resource *string        `json:"resource_id"`
}

var dueBuckets = []string{"overdue", "today", "this_week", "later", "none"}

// dueBucket places a due date relative to today and the end of its week.
func dueBucket(due *string, today, weekEnd string) string {
	switch {
	case due == nil:
		return "none"
	case *due < today:
		return "overdue"
	case *due == today:
		return "today"
	case *due <= weekEnd:
		return "this_week"
	}
	return "later"
}

// sortMyWork orders by bucket, then due date, priority and key.
func sortMyWork(items []MyWorkItem) {
	rank := map[string]int{}
	for i, b := range dueBuckets {
		rank[b] = i
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if rank[a.DueBucket] != rank[b.DueBucket] {
			return rank[a.DueBucket] < rank[b.DueBucket]
		}
		if a.Due != nil && b.Due != nil && *a.Due != *b.Due {
			return *a.Due < *b.Due
		}
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		if a.ProjectKey != b.ProjectKey {
			return a.ProjectKey < b.ProjectKey
		}
		return len(a.Key) < len(b.Key) || (len(a.Key) == len(b.Key) && a.Key < b.Key)
	})
}

// MyWorkList returns the caller's work items. today ("" = today, UTC) lets
// the client pass its own local day.
func (s *Service) MyWorkList(ctx context.Context, a Actor, today string, withDone bool) (MyWork, error) {
	day := time.Now().UTC()
	if today != "" {
		var err error
		if day, err = time.Parse(time.DateOnly, today); err != nil {
			return MyWork{}, apperr.Invalid("today", "must be a date in YYYY-MM-DD form")
		}
	}
	ws, _ := weekOf(day.Format(time.DateOnly))
	out := MyWork{Today: day.Format(time.DateOnly), WeekEnd: ws.AddDate(0, 0, 6).Format(time.DateOnly),
		Items: []MyWorkItem{}, Counts: map[string]int{}}
	for _, b := range dueBuckets {
		out.Counts[b] = 0
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		res, err := myResource(ctx, tx, a, false)
		if err != nil {
			return err
		}
		if res != "" {
			out.Resource = &res
		}
		rows, err := tx.Query(ctx, `
			SELECT w.id, p.key || '-' || w.seq, w.title, w.item_type, p.key, p.name, w.project_id, w.status, w.priority,
				to_char(w.start_date, 'YYYY-MM-DD'), to_char(w.finish_date, 'YYYY-MM-DD'), to_char(w.deadline, 'YYYY-MM-DD'),
				w.assignee_id IS NOT DISTINCT FROM $1::uuid, w.estimate_hours::float8, asg.planned_hours::float8,
				coalesce((SELECT sum(t.hours) FROM time_entry t WHERE t.work_item_id = w.id AND t.resource_id = $2::uuid), 0)::float8,
				coalesce((SELECT sum(t.hours) FROM time_entry t WHERE t.work_item_id = w.id AND t.resource_id = $2::uuid
					AND t.entry_date = $3::date), 0)::float8,
				coalesce((SELECT sum(t.hours) FROM time_entry t WHERE t.work_item_id = w.id), 0)::float8,
				w.remaining_hours::float8, w.story_points::float8, w.percent_complete, sp.name
			FROM work_item w
			JOIN project p ON p.id = w.project_id
			LEFT JOIN assignment asg ON asg.work_item_id = w.id AND asg.resource_id = $2::uuid
			LEFT JOIN sprint sp ON sp.id = w.sprint_id
			WHERE w.deleted_at IS NULL AND p.archived_at IS NULL
			  AND (w.assignee_id = $1::uuid OR asg.id IS NOT NULL)`, a.UserID, nilIfEmpty(res), out.Today)
		if err != nil {
			return err
		}
		type row struct {
			it  MyWorkItem
			pid string
		}
		var all []row
		for rows.Next() {
			var r row
			it := &r.it
			if err := rows.Scan(&it.ID, &it.Key, &it.Title, &it.Type, &it.ProjectKey, &it.ProjectName, &r.pid, &it.Status, &it.Priority,
				&it.StartDate, &it.FinishDate, &it.Deadline, &it.AssignedToMe, &it.EstimateHours, &it.MyPlannedHours,
				&it.MySpentHours, &it.MySpentToday, &it.SpentHours, &it.RemainingHours, &it.StoryPoints, &it.PercentComplete, &it.Sprint); err != nil {
				rows.Close()
				return err
			}
			all = append(all, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		access := map[string]Access{}
		done := map[string]map[string]bool{}
		names := map[string]StatusNames{}
		for _, r := range all {
			acc, ok := access[r.pid]
			if !ok {
				if acc, err = projectAccess(ctx, tx, a, r.pid); err != nil {
					return err
				}
				access[r.pid] = acc
			}
			if acc == AccessNone {
				continue
			}
			ds, ok := done[r.pid]
			if !ok {
				if ds, err = doneStatuses(ctx, tx, r.pid); err != nil {
					return err
				}
				done[r.pid] = ds
				if names[r.pid], err = statusNames(ctx, tx, r.pid); err != nil {
					return err
				}
			}
			it := r.it
			it.Done, it.StatusName = ds[it.Status], names[r.pid].Of(it.Status)
			if it.Done && !withDone {
				continue
			}
			it.CanWrite = acc >= AccessWrite
			it.Due = it.Deadline
			if it.Due == nil {
				it.Due = it.FinishDate
			}
			if it.Done {
				it.DueBucket = "none"
			} else {
				it.DueBucket = dueBucket(it.Due, out.Today, out.WeekEnd)
			}
			if it.RemainingHours == nil && it.EstimateHours != nil && !it.Done {
				v := max(0, round2(*it.EstimateHours-it.SpentHours))
				it.RemainingHours, it.RemainingEstimated = &v, true
			}
			out.Counts[it.DueBucket]++
			if it.MyPlannedHours != nil {
				out.Planned = round2(out.Planned + *it.MyPlannedHours)
			}
			out.Spent = round2(out.Spent + it.MySpentHours)
			if it.RemainingHours != nil && !it.Done {
				out.Remain = round2(out.Remain + *it.RemainingHours)
			}
			out.Items = append(out.Items, it)
		}
		sortMyWork(out.Items)
		return nil
	})
	return out, err
}
