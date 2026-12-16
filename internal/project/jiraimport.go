package project

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/importlog"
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
// Assignees are matched to users and resources (or created, ADR 0037) and
// the "Sprint" column becomes the project's sprints (planned, back to back).
// Project managers only; dryRun checks everything and writes nothing.
func (s *Service) ImportJira(ctx context.Context, a Actor, projectKey string, data []byte, dryRun bool, opts ImportOptions) (ImportResult, error) {
	res := newImportResult(a, dryRun)
	f, err := jira.Parse(data)
	if err != nil {
		return res, apperr.Invalid("csv", "%s", err.Error())
	}
	if len(f.Issues) == 0 {
		return res, apperr.Invalid("csv", "the file has no issues")
	}
	res.note(f.Notes...)
	order, parentOf, notes := jiraOrder(f.Issues)
	res.note(notes...)
	for _, is := range f.Issues {
		if is.Assignee == "" {
			continue
		}
		pp := res.person(is.Assignee)
		if pp == nil {
			res.People = append(res.People, ImportPerson{Name: is.Assignee})
			pp = &res.People[len(res.People)-1]
			if strings.Contains(is.Assignee, "@") {
				pp.Email = is.Assignee
			}
		}
		pp.Items++
		if is.Estimate != nil {
			pp.Hours += *is.Estimate
		}
	}
	sprintIdx := map[string]int{}
	for _, is := range f.Issues {
		if is.Sprint == "" {
			continue
		}
		k := strings.ToLower(is.Sprint)
		if _, ok := sprintIdx[k]; !ok {
			sprintIdx[k] = len(res.Sprints)
			res.Sprints = append(res.Sprints, ImportSprint{Name: is.Sprint})
		}
		res.Sprints[sprintIdx[k]].Items++
	}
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
		if err := resolvePeople(ctx, tx, a, p, &res, opts, "", "", 0); err != nil {
			return err
		}
		if err := importSprints(ctx, tx, a, p, &res, opts); err != nil {
			return err
		}
		created := map[int]WorkItem{} // by index in f.Issues
		byKey := map[string]int{}
		reported := map[string]bool{}
		for _, i := range order {
			is := f.Issues[i]
			in, notes := jiraCreate(is, cols)
			for _, n := range notes {
				if k := n.Code + "\x00" + n.Args["value"]; !reported[k] {
					reported[k] = true
					res.note(n)
				}
			}
			if title := []rune(is.Summary); len(title) > 500 {
				res.note(importlog.Warn("title_truncated", jiraName(is), "summary longer than 500 characters; shortened"))
			}
			var resourceID *string
			if is.Assignee != "" {
				if pp := res.person(is.Assignee); pp != nil {
					in.AssigneeID, resourceID = pp.UserID, pp.ResourceID
				}
			}
			if is.Sprint != "" && sprintable[in.Type] {
				if sp := res.Sprints[sprintIdx[strings.ToLower(is.Sprint)]]; sp.id != "" {
					in.SprintID = &sp.id
				}
			}
			if pi, ok := parentOf[i]; ok {
				parent := created[pi]
				if parent.Type == "milestone" {
					res.note(importlog.Warn("parent_milestone", jiraName(is), "parent {parent} is a milestone; placed at the top level", "parent", parent.Title))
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
			res.ByType[item.Type]++
			if item.AssigneeID != nil {
				res.Assigned++
			}
			if resourceID != nil {
				h := 0.0
				if is.Estimate != nil {
					h = *is.Estimate
				}
				if err := addAssignment(ctx, tx, a, item, *resourceID, h); err != nil {
					return err
				}
				res.Assignments++
			}
		}
		seen := map[[2]string]bool{}
		addLink := func(is jira.Issue, predIdx, succIdx int) error {
			pred, succ := created[predIdx], created[succIdx]
			if pred.ID == succ.ID || isAncestor(pred.path, succ.path) || isAncestor(succ.path, pred.path) {
				res.note(importlog.Warn("link_parent_child", jiraName(is), "link between an item and its own parent or child skipped"))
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
					res.note(importlog.Warn("link_missing", jiraName(is), "blocked issue {key} is not in the file; link skipped", "key", k))
					continue
				}
				if err := addLink(is, i, j); err != nil {
					return err
				}
			}
			for _, k := range is.BlockedBy {
				j, ok := byKey[k]
				if !ok {
					res.note(importlog.Warn("link_missing", jiraName(is), "blocking issue {key} is not in the file; link skipped", "key", k))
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
		res.note(importlog.Inform("columns_ignored", "", "columns not imported: {columns}", "columns", strings.Join(f.Ignored, ", ")))
	}
	return res, err
}

// sprintable are the item types the backlog plans into sprints.
var sprintable = map[string]bool{"story": true, "task": true, "bug": true}

// importSprints finds or creates the file's sprints. A sprint whose name is
// already in the project is reused (unless closed); new ones are planned
// back to back, since the export has no sprint dates.
func importSprints(ctx context.Context, tx pgx.Tx, a Actor, p Project, res *ImportResult, opts ImportOptions) error {
	if len(res.Sprints) == 0 {
		return nil
	}
	if opts.Sprints != nil && !*opts.Sprints {
		res.note(importlog.Inform("sprints_skipped", "", "sprints not imported (turned off); items stay in the backlog"))
		return nil
	}
	days := opts.SprintDays
	if days == 0 {
		days = 14
	}
	if days < 1 || days > 90 {
		return apperr.Invalid("sprint_days", "between 1 and 90")
	}
	start := opts.SprintStart
	if start == "" && p.StartDate != nil {
		start = *p.StartDate
	}
	if start == "" {
		start = time.Now().UTC().Format(time.DateOnly)
	}
	at, err := time.Parse(time.DateOnly, start)
	if err != nil {
		return apperr.Invalid("sprint_start", "a date (YYYY-MM-DD)")
	}
	existing := map[string]ImportSprint{}
	rows, err := tx.Query(ctx, `SELECT id::text, name, state, start_date::text, end_date::text FROM sprint WHERE project_id = $1`, p.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var sp ImportSprint
		if err := rows.Scan(&sp.id, &sp.Name, &sp.State, &sp.StartDate, &sp.EndDate); err != nil {
			rows.Close()
			return err
		}
		existing[strings.ToLower(sp.Name)] = sp
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// New sprints in natural name order (Sprint 2 before Sprint 10).
	order := make([]int, len(res.Sprints))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int { return naturalCmp(res.Sprints[x].Name, res.Sprints[y].Name) })
	for _, i := range order {
		sp := &res.Sprints[i]
		if ex, ok := existing[strings.ToLower(sp.Name)]; ok {
			sp.Exists, sp.State, sp.StartDate, sp.EndDate = true, ex.State, ex.StartDate, ex.EndDate
			if ex.State == "closed" {
				res.note(importlog.Warn("sprint_closed", sp.Name, "sprint is already closed in the project; its {items} item(s) stay in the backlog", "items", sp.Items))
				continue
			}
			sp.id = ex.id
			res.note(importlog.Inform("sprint_reused", sp.Name, "sprint already in the project; {items} item(s) added to it", "items", sp.Items))
			continue
		}
		name, err := validSprintName(sp.Name)
		if err != nil {
			res.note(importlog.Warn("sprint_invalid", sp.Name, "not a valid sprint name; its items stay in the backlog"))
			continue
		}
		end := at.AddDate(0, 0, days-1)
		sp.State, sp.StartDate, sp.EndDate = "planned", at.Format(time.DateOnly), end.Format(time.DateOnly)
		if err := tx.QueryRow(ctx, `INSERT INTO sprint (tenant_id, project_id, name, start_date, end_date)
			VALUES (app.current_tenant(), $1, $2, $3::date, $4::date) RETURNING id::text`, p.ID, name, sp.StartDate, sp.EndDate).Scan(&sp.id); err != nil {
			return mapDBError(err)
		}
		if err := audit(ctx, tx, a, "sprint", sp.id, "create", nil, map[string]any{"name": name, "start_date": sp.StartDate, "end_date": sp.EndDate, "source": "jira"}); err != nil {
			return err
		}
		res.SprintsCreated++
		res.note(importlog.Inform("sprint_created", sp.Name, "sprint created as planned, {start} – {end}, with {items} item(s)", "start", sp.StartDate, "end", sp.EndDate, "items", sp.Items))
		at = end.AddDate(0, 0, 1)
	}
	if res.SprintsCreated > 0 {
		res.note(importlog.Inform("sprint_dates", "", "Jira exports carry no sprint dates: the new sprints are back to back, {days} days each; adjust them on the Backlog screen", "days", days))
	}
	return nil
}

// naturalCmp orders names with numbers by value: "Sprint 2" < "Sprint 10".
func naturalCmp(x, y string) int {
	for x != "" && y != "" {
		dx, dy := leadingDigits(x), leadingDigits(y)
		if dx != "" && dy != "" {
			nx, ny := strings.TrimLeft(dx, "0"), strings.TrimLeft(dy, "0")
			if c := cmp.Compare(len(nx), len(ny)); c != 0 {
				return c
			}
			if c := strings.Compare(nx, ny); c != 0 {
				return c
			}
			x, y = x[len(dx):], y[len(dy):]
			continue
		}
		rx, sx := utf8.DecodeRuneInString(x)
		ry, sy := utf8.DecodeRuneInString(y)
		if c := cmp.Compare(unicode.ToLower(rx), unicode.ToLower(ry)); c != 0 {
			return c
		}
		x, y = x[sx:], y[sy:]
	}
	return cmp.Compare(len(x), len(y))
}

func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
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
func jiraOrder(issues []jira.Issue) (order []int, parentOf map[int]int, warns []importlog.Note) {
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
			warns = append(warns, importlog.Warn("parent_missing", jiraName(is), "{via} {ref} is not in the file; placed at the top level", "via", via, "ref", ref))
		case j == i:
			warns = append(warns, importlog.Warn("parent_self", jiraName(is), "is its own parent; placed at the top level"))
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
			warns = append(warns, importlog.Warn("parent_cycle", jiraName(issues[i]), "parent cycle; placed at the top level"))
			delete(parentOf, i)
			walk(i)
		}
	}
	return order, parentOf, warns
}

// jiraCreate maps one issue to a new work item. Warnings are generic per
// value (unknown type, status, priority, person) so they are reported once.
func jiraCreate(is jira.Issue, cols []BoardColumn) (WorkItemCreate, []importlog.Note) {
	var warns []importlog.Note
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
			warns = append(warns, importlog.Warn("type_unknown", jiraName(is), "issue type {value} imported as task", "value", is.Type))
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
			warns = append(warns, importlog.Warn("priority_unknown", jiraName(is), "priority {value} imported as 3 (medium)", "value", is.Priority))
		}
	}
	in.Status = jiraStatus(is, cols)
	if in.Status == "" {
		in.Status = cols[0].Status
		if is.Status != "" {
			warns = append(warns, importlog.Warn("status_unknown", jiraName(is), "status {value} imported as {column}", "value", is.Status, "column", cols[0].Name))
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
