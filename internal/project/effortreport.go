package project

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Effort reports (FR-804, ADR 0027): logged hours grouped by up to three of
// person, project, work item, activity type, week and month, over a date
// range. Admin and PMO see every entry; project managers the entries of
// their projects; everyone else their own.

// effortDims maps a dimension to its SQL key and label expressions.
var effortDims = map[string]struct{ key, label string }{
	"person":   {"r.id::text", "r.display_name"},
	"project":  {"p.key", "p.key || ' · ' || p.name"},
	"item":     {"w.id::text", "p.key || '-' || w.seq || ' · ' || w.title"},
	"activity": {"t.activity_type", "t.activity_type"},
	"week":     {"to_char(date_trunc('week', t.entry_date), 'YYYY-MM-DD')", "to_char(date_trunc('week', t.entry_date), 'YYYY-MM-DD')"},
	"month":    {"to_char(t.entry_date, 'YYYY-MM')", "to_char(t.entry_date, 'YYYY-MM')"},
}

// EffortQuery selects and groups entries.
type EffortQuery struct {
	From    string   // default: first day of this month
	To      string   // default: today
	By      []string // dimensions, default [person, project]
	Project string   // project key filter
	Status  string   // all (default, rejected left out), approved, submitted, draft
}

type EffortRow struct {
	Keys     []string `json:"keys"`   // one per dimension, ids or values
	Labels   []string `json:"labels"` // display text per dimension
	Hours    float64  `json:"hours"`
	Billable float64  `json:"billable_hours"`
	Approved float64  `json:"approved_hours"`
	Entries  int      `json:"entries"`
}

type EffortReport struct {
	From     string      `json:"from"`
	To       string      `json:"to"`
	By       []string    `json:"by"`
	Status   string      `json:"status"`
	Scope    string      `json:"scope"` // all, managed, own
	Rows     []EffortRow `json:"rows"`
	Hours    float64     `json:"hours"`
	Billable float64     `json:"billable_hours"`
	Approved float64     `json:"approved_hours"`
}

const maxEffortRows = 5000

// EffortReportOf runs the report.
func (s *Service) EffortReportOf(ctx context.Context, a Actor, q EffortQuery) (EffortReport, error) {
	now := time.Now().UTC()
	if q.From == "" {
		q.From = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	}
	if q.To == "" {
		q.To = now.Format(time.DateOnly)
	}
	from, err1 := time.Parse(time.DateOnly, q.From)
	to, err2 := time.Parse(time.DateOnly, q.To)
	if err1 != nil || err2 != nil {
		return EffortReport{}, apperr.Invalid("from", "from and to must be dates in YYYY-MM-DD form")
	}
	if to.Before(from) || to.Sub(from) > 731*24*time.Hour {
		return EffortReport{}, apperr.Invalid("to", "must be on or after from, at most two years later")
	}
	if len(q.By) == 0 {
		q.By = []string{"person", "project"}
	}
	if len(q.By) > 3 {
		return EffortReport{}, apperr.Invalid("by", "at most three dimensions")
	}
	seen := map[string]bool{}
	for _, d := range q.By {
		if _, ok := effortDims[d]; !ok || seen[d] {
			return EffortReport{}, apperr.Invalid("by", "dimensions: person, project, item, activity, week, month (each once)")
		}
		seen[d] = true
	}
	if q.Status == "" {
		q.Status = "all"
	}
	switch q.Status {
	case "all", "approved", "submitted", "draft":
	default:
		return EffortReport{}, apperr.Invalid("status", "must be all, approved, submitted or draft")
	}
	out := EffortReport{From: q.From, To: q.To, By: q.By, Status: q.Status, Rows: []EffortRow{}}
	switch {
	case a.Can(perm.ReportsAll):
		out.Scope = "all"
	default:
		out.Scope = "own"
	}

	var sel, group, order []string
	for _, d := range q.By {
		e := effortDims[d]
		sel = append(sel, e.key, "min("+e.label+")")
		group = append(group, e.key)
		order = append(order, "min("+e.label+")")
	}
	args := []any{q.From, q.To, a.Can(perm.ReportsAll), nilIfEmpty(a.UserID)}
	where := []string{`t.entry_date BETWEEN $1::date AND $2::date`, `w.deleted_at IS NULL`,
		`($3 OR r.user_id = $4 OR EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = w.project_id AND m.user_id = $4 AND m.role = 'pm')
			OR app.project_overseen(w.project_id, $4))`}
	if q.Status == "all" {
		where = append(where, `t.status <> 'rejected'`)
	} else {
		args = append(args, q.Status)
		where = append(where, `t.status = $`+strconv.Itoa(len(args)))
	}
	if q.Project != "" {
		args = append(args, strings.ToUpper(q.Project))
		where = append(where, `p.key = $`+strconv.Itoa(len(args)))
	}
	sql := `SELECT ` + strings.Join(sel, ", ") + `, sum(t.hours)::float8,
			coalesce(sum(t.hours) FILTER (WHERE t.billable), 0)::float8,
			coalesce(sum(t.hours) FILTER (WHERE t.status = 'approved'), 0)::float8, count(*)
		FROM time_entry t JOIN work_item w ON w.id = t.work_item_id JOIN project p ON p.id = w.project_id
		JOIN resource r ON r.id = t.resource_id
		WHERE ` + strings.Join(where, " AND ") + `
		GROUP BY ` + strings.Join(group, ", ") + `
		ORDER BY ` + strings.Join(order, ", ") + ` LIMIT ` + strconv.Itoa(maxEffortRows+1)
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if !a.Can(perm.ReportsAll) {
			var pm bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM project_member WHERE user_id = $1 AND role = 'pm')
				OR EXISTS (SELECT 1 FROM portfolio WHERE owner_id = $1)`, a.UserID).Scan(&pm); err != nil {
				return err
			}
			if pm {
				out.Scope = "managed"
			}
		}
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := len(q.By)
		for rows.Next() {
			r := EffortRow{Keys: make([]string, n), Labels: make([]string, n)}
			dest := make([]any, 0, 2*n+4)
			for i := 0; i < n; i++ {
				dest = append(dest, &r.Keys[i], &r.Labels[i])
			}
			dest = append(dest, &r.Hours, &r.Billable, &r.Approved, &r.Entries)
			if err := rows.Scan(dest...); err != nil {
				return err
			}
			r.Hours, r.Billable, r.Approved = round2(r.Hours), round2(r.Billable), round2(r.Approved)
			out.Rows = append(out.Rows, r)
			out.Hours += r.Hours
			out.Billable += r.Billable
			out.Approved += r.Approved
		}
		if len(out.Rows) > maxEffortRows {
			return apperr.Invalid("by", "more than 5000 rows; narrow the range or the grouping")
		}
		return rows.Err()
	})
	out.Hours, out.Billable, out.Approved = round2(out.Hours), round2(out.Billable), round2(out.Approved)
	return out, err
}
