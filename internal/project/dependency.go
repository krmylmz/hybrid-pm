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

// Dependency links two work items of one project (FR-307): the successor
// waits for the predecessor according to Type, shifted by LagDays working
// days (negative = lead).
type Dependency struct {
	ID             string `json:"id"`
	PredecessorID  string `json:"predecessor_id"`
	PredecessorKey string `json:"predecessor_key"`
	SuccessorID    string `json:"successor_id"`
	SuccessorKey   string `json:"successor_key"`
	Type           string `json:"type"`
	LagDays        int    `json:"lag_days"`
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

const depCols = `d.id, d.predecessor_id, pp.key || '-' || pw.seq, d.successor_id, sp.key || '-' || sw.seq,
	trim(d.dep_type), d.lag_days`

const depFrom = ` FROM dependency d
	JOIN work_item pw ON pw.id = d.predecessor_id AND pw.deleted_at IS NULL
	JOIN project pp ON pp.id = pw.project_id
	JOIN work_item sw ON sw.id = d.successor_id AND sw.deleted_at IS NULL
	JOIN project sp ON sp.id = sw.project_id`

func scanDep(row pgx.Row) (Dependency, error) {
	var d Dependency
	err := row.Scan(&d.ID, &d.PredecessorID, &d.PredecessorKey, &d.SuccessorID, &d.SuccessorKey, &d.Type, &d.LagDays)
	return d, err
}

// loadDeps returns the live dependencies whose successor is in the project.
// Links to deleted items are ignored (soft delete keeps the rows).
func loadDeps(ctx context.Context, tx pgx.Tx, projectID string) ([]Dependency, error) {
	rows, err := tx.Query(ctx, `SELECT `+depCols+depFrom+` WHERE sw.project_id = $1
		ORDER BY sw.seq, pw.seq`, projectID)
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
	var d Dependency
	var projectID string
	err := tx.QueryRow(ctx, q, id).Scan(&d.ID, &d.PredecessorID, &d.PredecessorKey, &d.SuccessorID,
		&d.SuccessorKey, &d.Type, &d.LagDays, &projectID)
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

// CreateDependency links two items of the project. Both must be live items
// of this project, neither may contain the other (a summary already spans
// its children), and the link must not close a cycle.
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
		pred, err := getItem(ctx, tx, in.Predecessor, false)
		if err != nil || pred.ProjectKey != p.Key {
			return apperr.Invalid("predecessor", "no such work item in this project")
		}
		succ, err := getItem(ctx, tx, in.Successor, false)
		if err != nil || succ.ProjectKey != p.Key {
			return apperr.Invalid("successor", "no such work item in this project")
		}
		if pred.ID == succ.ID {
			return apperr.Invalid("successor", "an item cannot depend on itself")
		}
		if isAncestor(pred.path, succ.path) || isAncestor(succ.path, pred.path) {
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
