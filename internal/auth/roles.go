package auth

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Custom roles (FR-106, FR-107, ADR 0046). A role is tenant data: a name
// and the permissions (internal/perm) it grants. Nothing is built in: an
// organization starts with six preset roles and may change or delete them.

// FounderRole is the key of the role a new organization's founder gets.
const FounderRole = "admin"

// DefaultRole is used when an invite names no role (the preset "Üye";
// 422 when the organization deleted it).
const DefaultRole = "member"

// Role is one role of the organization.
type Role struct {
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Description *string   `json:"description"`
	Permissions []string  `json:"permissions"`
	Users       int       `json:"users"` // users holding the role
	UpdatedAt   time.Time `json:"updated_at"`
}

// RoleInput creates a role. Key is optional (derived from the name).
type RoleInput struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Permissions []string `json:"permissions"`
}

// RolePatch changes a role (nil = unchanged).
type RolePatch struct {
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Permissions *[]string `json:"permissions"`
}

var (
	roleKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
	// ErrLastAdmin protects the organization from locking itself out.
	ErrLastAdmin = apperr.Conflict("last_admin", "at least one active user must keep a role that manages users and roles")
	// ErrRoleTaken means another role already has that name or key.
	ErrRoleTaken = apperr.Conflict("role_taken", "a role with this name already exists")
)

func (p Principal) requireRoles() error {
	if !p.Can(perm.RolesManage) || p.TokenID != "" {
		return apperr.Forbidden("only users whose role manages roles, signed in, can change roles")
	}
	return nil
}

const roleCols = `key, name, description, permissions, updated_at,
	(SELECT count(*) FROM app_user u WHERE u.role = app_role.key AND u.status <> 'disabled')::int`

func scanRole(row pgx.Row) (Role, error) {
	var r Role
	err := row.Scan(&r.Key, &r.Name, &r.Description, &r.Permissions, &r.UpdatedAt, &r.Users)
	return r, err
}

// ListRoles returns the organization's roles. Everyone who may see users
// or manage them (pickers, user administration) may list them.
func (s *Service) ListRoles(ctx context.Context, p Principal) ([]Role, error) {
	if !p.Can(perm.UsersView) && !p.Can(perm.UsersManage) && !p.Can(perm.RolesManage) {
		return nil, apperr.Forbidden("your role cannot see roles")
	}
	out := []Role{}
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+roleCols+` FROM app_role ORDER BY lower(name)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanRole(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

func cleanRoleName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return "", apperr.Invalid("name", "required, at most 100 characters")
	}
	return name, nil
}

func cleanDescription(d *string) (*string, error) {
	if d == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*d)
	if v == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(v) > 500 {
		return nil, apperr.Invalid("description", "at most 500 characters")
	}
	return &v, nil
}

// keyFrom derives a role key from its name: ASCII letters and digits.
func keyFrom(name string) string {
	r := strings.NewReplacer("ç", "c", "ğ", "g", "ı", "i", "ö", "o", "ş", "s", "ü", "u", "İ", "i",
		"Ç", "c", "Ğ", "g", "Ö", "o", "Ş", "s", "Ü", "u")
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(r.Replace(name)) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteRune(c)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	k := strings.Trim(b.String(), "-")
	if len(k) > 32 {
		k = strings.TrimRight(k[:32], "-")
	}
	if k == "" || k[0] < 'a' || k[0] > 'z' {
		k = "role-" + k
	}
	return strings.TrimRight(k, "-")
}

// lockRoles serializes every change that could leave nobody able to
// manage users and roles (role edits, deletes, user role/status changes).
func lockRoles(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT key FROM app_role ORDER BY key FOR UPDATE`)
	return err
}

// ensureKeeper fails unless an active person still holds every perm.Keeper permission.
func ensureKeeper(ctx context.Context, tx pgx.Tx) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_user u JOIN app_role r ON r.key = u.role
		WHERE u.status = 'active' AND u.kind = 'human' AND r.permissions @> $1`, perm.Keeper).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdmin
	}
	return nil
}

// adminOnly: permissions a service account's role may never hold.
var adminOnly = []string{perm.UsersManage, perm.RolesManage, perm.TokensAll}

func grantsAdmin(perms []string) bool {
	return slices.ContainsFunc(perms, func(k string) bool { return slices.Contains(adminOnly, k) })
}

// roleOf returns a role's permissions, or a 422 on field when it does not exist.
func roleOf(ctx context.Context, tx pgx.Tx, key, field string) ([]string, error) {
	var perms []string
	err := tx.QueryRow(ctx, `SELECT permissions FROM app_role WHERE key = $1`, key).Scan(&perms)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.Invalid(field, "no such role")
	}
	return perms, err
}

// CreateRole adds a role.
func (s *Service) CreateRole(ctx context.Context, p Principal, in RoleInput) (Role, error) {
	if err := p.requireRoles(); err != nil {
		return Role{}, err
	}
	name, err := cleanRoleName(in.Name)
	if err != nil {
		return Role{}, err
	}
	desc, err := cleanDescription(in.Description)
	if err != nil {
		return Role{}, err
	}
	perms, bad := perm.Normalize(in.Permissions)
	if bad != "" {
		return Role{}, apperr.Invalid("permissions", "unknown permission %q", bad)
	}
	key := strings.TrimSpace(in.Key)
	if key != "" && !roleKeyRe.MatchString(key) {
		return Role{}, apperr.Invalid("key", "1-40 chars: lowercase letters, digits, '-', '_'")
	}
	var out Role
	err = db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		if key == "" {
			base := keyFrom(name)
			key = base
			for i := 2; ; i++ {
				var taken bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_role WHERE key = $1)`, key).Scan(&taken); err != nil {
					return err
				}
				if !taken {
					break
				}
				key = base + "-" + strconv.Itoa(i)
			}
		}
		var err error
		out, err = scanRole(tx.QueryRow(ctx, `INSERT INTO app_role (tenant_id, key, name, description, permissions)
			VALUES ($1, $2, $3, $4, $5) RETURNING `+roleCols, p.TenantID, key, name, desc, perms))
		if isUniqueViolation(err) {
			return ErrRoleTaken
		}
		if err != nil {
			return err
		}
		return writeAuditChange(ctx, tx, p.UserID, "app_role", "", "create", nil, out)
	})
	return out, err
}

// UpdateRole renames a role or changes its permissions. The change applies
// to its users at their next request.
func (s *Service) UpdateRole(ctx context.Context, p Principal, key string, in RolePatch) (Role, error) {
	if err := p.requireRoles(); err != nil {
		return Role{}, err
	}
	var out Role
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		if err := lockRoles(ctx, tx); err != nil {
			return err
		}
		before, err := scanRole(tx.QueryRow(ctx, `SELECT `+roleCols+` FROM app_role WHERE key = $1`, key))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("role")
		}
		if err != nil {
			return err
		}
		after := before
		if in.Name != nil {
			if after.Name, err = cleanRoleName(*in.Name); err != nil {
				return err
			}
		}
		if in.Description != nil {
			if after.Description, err = cleanDescription(in.Description); err != nil {
				return err
			}
		}
		if in.Permissions != nil {
			perms, bad := perm.Normalize(*in.Permissions)
			if bad != "" {
				return apperr.Invalid("permissions", "unknown permission %q", bad)
			}
			after.Permissions = perms
			if grantsAdmin(perms) {
				var svc bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_user WHERE role = $1 AND kind = 'service')`, key).Scan(&svc); err != nil {
					return err
				}
				if svc {
					return apperr.Invalid("permissions", "service accounts hold this role: it cannot manage users, roles or tokens")
				}
			}
		}
		out, err = scanRole(tx.QueryRow(ctx, `UPDATE app_role SET name = $2, description = $3, permissions = $4, updated_at = now()
			WHERE key = $1 RETURNING `+roleCols, key, after.Name, after.Description, after.Permissions))
		if isUniqueViolation(err) {
			return ErrRoleTaken
		}
		if err != nil {
			return err
		}
		if err := ensureKeeper(ctx, tx); err != nil {
			return err
		}
		return writeAuditChange(ctx, tx, p.UserID, "app_role", "", "update", before, out)
	})
	return out, err
}

// DeleteRole removes a role. Users holding it move to moveTo; without
// moveTo a role still held by anyone is refused (409 role_in_use).
func (s *Service) DeleteRole(ctx context.Context, p Principal, key, moveTo string) error {
	if err := p.requireRoles(); err != nil {
		return err
	}
	return db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		if err := lockRoles(ctx, tx); err != nil {
			return err
		}
		before, err := scanRole(tx.QueryRow(ctx, `SELECT `+roleCols+` FROM app_role WHERE key = $1`, key))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("role")
		}
		if err != nil {
			return err
		}
		var held int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_user WHERE role = $1`, key).Scan(&held); err != nil {
			return err
		}
		if held > 0 {
			if moveTo == "" {
				return apperr.Conflict("role_in_use", strconv.Itoa(held)+" user(s) hold this role: choose a role to move them to")
			}
			if moveTo == key {
				return apperr.Invalid("move_to", "must be another role")
			}
			target, err := roleOf(ctx, tx, moveTo, "move_to")
			if err != nil {
				return err
			}
			if grantsAdmin(target) {
				var svc bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_user WHERE role = $1 AND kind = 'service')`, key).Scan(&svc); err != nil {
					return err
				}
				if svc {
					return apperr.Invalid("move_to", "service accounts hold this role: pick a role that does not manage users, roles or tokens")
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE app_user SET role = $2 WHERE role = $1`, key, moveTo); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM app_role WHERE key = $1`, key); err != nil {
			return err
		}
		if err := ensureKeeper(ctx, tx); err != nil {
			return err
		}
		return writeAuditChange(ctx, tx, p.UserID, "app_role", "", "delete", before, map[string]any{"moved_to": moveTo, "users": held})
	})
}
