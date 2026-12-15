package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/jira"
)

// Jira CSV import (FR-1005, ADR 0032).

var jiraTypes = map[string]string{
	"epic": "epic", "feature": "feature", "story": "story", "user story": "story", "task": "task",
	"sub-task": "subtask", "subtask": "subtask", "sub task": "subtask", "bug": "bug", "defect": "bug",
	"milestone": "milestone",
}

// jiraPriority maps Jira's default priority scheme to 1 (highest) .. 5.
var jiraPriority = map[string]int{
	"highest": 1, "blocker": 1, "critical": 1, "high": 2, "major": 2,
	"medium": 3, "normal": 3, "low": 4, "minor": 4, "lowest": 5, "trivial": 5,
}

// jiraCategory guesses a status category from common Jira status names when
// the export has no "Status Category" column.
var jiraCategory = map[string]string{
	"to do": "todo", "todo": "todo", "open": "todo", "backlog": "todo", "new": "todo", "selected for development": "todo", "reopened": "todo",
	"in progress": "in_progress", "in review": "in_progress", "review": "in_progress", "code review": "in_progress", "testing": "in_progress", "in testing": "in_progress", "qa": "in_progress",
	"done": "done", "closed": "done", "resolved": "done", "complete": "done", "completed": "done",
}

// ImportJira adds the issues of a Jira CSV export to a project in one
// transaction. Parents come from "Parent id" (sub-tasks, new hierarchy) and
// else "Epic Link"; "Blocks" links become finish-to-start dependencies.
// Project managers only; dryRun checks everything and writes nothing.
func (s *Service) ImportJira(ctx context.Context, a Actor, projectKey string, data []byte, dryRun bool) (ImportResult, error) {
	res := ImportResult{DryRun: dryRun, Warnings: []string{}}
	f, err := jira.Parse(data)
	if err != nil {
		return res, apperr.Invalid("csv", "%s", err.Error())
	}
	if len(f.Issues) == 0 {
		return res, apperr.Invalid("csv", "the file has no issues")
	}
	res.Warnings = append(res.Warnings, f.Warnings...)
	order, parentOf, warns := jiraOrder(f.Issues)
	res.Warnings = append(res.Warnings, warns...)
	ctx = bulk(quiet(ctx))
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessManage)
		if err != nil {
			return err
		}
		cols, err := boardColumns(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		users, err := jiraUsers(ctx, tx)
		if err != nil {
			return err
		}
		created := map[int]WorkItem{} // by index in f.Issues
		byKey := map[string]int{}
		unknown := map[string]bool{}
		for _, i := range order {
			is := f.Issues[i]
			in, w := jiraCreate(is, cols, users)
			for _, m := range w {
				if !unknown[m] {
					unknown[m] = true
					res.Warnings = append(res.Warnings, m)
				}
			}
			if pi, ok := parentOf[i]; ok {
				parent := created[pi]
				if parent.Type == "milestone" {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: parent %s is a milestone; placed at the top level", jiraName(is), parent.Title))
				} else {
					in.ParentID = &parent.ID
				}
			}
			if err := in.validate(); err != nil {
				return apperr.Invalid("csv", "%s: %s", jiraName(is), err.Error())
			}
			item, err := createItemTx(ctx, tx, a, p, in)
			if err != nil {
				return fmt.Errorf("%s: %w", jiraName(is), err)
			}
			created[i] = item
			if is.Key != "" {
				byKey[is.Key] = i
			}
			res.Items++
		}
		seen := map[[2]string]bool{}
		addLink := func(is jira.Issue, predIdx, succIdx int) error {
			pred, succ := created[predIdx], created[succIdx]
			if pred.ID == succ.ID || isAncestor(pred.path, succ.path) || isAncestor(succ.path, pred.path) {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: link between an item and its own parent or child skipped", jiraName(is)))
				return nil
			}
			if seen[[2]string{pred.ID, succ.ID}] {
				return nil
			}
			seen[[2]string{pred.ID, succ.ID}] = true
			var id string
			if err := tx.QueryRow(ctx, `INSERT INTO dependency (tenant_id, predecessor_id, successor_id, dep_type, lag_days)
				VALUES (app.current_tenant(), $1, $2, 'FS', 0) RETURNING id`, pred.ID, succ.ID).Scan(&id); err != nil {
				return err
			}
			res.Dependencies++
			return audit(ctx, tx, a, "dependency", id, "create", nil, map[string]any{"predecessor": pred.Key, "successor": succ.Key, "type": "FS", "lag_days": 0, "source": "jira"})
		}
		for i, is := range f.Issues {
			for _, k := range is.Blocks {
				j, ok := byKey[k]
				if !ok {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: blocked issue %s is not in the file; link skipped", jiraName(is), k))
					continue
				}
				if err := addLink(is, i, j); err != nil {
					return err
				}
			}
			for _, k := range is.BlockedBy {
				j, ok := byKey[k]
				if !ok {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: blocking issue %s is not in the file; link skipped", jiraName(is), k))
					continue
				}
				if err := addLink(is, j, i); err != nil {
					return err
				}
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
	if len(f.Ignored) > 0 && err == nil {
		res.Warnings = append(res.Warnings, "columns not imported: "+strings.Join(f.Ignored, ", "))
	}
	return res, err
}

func jiraName(is jira.Issue) string {
	if is.Key != "" {
		return is.Key
	}
	return fmt.Sprintf("row %d", is.Row)
}

// jiraOrder resolves each issue's parent (by issue id or key) and returns
// the issues ordered so that parents come before their children. Parents
// missing from the file or in a cycle are dropped with a warning.
func jiraOrder(issues []jira.Issue) (order []int, parentOf map[int]int, warns []string) {
	idx := map[string]int{}
	for i, is := range issues {
		if is.ID != "" {
			idx["id:"+is.ID] = i
		}
		if is.Key != "" {
			idx["key:"+is.Key] = i
		}
	}
	parentOf = map[int]int{}
	for i, is := range issues {
		ref, via := is.Parent, "parent"
		if ref == "" {
			ref, via = is.EpicLink, "epic"
		}
		if ref == "" {
			continue
		}
		j, ok := idx["id:"+ref]
		if !ok {
			j, ok = idx["key:"+ref]
		}
		switch {
		case !ok:
			warns = append(warns, fmt.Sprintf("%s: %s %s is not in the file; placed at the top level", jiraName(is), via, ref))
		case j == i:
			warns = append(warns, fmt.Sprintf("%s: is its own parent; placed at the top level", jiraName(is)))
		default:
			parentOf[i] = j
		}
	}
	// Depth-first from the roots keeps file order among siblings.
	children := map[int][]int{}
	for i := range issues {
		if j, ok := parentOf[i]; ok {
			children[j] = append(children[j], i)
		}
	}
	done := make([]bool, len(issues))
	var walk func(i int)
	walk = func(i int) {
		done[i] = true
		order = append(order, i)
		for _, c := range children[i] {
			if !done[c] {
				walk(c)
			}
		}
	}
	for i := range issues {
		if _, ok := parentOf[i]; !ok {
			walk(i)
		}
	}
	for i := range issues { // left over = in a parent cycle
		if !done[i] {
			warns = append(warns, fmt.Sprintf("%s: parent cycle; placed at the top level", jiraName(issues[i])))
			delete(parentOf, i)
			walk(i)
		}
	}
	return order, parentOf, warns
}

type jiraUser struct{ id, email, name string }

func jiraUsers(ctx context.Context, tx pgx.Tx) ([]jiraUser, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, lower(email), lower(display_name) FROM app_user
		WHERE status = 'active' AND kind = 'human'`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (jiraUser, error) {
		var u jiraUser
		return u, r.Scan(&u.id, &u.email, &u.name)
	})
}

// jiraCreate maps one issue to a new work item. Warnings are generic per
// value (unknown type, status, priority, person) so they are reported once.
func jiraCreate(is jira.Issue, cols []BoardColumn, users []jiraUser) (WorkItemCreate, []string) {
	var warns []string
	title := is.Summary
	if title == "" {
		title = jiraName(is)
	}
	if r := []rune(title); len(r) > 500 {
		title = string(r[:500])
	}
	in := WorkItemCreate{Title: title, StoryPoints: is.StoryPoints, EstimateHours: is.Estimate, RemainingHours: is.Remaining}
	t, ok := jiraTypes[strings.ToLower(is.Type)]
	if !ok {
		t = "task"
		if is.Type != "" {
			warns = append(warns, fmt.Sprintf("issue type %q imported as task", is.Type))
		}
	}
	in.Type = t
	if t == "milestone" {
		zero := 0
		in.DurationDays = &zero
	}
	if is.Description != "" {
		d := is.Description
		in.Description = &d
	}
	if is.DueDate != "" {
		d := is.DueDate
		in.Deadline = &d
	}
	if is.Priority != "" {
		if pr, ok := jiraPriority[strings.ToLower(is.Priority)]; ok {
			in.Priority = &pr
		} else {
			warns = append(warns, fmt.Sprintf("priority %q imported as 3 (medium)", is.Priority))
		}
	}
	in.Status = jiraStatus(is, cols)
	if in.Status == "" {
		in.Status = cols[0].Status
		if is.Status != "" {
			warns = append(warns, fmt.Sprintf("status %q imported as %q", is.Status, cols[0].Name))
		}
	}
	if is.Assignee != "" {
		a := strings.ToLower(is.Assignee)
		var match []string
		for _, u := range users {
			if u.email == a || u.name == a {
				match = append(match, u.id)
			}
		}
		if match = slices.Compact(match); len(match) == 1 {
			in.AssigneeID = &match[0]
		} else {
			warns = append(warns, fmt.Sprintf("assignee %q matches no single active user; left unassigned", is.Assignee))
		}
	}
	return in, warns
}

// jiraStatus finds the board column for an issue: same status name or key,
// else the first column of the issue's (or the guessed) status category.
func jiraStatus(is jira.Issue, cols []BoardColumn) string {
	if is.Status == "" {
		return ""
	}
	name := strings.ToLower(is.Status)
	id := strings.ReplaceAll(name, " ", "_")
	for _, c := range cols {
		if c.Status == id || strings.ToLower(c.Name) == name {
			return c.Status
		}
	}
	cat := jiraCategory[name]
	switch strings.ToLower(is.StatusCat) {
	case "to do", "new":
		cat = "todo"
	case "in progress", "indeterminate":
		cat = "in_progress"
	case "done", "complete":
		cat = "done"
	}
	for _, c := range cols {
		if cat != "" && c.Category == cat {
			return c.Status
		}
	}
	return ""
}
