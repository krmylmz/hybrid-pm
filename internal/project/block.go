package project

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Project blocks (ADR 0047): a user blocked in a project loses all access
// to it, whatever their role or membership, until unblocked. Membership
// is kept, so unblocking restores what they had. The project's managers
// block and unblock; a user whose role sees every project can only be
// blocked by someone whose role manages users.

// ProjectBlock is one blocked user of a project.
type ProjectBlock struct {
	UserID      string    `json:"user_id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
	Reason      *string   `json:"reason"`
	BlockedBy   *string   `json:"blocked_by"` // display name
	CreatedAt   time.Time `json:"created_at"`
}

// BlockInput is the reason for a block (optional).
type BlockInput struct {
	Reason *string `json:"reason"`
}

const blockCols = `b.user_id, u.display_name, u.email, b.reason, c.display_name, b.created_at`
const blockFrom = ` FROM project_block b JOIN app_user u ON u.id = b.user_id LEFT JOIN app_user c ON c.id = b.created_by`

func scanBlock(row pgx.Row) (ProjectBlock, error) {
	var b ProjectBlock
	err := row.Scan(&b.UserID, &b.DisplayName, &b.Email, &b.Reason, &b.BlockedBy, &b.CreatedAt)
	return b, err
}

// ListProjectBlocks returns the users blocked in a project (managers).
func (s *Service) ListProjectBlocks(ctx context.Context, a Actor, key string) ([]ProjectBlock, error) {
	out := []ProjectBlock{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessManage)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+blockCols+blockFrom+` WHERE b.project_id = $1 ORDER BY lower(u.display_name)`, p.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			b, err := scanBlock(rows)
			if err != nil {
				return err
			}
			out = append(out, b)
		}
		return rows.Err()
	})
	return out, err
}

// BlockUser blocks a user in a project (or changes the reason).
func (s *Service) BlockUser(ctx context.Context, a Actor, key, userID string, in BlockInput) (ProjectBlock, error) {
	var out ProjectBlock
	if !uuidRe.MatchString(userID) {
		return out, apperr.NotFound("user")
	}
	if userID == a.UserID {
		return out, apperr.Invalid("user_id", "you cannot block yourself")
	}
	var reason *string
	if in.Reason != nil {
		if r := strings.TrimSpace(*in.Reason); r != "" {
			if utf8.RuneCountInString(r) > 500 {
				return out, apperr.Invalid("reason", "at most 500 characters")
			}
			reason = &r
		}
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessManage)
		if err != nil {
			return err
		}
		if err := lockMembers(ctx, tx, p.ID); err != nil {
			return err
		}
		var role string
		err = tx.QueryRow(ctx, `SELECT role FROM app_user WHERE id = $1`, userID).Scan(&role)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("user")
		}
		if err != nil {
			return err
		}
		var wide bool
		if err := tx.QueryRow(ctx, `SELECT app.role_has($1, 'project.all')`, role).Scan(&wide); err != nil {
			return err
		}
		if wide && !a.Can(perm.UsersManage) {
			return apperr.Forbidden("this user's role sees every project: only a user administrator can block them")
		}
		// Its program or portfolio manager may be the project's approver.
		var overseen bool
		if err := tx.QueryRow(ctx, `SELECT app.project_overseen($1, $2)`, p.ID, userID).Scan(&overseen); err != nil {
			return err
		}
		if overseen && !a.Can(perm.PortfoliosManage) {
			return apperr.Forbidden("this user manages the project's portfolio or program: only those who define portfolios can block them")
		}
		// A blocked project manager no longer manages: keep another one.
		var pm bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM project_member WHERE project_id = $1 AND user_id = $2 AND role = 'pm')`,
			p.ID, userID).Scan(&pm); err != nil {
			return err
		}
		if pm {
			if err := keepOneManager(ctx, tx, p.ID, userID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO project_block (tenant_id, project_id, user_id, reason, created_by)
			VALUES (app.current_tenant(), $1, $2, $3, $4)
			ON CONFLICT (project_id, user_id) DO UPDATE SET reason = EXCLUDED.reason`,
			p.ID, userID, reason, nilIfEmpty(a.UserID)); err != nil {
			return err
		}
		if out, err = scanBlock(tx.QueryRow(ctx, `SELECT `+blockCols+blockFrom+` WHERE b.project_id = $1 AND b.user_id = $2`, p.ID, userID)); err != nil {
			return err
		}
		return audit(ctx, tx, a, "project_block", p.ID, "create", nil, out)
	})
	return out, err
}

// UnblockUser lifts a block; the user gets back what their role and membership give.
func (s *Service) UnblockUser(ctx context.Context, a Actor, key, userID string) error {
	if !uuidRe.MatchString(userID) {
		return apperr.NotFound("block")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessManage)
		if err != nil {
			return err
		}
		before, err := scanBlock(tx.QueryRow(ctx, `SELECT `+blockCols+blockFrom+` WHERE b.project_id = $1 AND b.user_id = $2`, p.ID, userID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("block")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM project_block WHERE project_id = $1 AND user_id = $2`, p.ID, userID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "project_block", p.ID, "delete", before, nil)
	})
}
