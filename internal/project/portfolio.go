package project

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Portfolios and programs (FR-201, ADR 0016). A portfolio is a top-level
// group; a program sits under a portfolio or another program. Projects join
// one through their portfolio_id (PATCH /projects/{key}, project managers).
// Everyone signed in sees the structure (names only); portfolios.manage
// defines it. The owner is its manager: they manage every project under it
// like its project manager and decide the steps its projects' approval rules give them (ADR 0055).

// Portfolio is a portfolio or a program.
type Portfolio struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parent_id"`
	Kind     string  `json:"kind"` // portfolio, program
	Name     string  `json:"name"`
	OwnerID  *string `json:"owner_id"`
	Owner    *string `json:"owner"` // display name
	// Projects counts the live projects directly in it (all of the
	// tenant's, whether or not the caller can see them).
	Projects int `json:"projects"`
}

type PortfolioCreate struct {
	Kind     string  `json:"kind"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id"`
	OwnerID  *string `json:"owner_id"`
}

type PortfolioPatch struct {
	Name     Opt[string] `json:"name"`
	ParentID Opt[string] `json:"parent_id"`
	OwnerID  Opt[string] `json:"owner_id"`
}

const portfolioCols = `f.id, f.parent_id, f.kind, f.name, f.owner_id, u.display_name,
	(SELECT count(*) FROM project p WHERE p.portfolio_id = f.id AND p.archived_at IS NULL)`

const portfolioFrom = ` FROM portfolio f LEFT JOIN app_user u ON u.id = f.owner_id`

func scanPortfolio(row pgx.Row) (Portfolio, error) {
	var f Portfolio
	err := row.Scan(&f.ID, &f.ParentID, &f.Kind, &f.Name, &f.OwnerID, &f.Owner, &f.Projects)
	return f, err
}

func getPortfolio(ctx context.Context, tx pgx.Tx, id string) (Portfolio, error) {
	if !uuidRe.MatchString(id) {
		return Portfolio{}, apperr.NotFound("portfolio")
	}
	f, err := scanPortfolio(tx.QueryRow(ctx, `SELECT `+portfolioCols+portfolioFrom+` WHERE f.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return f, apperr.NotFound("portfolio")
	}
	return f, err
}

func validPortfolioName(n string) (string, error) {
	n = trimmed(n)
	if n == "" || len(n) > 200 {
		return "", apperr.Invalid("name", "required, at most 200 characters")
	}
	return n, nil
}

// checkParent: a portfolio has no parent; a program needs one (a portfolio
// or a program) that is not the program itself or one of its descendants.
func checkParent(ctx context.Context, tx pgx.Tx, kind string, self string, parent *string) error {
	if kind == "portfolio" {
		if parent != nil {
			return apperr.Invalid("parent_id", "a portfolio is top level; only programs have a parent")
		}
		return nil
	}
	if parent == nil {
		return apperr.Invalid("parent_id", "a program sits under a portfolio or a program")
	}
	if _, err := getPortfolio(ctx, tx, *parent); err != nil {
		return apperr.Invalid("parent_id", "does not exist")
	}
	if self == "" {
		return nil
	}
	var cycle bool
	if err := tx.QueryRow(ctx, `WITH RECURSIVE up AS (SELECT id, parent_id FROM portfolio WHERE id = $1
			UNION SELECT p.id, p.parent_id FROM portfolio p JOIN up ON p.id = up.parent_id)
		SELECT EXISTS (SELECT 1 FROM up WHERE id = $2)`, *parent, self).Scan(&cycle); err != nil {
		return err
	}
	if cycle {
		return apperr.Invalid("parent_id", "a program cannot sit under itself or its own programs")
	}
	return nil
}

// ListPortfolios returns every portfolio and program, parents before
// children, by name.
func (s *Service) ListPortfolios(ctx context.Context, a Actor) ([]Portfolio, error) {
	out := []Portfolio{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+portfolioCols+portfolioFrom+` ORDER BY lower(f.name), f.id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		var all []Portfolio
		for rows.Next() {
			f, err := scanPortfolio(rows)
			if err != nil {
				return err
			}
			all = append(all, f)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		// Depth first from the top-level portfolios (and orphans, if any).
		kids := map[string][]Portfolio{}
		known := map[string]bool{}
		for _, f := range all {
			known[f.ID] = true
		}
		var roots []Portfolio
		for _, f := range all {
			if f.ParentID == nil || !known[*f.ParentID] {
				roots = append(roots, f)
			} else {
				kids[*f.ParentID] = append(kids[*f.ParentID], f)
			}
		}
		seen := map[string]bool{}
		var walk func(f Portfolio)
		walk = func(f Portfolio) {
			if seen[f.ID] {
				return
			}
			seen[f.ID] = true
			out = append(out, f)
			for _, k := range kids[f.ID] {
				walk(k)
			}
		}
		for _, r := range roots {
			walk(r)
		}
		return nil
	})
	return out, err
}

// CreatePortfolio adds a portfolio or a program.
func (s *Service) CreatePortfolio(ctx context.Context, a Actor, in PortfolioCreate) (Portfolio, error) {
	if !a.Can(perm.PortfoliosManage) {
		return Portfolio{}, apperr.Forbidden("only admins and the PMO define portfolios and programs")
	}
	if in.Kind != "portfolio" && in.Kind != "program" {
		return Portfolio{}, apperr.Invalid("kind", "portfolio or program")
	}
	name, err := validPortfolioName(in.Name)
	if err != nil {
		return Portfolio{}, err
	}
	var f Portfolio
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if err := checkParent(ctx, tx, in.Kind, "", in.ParentID); err != nil {
			return err
		}
		if err := checkRef(ctx, tx, "owner_id", `SELECT 1 FROM app_user WHERE id = $1 AND status = 'active' AND kind = 'human'`, in.OwnerID); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO portfolio (tenant_id, parent_id, kind, name, owner_id)
			VALUES (app.current_tenant(), $1, $2, $3, $4) RETURNING id`, in.ParentID, in.Kind, name, in.OwnerID).Scan(&id); err != nil {
			return mapDBError(err)
		}
		if f, err = getPortfolio(ctx, tx, id); err != nil {
			return err
		}
		return audit(ctx, tx, a, "portfolio", f.ID, "create", nil, f)
	})
	return f, err
}

// UpdatePortfolio renames, re-owns or (programs) moves a portfolio.
func (s *Service) UpdatePortfolio(ctx context.Context, a Actor, id string, in PortfolioPatch) (Portfolio, error) {
	if !a.Can(perm.PortfoliosManage) {
		return Portfolio{}, apperr.Forbidden("only admins and the PMO define portfolios and programs")
	}
	var f Portfolio
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := getPortfolio(ctx, tx, id)
		if err != nil {
			return err
		}
		u := &update{}
		if in.Name.Set {
			n, err := validPortfolioName(in.Name.V)
			if err != nil || !in.Name.Valid {
				return apperr.Invalid("name", "required, at most 200 characters")
			}
			u.set("name", "", n)
		}
		if in.ParentID.Set {
			if err := checkParent(ctx, tx, before.Kind, before.ID, ptrOf(in.ParentID)); err != nil {
				return err
			}
			u.set("parent_id", "::uuid", in.ParentID.arg())
		}
		if in.OwnerID.Set {
			if err := checkRef(ctx, tx, "owner_id", `SELECT 1 FROM app_user WHERE id = $1 AND status = 'active' AND kind = 'human'`, ptrOf(in.OwnerID)); err != nil {
				return err
			}
			u.set("owner_id", "::uuid", in.OwnerID.arg())
		}
		if len(u.sets) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE portfolio SET `+u.clause()+` WHERE id = `+u.bind(before.ID), u.args...); err != nil {
				return mapDBError(err)
			}
		}
		if f, err = getPortfolio(ctx, tx, before.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "portfolio", f.ID, "update", before, f)
	})
	return f, err
}

// DeletePortfolio removes an empty portfolio or program: no programs under
// it and no projects in it (archived ones included).
func (s *Service) DeletePortfolio(ctx context.Context, a Actor, id string) error {
	if !a.Can(perm.PortfoliosManage) {
		return apperr.Forbidden("only admins and the PMO define portfolios and programs")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		f, err := getPortfolio(ctx, tx, id)
		if err != nil {
			return err
		}
		var busy bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM portfolio WHERE parent_id = $1)
			OR EXISTS (SELECT 1 FROM project WHERE portfolio_id = $1)`, f.ID).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return apperr.Conflict("portfolio_not_empty", "move its programs and projects out first")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM portfolio WHERE id = $1`, f.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "portfolio", f.ID, "delete", f, nil)
	})
}
