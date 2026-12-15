package project

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Dependency links two work items (FR-307): the successor waits for the
// predecessor according to Type, shifted by LagDays working days
// (negative = lead). Links inside a project are scheduled together; a link
// between projects (FR-208, milestone to milestone) is External, and the
// successor's project uses the predecessor's saved date (PredecessorFinish).
type Dependency struct {
	ID                 string  `json:"id"`
	PredecessorID      string  `json:"predecessor_id"`
	PredecessorKey     string  `json:"predecessor_key"`
	PredecessorProject string  `json:"predecessor_project"`
	SuccessorID        string  `json:"successor_id"`
	SuccessorKey       string  `json:"successor_key"`
	SuccessorProject   string  `json:"successor_project"`
	Type               string  `json:"type"`
	LagDays            int     `json:"lag_days"`
	External           bool    `json:"external"`
	PredecessorFinish  *string `json:"predecessor_finish,omitempty"` // external links only
}

// DependencyCreate takes item ids or keys (HPM-12).
type DependencyCreate struct {
	Predecessor string `json:"predecessor"`
	Successor   string `json:"successor"`
	Type        string `json:"type"`     // FS (default), SS, FF, SF
	LagDays     int    `json:"lag_days"` // working days; negative = lead
}

type DependencyPatch struct {
	Type    Opt[string] `json:"type"`
	LagDays Opt[int]    `json:"lag_days"`
}

var depTypes = map[string]bool{"FS": true, "SS": true, "FF": true, "SF": true}

// maxLag bounds lag/lead to about ten working years.
const maxLag = 2600

func checkDep(typ string, lag int) error {
	if !depTypes[typ] {
		return apperr.Invalid("type", "one of FS, SS, FF, SF")
	}
	if lag < -maxLag || lag > maxLag {
		return apperr.Invalid("lag_days", "must be between %d and %d", -maxLag, maxLag)
	}
	return nil
}

const depCols = `d.id, d.predecessor_id, pp.key || '-' || pw.seq, pp.key, d.successor_id, sp.key || '-' || sw.seq, sp.key,
	trim(d.dep_type), d.lag_days, to_char(pw.finish_date, 'YYYY-MM-DD')`

const depFrom = ` FROM dependency d
	JOIN work_item pw ON pw.id = d.predecessor_id AND pw.deleted_at IS NULL
	JOIN project pp ON pp.id = pw.project_id
	JOIN work_item sw ON sw.id = d.successor_id AND sw.deleted_at IS NULL
	JOIN project sp ON sp.id = sw.project_id`

func depDest(d *Dependency, extra ...any) []any {
	return append([]any{&d.ID, &d.PredecessorID, &d.PredecessorKey, &d.PredecessorProject, &d.SuccessorID,
		&d.SuccessorKey, &d.SuccessorProject, &d.Type, &d.LagDays, &d.PredecessorFinish}, extra...)
}

func scanDep(row pgx.Row, extra ...any) (Dependency, error) {
	var d Dependency
	err := row.Scan(depDest(&d, extra...)...)
	d.External = d.PredecessorProject != d.SuccessorProject
	if !d.External {
		d.PredecessorFinish = nil
	}
	return d, err
}

// loadDeps returns the project's live dependencies: links inside it and
// links to or from other projects. Links to deleted items are ignored
// (soft delete keeps the rows).
func loadDeps(ctx context.Context, tx pgx.Tx, projectID string) ([]Dependency, error) {
	rows, err := tx.Query(ctx, `SELECT `+depCols+depFrom+` WHERE sw.project_id = $1 OR pw.project_id = $1
		ORDER BY sp.key = pp.key DESC, sw.seq, pw.seq`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Dependency{}
	for rows.Next() {
		d, err := scanDep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListDependencies returns the project's dependencies.
func (s *Service) ListDependencies(ctx context.Context, a Actor, projectKey string) ([]Dependency, error) {
	var out []Dependency
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		out, err = loadDeps(ctx, tx, p.ID)
		return err
	})
	return out, err
}

func getDep(ctx context.Context, tx pgx.Tx, id string, forUpdate bool) (Dependency, string, error) {
	if !uuidRe.MatchString(id) {
		return Dependency{}, "", apperr.NotFound("dependency")
	}
	q := `SELECT ` + depCols + `, sw.project_id` + depFrom + ` WHERE d.id = $1`
	if forUpdate {
		q += ` FOR UPDATE OF d`
	}
	var projectID string
	d, err := scanDep(tx.QueryRow(ctx, q, id), &projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, "", apperr.NotFound("dependency")
	}
	return d, projectID, err
}

// writableProject loads a project by id and refuses archived ones.
func writableProject(ctx context.Context, tx pgx.Tx, projectID string) error {
	var archived bool
	if err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM project WHERE id = $1 FOR UPDATE`,
		projectID).Scan(&archived); err != nil {
		return err
	}
	if archived {
		return errArchived
	}
	return nil
}

// CreateDependency links two items; the successor is in the project. Inside
// a project neither item may contain the other (a summary already spans its
// children). A predecessor in another project (FR-208) must be a milestone
// the caller can read, linked to a milestone here. No link may close a cycle,
// across projects included.
func (s *Service) CreateDependency(ctx context.Context, a Actor, projectKey string, in DependencyCreate) (Dependency, error) {
	in.Type = strings.ToUpper(strings.TrimSpace(in.Type))
	if in.Type == "" {
		in.Type = "FS"
	}
	if err := checkDep(in.Type, in.LagDays); err != nil {
		return Dependency{}, err
	}
	var d Dependency
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessWrite)
		if err != nil {
			return err
		}
		// Lock the project: dependency writes of one project are serialised,
		// so two concurrent links cannot each pass the cycle check.
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		succ, err := getItem(ctx, tx, in.Successor, false)
		if err != nil || succ.ProjectKey != p.Key {
			return apperr.Invalid("successor", "no such work item in this project")
		}
		pred, err := getItem(ctx, tx, in.Predecessor, false)
		if err == nil && pred.ProjectKey != p.Key {
			err = requireFor(ctx, tx, a, pred.projectID, AccessRead, "work item")
		}
		if err != nil {
			return apperr.Invalid("predecessor", "no such work item")
		}
		external := pred.ProjectKey != p.Key
		if external {
			if pred.Type != "milestone" || succ.Type != "milestone" {
				return apperr.Invalid("predecessor", "links between projects join two milestones")
			}
			// Serialise cross-project link writes of the tenant, so two
			// concurrent links cannot each pass the cycle check.
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('cross_dep:' || app.current_tenant()::text))`); err != nil {
				return err
			}
			if err := checkCrossAcyclic(ctx, tx, succ, pred); err != nil {
				return err
			}
		}
		if pred.ID == succ.ID {
			return apperr.Invalid("successor", "an item cannot depend on itself")
		}
		if !external && (isAncestor(pred.path, succ.path) || isAncestor(succ.path, pred.path)) {
			return apperr.Invalid("successor", "an item cannot depend on its own parent or child")
		}
		var id string
		err = tx.QueryRow(ctx, `
			INSERT INTO dependency (tenant_id, predecessor_id, successor_id, dep_type, lag_days)
			VALUES (app.current_tenant(), $1, $2, $3, $4) RETURNING id`,
			pred.ID, succ.ID, in.Type, in.LagDays).Scan(&id)
		if isUnique(err) {
			return apperr.Conflict("dependency_exists", "these items are already linked")
		}
		if err != nil {
			return err
		}
		if err := checkAcyclic(ctx, tx, p.ID); err != nil {
			return err
		}
		if d, _, err = getDep(ctx, tx, id, false); err != nil {
			return err
		}
		return audit(ctx, tx, a, "dependency", d.ID, "create", nil, d)
	})
	return d, err
}

// UpdateDependency changes a link's type or lag.
func (s *Service) UpdateDependency(ctx context.Context, a Actor, id string, in DependencyPatch) (Dependency, error) {
	var d Dependency
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, projectID, err := getDep(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := requireFor(ctx, tx, a, projectID, AccessWrite, "dependency"); err != nil {
			return err
		}
		if err := writableProject(ctx, tx, projectID); err != nil {
			return err
		}
		after := before
		if in.Type.Set {
			if !in.Type.Valid {
				return apperr.Invalid("type", "one of FS, SS, FF, SF")
			}
			after.Type = strings.ToUpper(strings.TrimSpace(in.Type.V))
		}
		if in.LagDays.Set {
			if !in.LagDays.Valid {
				return apperr.Invalid("lag_days", "must be a number")
			}
			after.LagDays = in.LagDays.V
		}
		if err := checkDep(after.Type, after.LagDays); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE dependency SET dep_type = $2, lag_days = $3 WHERE id = $1`,
			before.ID, after.Type, after.LagDays); err != nil {
			return err
		}
		d = after
		return audit(ctx, tx, a, "dependency", d.ID, "update", before, d)
	})
	return d, err
}

// DeleteDependency removes a link.
func (s *Service) DeleteDependency(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		d, projectID, err := getDep(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := requireFor(ctx, tx, a, projectID, AccessWrite, "dependency"); err != nil {
			return err
		}
		if err := writableProject(ctx, tx, projectID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM dependency WHERE id = $1`, d.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "dependency", d.ID, "delete", d, nil)
	})
}

// isAncestor reports whether the item at path a contains the item at path b.
func isAncestor(a, b string) bool { return strings.HasPrefix(b, a+".") }

// checkAcyclic loads the project's network (with summary links expanded to
// their leaves) and fails with a 422 naming the items in a cycle.
func checkAcyclic(ctx context.Context, tx pgx.Tx, projectID string) error {
	items, err := loadTree(ctx, tx, projectID)
	if err != nil {
		return err
	}
	deps, err := loadDeps(ctx, tx, projectID)
	if err != nil {
		return err
	}
	n := buildNetwork(items, deps)
	_, err = schedule.Run(schedule.Input{ProjectStart: 0, Tasks: n.tasks, Deps: n.deps})
	return n.cycleError(err)
}

// checkCrossAcyclic fails if pred can already be reached from succ, so a
// new link pred -> succ between projects would close a cycle. It walks
// leaf-level links inside each project (summary links expanded) and the
// links between projects.
func checkCrossAcyclic(ctx context.Context, tx pgx.Tx, succ, pred WorkItem) error {
	cross := map[string][]string{} // predecessor -> successors in other projects
	rows, err := tx.Query(ctx, `SELECT d.predecessor_id, d.successor_id`+depFrom+` WHERE pw.project_id <> sw.project_id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p, s string
		if err := rows.Scan(&p, &s); err != nil {
			rows.Close()
			return err
		}
		cross[p] = append(cross[p], s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	projectOf := map[string]string{succ.ID: succ.projectID}
	inner := map[string]map[string][]string{} // project -> leaf -> successor leaves
	next := func(id string) ([]string, error) {
		pid := projectOf[id]
		adj, ok := inner[pid]
		if !ok {
			items, err := loadTree(ctx, tx, pid)
			if err != nil {
				return nil, err
			}
			deps, err := loadDeps(ctx, tx, pid)
			if err != nil {
				return nil, err
			}
			adj = map[string][]string{}
			for _, d := range buildNetwork(items, deps).deps {
				adj[d.Pred] = append(adj[d.Pred], d.Succ)
			}
			for _, w := range items {
				projectOf[w.ID] = pid
			}
			inner[pid] = adj
		}
		return append(append([]string{}, adj[id]...), cross[id]...), nil
	}
	// The cross targets' projects are unknown until loaded; look them up.
	seen := map[string]bool{succ.ID: true}
	queue := []string{succ.ID}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if id == pred.ID {
			return apperr.Conflict("dependency_cycle", "this link would close a cycle between projects through "+succ.Key)
		}
		if _, ok := projectOf[id]; !ok {
			var pid string
			if err := tx.QueryRow(ctx, `SELECT project_id FROM work_item WHERE id = $1`, id).Scan(&pid); err != nil {
				return err
			}
			projectOf[id] = pid
		}
		out, err := next(id)
		if err != nil {
			return err
		}
		for _, n := range out {
			if !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	return nil
}
