package project

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/msproject"
)

// MS Project XML import and export (FR-1004, ADR 0031).

// ImportResult reports an import (or its dry run).
type ImportResult struct {
	DryRun       bool     `json:"dry_run"`
	Items        int      `json:"items"`
	Dependencies int      `json:"dependencies"`
	Warnings     []string `json:"warnings"`
}

var errDryRun = errors.New("dry run")

// ImportMSProject adds the tasks of an MSPDI file to a project as one
// transaction: summaries become phases, milestones milestones, the rest
// tasks; outline gives the tree, predecessor links become dependencies.
// Project managers only. dryRun checks everything and writes nothing.
func (s *Service) ImportMSProject(ctx context.Context, a Actor, projectKey string, data []byte, dryRun bool) (ImportResult, error) {
	res := ImportResult{DryRun: dryRun, Warnings: []string{}}
	f, err := msproject.Parse(data)
	if err != nil {
		return res, apperr.Invalid("xml", "%s", err.Error())
	}
	if len(f.Tasks) == 0 {
		return res, apperr.Invalid("xml", "the file has no tasks")
	}
	res.Warnings = append(res.Warnings, f.Warnings...)
	ctx = bulk(ctx)
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessManage)
		if err != nil {
			return err
		}
		if p.StartDate == nil && f.Start != "" {
			if _, err := tx.Exec(ctx, `UPDATE project SET start_date = $2::date WHERE id = $1`, p.ID, f.Start); err != nil {
				return err
			}
			res.Warnings = append(res.Warnings, "project start date set to "+f.Start+" from the file")
		}
		byUID := map[int]WorkItem{}
		var stack []WorkItem // stack[i] = last item at outline level i+1
		for i, t := range f.Tasks {
			in := taskCreate(t)
			lvl := t.OutlineLevel
			if lvl > len(stack)+1 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%q: outline level %d skips a level; placed one level lower", t.Name, lvl))
				lvl = len(stack) + 1
			}
			stack = stack[:lvl-1]
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				if parent.Type == "milestone" {
					return apperr.Invalid("xml", "task %q is under milestone %q", t.Name, parent.Title)
				}
				in.ParentID = &parent.ID
			}
			if err := in.validate(); err != nil {
				return apperr.Invalid("xml", "task %d %q: %s", i+1, t.Name, err.Error())
			}
			w, err := createItemTx(ctx, tx, a, p, in)
			if err != nil {
				return fmt.Errorf("task %d %q: %w", i+1, t.Name, err)
			}
			byUID[t.UID] = w
			stack = append(stack, w)
			res.Items++
		}
		seen := map[[2]string]bool{}
		for _, t := range f.Tasks {
			succ := byUID[t.UID]
			for _, l := range t.Links {
				pred, ok := byUID[l.Pred]
				switch {
				case !ok:
					res.Warnings = append(res.Warnings, fmt.Sprintf("%q: predecessor UID %d is not in the file; link skipped", t.Name, l.Pred))
					continue
				case pred.ID == succ.ID || isAncestor(pred.path, succ.path) || isAncestor(succ.path, pred.path):
					res.Warnings = append(res.Warnings, fmt.Sprintf("%q: link to its own summary or subtask skipped", t.Name))
					continue
				case seen[[2]string{pred.ID, succ.ID}]:
					continue
				}
				if err := checkDep(l.Type, l.LagDays); err != nil {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%q: link from %q skipped (%v)", t.Name, pred.Title, err))
					continue
				}
				seen[[2]string{pred.ID, succ.ID}] = true
				var id string
				if err := tx.QueryRow(ctx, `INSERT INTO dependency (tenant_id, predecessor_id, successor_id, dep_type, lag_days)
					VALUES (app.current_tenant(), $1, $2, $3, $4) RETURNING id`, pred.ID, succ.ID, l.Type, l.LagDays).Scan(&id); err != nil {
					return err
				}
				if err := audit(ctx, tx, a, "dependency", id, "create", nil, map[string]any{"predecessor": pred.Key, "successor": succ.Key, "type": l.Type, "lag_days": l.LagDays, "source": "msproject"}); err != nil {
					return err
				}
				res.Dependencies++
			}
		}
		if err := checkAcyclic(ctx, tx, p.ID); err != nil {
			return err
		}
		if err := snapshotActiveSprint(ctx, tx, p.ID); err != nil {
			return err
		}
		if dryRun {
			return errDryRun
		}
		return nil
	})
	if errors.Is(err, errDryRun) {
		err = nil
	}
	return res, err
}

func taskCreate(t msproject.Task) WorkItemCreate {
	title := t.Name
	if r := []rune(title); len(r) > 500 {
		title = string(r[:500])
	}
	in := WorkItemCreate{Type: "task", Title: title, ConstraintType: t.ConstraintType}
	switch {
	case t.Summary:
		in.Type = "phase"
	case t.Milestone:
		in.Type = "milestone"
		zero := 0
		in.DurationDays = &zero
	default:
		d := t.DurationDays
		in.DurationDays = &d
		if t.WorkHours > 0 {
			w := t.WorkHours
			in.EstimateHours = &w
		}
	}
	if t.Notes != "" {
		n := t.Notes
		in.Description = &n
	}
	if t.Start != "" && t.Finish != "" && t.Finish >= t.Start {
		st, fi := t.Start, t.Finish
		in.StartDate, in.FinishDate = &st, &fi
	}
	if t.Deadline != "" {
		d := t.Deadline
		in.Deadline = &d
	}
	if t.ConstraintDate != "" {
		c := t.ConstraintDate
		in.ConstraintDate = &c
	}
	if t.PercentComplete > 0 {
		pc := t.PercentComplete
		in.PercentComplete = &pc
	}
	return in
}

// ExportMSProject writes a project's items and links as MSPDI XML.
func (s *Service) ExportMSProject(ctx context.Context, a Actor, projectKey string) (string, []byte, error) {
	var name string
	var out []byte
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		name = p.Key
		items, err := loadTree(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		uid := map[string]int{}
		parents := map[string]bool{}
		for _, w := range items {
			uid[w.ID] = int(w.seq)
			if w.ParentID != nil {
				parents[*w.ParentID] = true
			}
		}
		links := map[string][]msproject.Link{}
		rows, err := tx.Query(ctx, `SELECT d.predecessor_id::text, d.successor_id::text, d.dep_type, d.lag_days
			FROM dependency d JOIN work_item s ON s.id = d.successor_id
			WHERE s.project_id = $1 AND s.deleted_at IS NULL`, p.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var pred, succ, typ string
			var lag int
			if err := rows.Scan(&pred, &succ, &typ, &lag); err != nil {
				rows.Close()
				return err
			}
			if u, ok := uid[pred]; ok { // links from other projects are left out
				links[succ] = append(links[succ], msproject.Link{Pred: u, Type: typ, LagDays: lag})
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		tasks := make([]msproject.Task, 0, len(items))
		for _, w := range items {
			t := msproject.Task{UID: uid[w.ID], Name: w.Key + " " + w.Title, OutlineLevel: strings.Count(w.WBS, ".") + 1,
				Summary: parents[w.ID], Milestone: w.Type == "milestone", Start: deref(w.StartDate), Finish: deref(w.FinishDate),
				Deadline: deref(w.Deadline), ConstraintType: w.ConstraintType, ConstraintDate: deref(w.ConstraintDate),
				Notes: deref(w.Description), Links: links[w.ID]}
			if w.DurationDays != nil {
				t.DurationDays = *w.DurationDays
			}
			if w.EstimateHours != nil {
				t.WorkHours = *w.EstimateHours
			}
			if w.PercentComplete != nil {
				t.PercentComplete = *w.PercentComplete
			}
			tasks = append(tasks, t)
		}
		out, err = msproject.Write(p.Name, deref(p.StartDate), tasks)
		return err
	})
	return name + ".xml", out, err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
