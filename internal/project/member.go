package project

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Project-level roles (FR-106). A caller's access to a project combines
// their system role with their project role:
//
//   - system admin and pmo manage every project without being members;
//   - everyone else sees only the projects they are a member of: pm
//     manages the project (settings, members, archive, saving the
//     schedule), member edits work items and links, viewer reads;
//   - the manager of a portfolio or program manages the projects under it
//     like their pm (ADR 0055);
//   - a system viewer or guest stays read-only whatever the project role.
//
// A project the caller cannot read answers 404, as if it did not exist.

// Access is what a caller may do in one project.
type Access int

const (
	AccessNone   Access = iota
	AccessRead          // see the project, its items, links and schedule
	AccessWrite         // edit work items and dependencies
	AccessManage        // project settings, members, archive, save schedule
)

func (l Access) String() string {
	return [...]string{"none", "read", "write", "manage"}[l]
}

// MarshalText makes Access appear as "read", "write" or "manage" in JSON.
func (l Access) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

var projectRoles = map[string]Access{"pm": AccessManage, "member": AccessWrite, "viewer": AccessRead}

// accessFor combines the actor's role permissions with a project role
// ("" = not a member). Blocks are checked by the caller.
func accessFor(a Actor, projectRole string) Access {
	l := projectRoles[projectRole]
	if a.Can(perm.ProjectAll) {
		l = AccessManage
	}
	if !a.Can(perm.DataWrite) && l > AccessRead {
		l = AccessRead
	}
	return l
}

// projectAccess returns the actor's access to a project: none when the
// actor is blocked in it (ADR 0047), whatever their role.
func projectAccess(ctx context.Context, tx pgx.Tx, a Actor, projectID string) (Access, error) {
	var role string
	var blocked, overseen bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT role FROM project_member WHERE project_id = $1 AND user_id = $2), ''),
		app.project_blocked($1, $2), app.project_overseen($1, $2)`, projectID, nilIfEmpty(a.UserID)).Scan(&role, &blocked, &overseen)
	if err != nil {
		return AccessNone, err
	}
	if blocked {
		return AccessNone, nil
	}
	return accessFor(a, effectiveRole(role, overseen)), nil
}

// effectiveRole: the manager of a portfolio or program has the rights of a
// project manager in every project under it, member or not (ADR 0055).
func effectiveRole(role string, overseen bool) string {
	if overseen {
		return "pm"
	}
	return role
}

// require fails unless the actor has at least need on the project: 404
// when they cannot see it at all, 403 when they can only see it.
func require(ctx context.Context, tx pgx.Tx, a Actor, projectID string, need Access) (Access, error) {
	got, err := projectAccess(ctx, tx, a, projectID)
	if err != nil {
		return got, err
	}
	switch {
	case got == AccessNone:
		return got, apperr.NotFound("project")
	case got < need:
		if need == AccessManage {
			return got, apperr.Forbidden("only the project's managers can do this")
		}
		return got, apperr.Forbidden("your role in this project is read-only")
	}
	return got, nil
}

// projectFor loads a project by key and checks the actor's access to it.
func projectFor(ctx context.Context, tx pgx.Tx, a Actor, key string, need Access) (Project, error) {
	p, err := getProject(ctx, tx, key)
	if err != nil {
		return p, err
	}
	p.Access, err = require(ctx, tx, a, p.ID, need)
	return p, err
}

// requireFor checks access to the project that holds a work item or a
// dependency; what names the thing in the 404 when the project is hidden.
func requireFor(ctx context.Context, tx pgx.Tx, a Actor, projectID string, need Access, what string) error {
	_, err := require(ctx, tx, a, projectID, need)
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
		return apperr.NotFound(what)
	}
	return err
}

// Member is a user's role in a project.
type Member struct {
	UserID      string    `json:"user_id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	SystemRole  string    `json:"system_role"`
	Status      string    `json:"status"` // invited, active, disabled
	Role        string    `json:"role"`   // pm, member, viewer
	Access      Access    `json:"access"` // effective, with the system role applied
	RoleName    string    `json:"system_role_name"`
	Blocked     bool      `json:"blocked"` // blocked in this project (ADR 0047): no access
	AddedAt     time.Time `json:"added_at"`
	// The member's resource (pilot feedback): which resource carries their
	// cost rate and capacity; nil when the user has none yet.
	ResourceID   *string `json:"resource_id"`
	ResourceName *string `json:"resource_name"`
	ResourceRole *string `json:"resource_role"` // the role whose rate card applies
}

const memberCols = `u.id, u.email, u.display_name, u.role, u.status, m.role, m.added_at,
	coalesce((SELECT r.name FROM app_role r WHERE r.key = u.role), u.role),
	coalesce((SELECT r.permissions FROM app_role r WHERE r.key = u.role), '{}'), app.project_blocked(m.project_id, u.id),
	(SELECT r.id FROM resource r WHERE r.user_id = u.id), (SELECT r.display_name FROM resource r WHERE r.user_id = u.id),
	(SELECT r.role_name FROM resource r WHERE r.user_id = u.id)`

func scanMember(row pgx.Row) (Member, error) {
	var m Member
	var perms []string
	err := row.Scan(&m.UserID, &m.Email, &m.DisplayName, &m.SystemRole, &m.Status, &m.Role, &m.AddedAt,
		&m.RoleName, &perms, &m.Blocked, &m.ResourceID, &m.ResourceName, &m.ResourceRole)
	m.Access = accessFor(Actor{Perms: perm.Of(perms)}, m.Role)
	if m.Blocked {
		m.Access = AccessNone
	}
	return m, err
}

// ListMembers returns the project's members, managers first.
func (s *Service) ListMembers(ctx context.Context, a Actor, projectKey string) ([]Member, error) {
	out := []Member{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+memberCols+` FROM project_member m JOIN app_user u ON u.id = m.user_id
			WHERE m.project_id = $1
			ORDER BY array_position(ARRAY['pm','member','viewer'], m.role), lower(u.display_name), u.id`, p.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			m, err := scanMember(rows)
			if err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, err
}

// SetMember adds a user to the project or changes their project role.
// Only the project's managers (and system admin/pmo) may do this.
func (s *Service) SetMember(ctx context.Context, a Actor, projectKey, userID, role string) (Member, error) {
	if _, ok := projectRoles[role]; !ok {
		return Member{}, apperr.Invalid("role", "must be pm, member or viewer")
	}
	if !uuidRe.MatchString(userID) {
		return Member{}, apperr.NotFound("user")
	}
	var m Member
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessManage)
		if err != nil {
			return err
		}
		if err := lockMembers(ctx, tx, p.ID); err != nil {
			return err
		}
		var status string
		err = tx.QueryRow(ctx, `SELECT status FROM app_user WHERE id = $1`, userID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("user")
		}
		if err != nil {
			return err
		}
		if status == "disabled" {
			return apperr.Invalid("user_id", "the user is disabled")
		}
		before, err := getMember(ctx, tx, p.ID, userID)
		existed := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if existed && before.Role == role {
			m = before
			return nil
		}
		if existed && before.Access == AccessManage && before.Status == "active" {
			if err := keepOneManager(ctx, tx, p.ID, userID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO project_member (tenant_id, project_id, user_id, role, added_by)
			VALUES (app.current_tenant(), $1, $2, $3, $4)
			ON CONFLICT (project_id, user_id) DO UPDATE SET role = EXCLUDED.role`,
			p.ID, userID, role, nilIfEmpty(a.UserID)); err != nil {
			return err
		}
		if m, err = getMember(ctx, tx, p.ID, userID); err != nil {
			return err
		}
		if existed {
			return audit(ctx, tx, a, "project_member", p.ID, "update", before, m)
		}
		return audit(ctx, tx, a, "project_member", p.ID, "create", nil, m)
	})
	return m, err
}

// RemoveMember takes a user out of the project. The last project manager
// cannot be removed; a manager may remove themselves if another remains.
func (s *Service) RemoveMember(ctx context.Context, a Actor, projectKey, userID string) error {
	if !uuidRe.MatchString(userID) {
		return apperr.NotFound("member")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessManage)
		if err != nil {
			return err
		}
		if err := lockMembers(ctx, tx, p.ID); err != nil {
			return err
		}
		before, err := getMember(ctx, tx, p.ID, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("member")
		}
		if err != nil {
			return err
		}
		if before.Access == AccessManage && before.Status == "active" {
			if err := keepOneManager(ctx, tx, p.ID, userID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM project_member WHERE project_id = $1 AND user_id = $2`,
			p.ID, userID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "project_member", p.ID, "delete", before, nil)
	})
}

func getMember(ctx context.Context, tx pgx.Tx, projectID, userID string) (Member, error) {
	return scanMember(tx.QueryRow(ctx, `SELECT `+memberCols+` FROM project_member m JOIN app_user u ON u.id = m.user_id
		WHERE m.project_id = $1 AND m.user_id = $2`, projectID, userID))
}

// lockMembers serialises membership changes of one project, so two
// concurrent demotions cannot both pass the last-manager check.
func lockMembers(ctx context.Context, tx pgx.Tx, projectID string) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM project WHERE id = $1 FOR UPDATE`, projectID)
	return err
}

// keepOneManager fails unless the project keeps a manager besides userID
// who is active and can write (a system viewer or guest cannot manage).
func keepOneManager(ctx context.Context, tx pgx.Tx, projectID, userID string) error {
	var others int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM project_member m JOIN app_user u ON u.id = m.user_id
		WHERE m.project_id = $1 AND m.role = 'pm' AND m.user_id <> $2
		  AND u.status = 'active' AND app.role_has(u.role, 'data.write') AND NOT app.project_blocked($1, u.id)`,
		projectID, userID).Scan(&others); err != nil {
		return err
	}
	if others == 0 {
		return apperr.Conflict("last_project_manager", "the project needs at least one active manager; add another first")
	}
	return nil
}

// addManager makes userID a project manager (on create and owner change).
func addManager(ctx context.Context, tx pgx.Tx, a Actor, projectID, userID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO project_member (tenant_id, project_id, user_id, role, added_by)
		VALUES (app.current_tenant(), $1, $2, 'pm', $3)
		ON CONFLICT (project_id, user_id) DO UPDATE SET role = 'pm'`,
		projectID, userID, nilIfEmpty(a.UserID))
	return err
}
