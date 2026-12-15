package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// InviteTTL is how long an invitation link works.
const InviteTTL = 7 * 24 * time.Hour

// Roles lists the system roles (FR-106), most privileged first.
var Roles = []string{"admin", "pmo", "pm", "member", "viewer", "guest"}

func validRole(r string) bool {
	for _, x := range Roles {
		if x == r {
			return true
		}
	}
	return false
}

// IsAdmin reports whether the caller may manage users (FR-105).
func (p Principal) IsAdmin() bool { return p.Role == "admin" }

// UserAdmin is a user as seen in user administration.
type UserAdmin struct {
	User
	Status      string     `json:"status"`
	Kind        string     `json:"kind"` // human or service (API-only account, ADR 0030)
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

const userAdminCols = `id, email, display_name, role, locale, time_zone, status, kind, created_at, last_login_at`

func scanUserAdmin(row pgx.Row) (UserAdmin, error) {
	var u UserAdmin
	err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Role, &u.Locale, &u.TimeZone, &u.Status, &u.Kind, &u.CreatedAt, &u.LastLoginAt)
	return u, err
}

// ListUsers returns the tenant's users, by display name.
func (s *Service) ListUsers(ctx context.Context, p Principal) ([]UserAdmin, error) {
	out := []UserAdmin{}
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+userAdminCols+` FROM app_user ORDER BY lower(display_name), lower(email)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			u, err := scanUserAdmin(rows)
			if err != nil {
				return err
			}
			out = append(out, u)
		}
		return rows.Err()
	})
	return out, err
}

// InviteInput invites a new user to the caller's organization.
type InviteInput struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

// ErrEmailTaken means a user with that e-mail already exists in the tenant.
var ErrEmailTaken = apperr.Conflict("email_taken", "a user with this e-mail already exists")

// Invite creates an invited user (no password yet) and returns the
// invitation token to e-mail. Only admins may invite.
func (s *Service) Invite(ctx context.Context, p Principal, in InviteInput) (UserAdmin, string, error) {
	if !p.IsAdmin() {
		return UserAdmin{}, "", apperr.Forbidden("only admins can invite users")
	}
	in.Email = normEmail(in.Email)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	if in.Role == "" {
		in.Role = "member"
	}
	switch {
	case len(in.Email) > 254 || !emailRe.MatchString(in.Email):
		return UserAdmin{}, "", apperr.Invalid("email", "not a valid e-mail address")
	case in.DisplayName == "" || len(in.DisplayName) > 200:
		return UserAdmin{}, "", apperr.Invalid("display_name", "required, at most 200 characters")
	case !validRole(in.Role):
		return UserAdmin{}, "", apperr.Invalid("role", "one of %s", strings.Join(Roles, ", "))
	}
	var u UserAdmin
	var token string
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		var err error
		u, err = scanUserAdmin(tx.QueryRow(ctx, `
			INSERT INTO app_user (tenant_id, email, display_name, role, status)
			VALUES ($1, $2, $3, $4, 'invited') RETURNING `+userAdminCols,
			p.TenantID, in.Email, in.DisplayName, in.Role))
		if isUniqueViolation(err) {
			return ErrEmailTaken
		}
		if err != nil {
			return err
		}
		token, err = newUserToken(ctx, tx, p.TenantID, u.ID, p.UserID, PurposeInvite, InviteTTL)
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, p.UserID, "app_user", u.ID, "invite")
	})
	return u, token, err
}

// ResendInvite replaces the pending invitation of an invited user with a new one.
func (s *Service) ResendInvite(ctx context.Context, p Principal, userID string) (UserAdmin, string, error) {
	if !p.IsAdmin() {
		return UserAdmin{}, "", apperr.Forbidden("only admins can invite users")
	}
	if !IsUUID(userID) {
		return UserAdmin{}, "", apperr.NotFound("user")
	}
	var u UserAdmin
	var token string
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		var err error
		u, err = scanUserAdmin(tx.QueryRow(ctx, `SELECT `+userAdminCols+` FROM app_user WHERE id = $1 FOR UPDATE`, userID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("user")
		}
		if err != nil {
			return err
		}
		if u.Status != "invited" {
			return apperr.Conflict("not_invited", "user has already accepted or is disabled")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_token WHERE user_id = $1 AND purpose = $2 AND used_at IS NULL`,
			userID, PurposeInvite); err != nil {
			return err
		}
		token, err = newUserToken(ctx, tx, p.TenantID, u.ID, p.UserID, PurposeInvite, InviteTTL)
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, p.UserID, "app_user", u.ID, "invite_resend")
	})
	return u, token, err
}

// InviteInfo is what the accept page shows before the user sets a password.
type InviteInfo struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	TenantName  string `json:"tenant_name"`
	TenantSlug  string `json:"tenant_slug"`
	InvitedBy   string `json:"invited_by,omitempty"`
}

// InspectInvite returns the invitation behind a token without using it.
func (s *Service) InspectInvite(ctx context.Context, token string) (InviteInfo, error) {
	tenantID, secret, ok := parseToken(token)
	if !ok {
		return InviteInfo{}, ErrInvalidToken
	}
	sum := sha256Sum(secret)
	var info InviteInfo
	err := db.InTenant(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		var by *string
		err := tx.QueryRow(ctx, `
			SELECT u.email, u.display_name, tn.name, tn.slug, b.display_name
			FROM user_token t
			JOIN app_user u ON u.id = t.user_id
			JOIN tenant tn ON tn.id = t.tenant_id
			LEFT JOIN app_user b ON b.id = t.created_by
			WHERE t.token_hash = $1 AND t.purpose = $2 AND t.used_at IS NULL
			  AND t.expires_at > now() AND u.status = 'invited'`,
			sum[:], PurposeInvite).Scan(&info.Email, &info.DisplayName, &info.TenantName, &info.TenantSlug, &by)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidToken
		}
		if by != nil {
			info.InvitedBy = *by
		}
		return err
	})
	return info, err
}

// AcceptInvite sets the invited user's password (and optionally name),
// activates the account and opens a session.
func (s *Service) AcceptInvite(ctx context.Context, token, password, displayName, userAgent string) (string, Principal, error) {
	if err := CheckPasswordPolicy(password); err != nil {
		return "", Principal{}, apperr.Invalid("password", "%s", err.Error())
	}
	displayName = strings.TrimSpace(displayName)
	if len(displayName) > 200 {
		return "", Principal{}, apperr.Invalid("display_name", "at most 200 characters")
	}
	tenantID, secret, ok := parseToken(token)
	if !ok {
		return "", Principal{}, ErrInvalidToken
	}
	hash, err := HashPassword(password, s.Params)
	if err != nil {
		return "", Principal{}, err
	}
	var sessionToken string
	p := Principal{TenantID: tenantID}
	err = db.InTenant(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		userID, err := useToken(ctx, tx, secret, PurposeInvite, "u.status = 'invited'")
		if err != nil {
			return err
		}
		p.UserID = userID
		if err := tx.QueryRow(ctx, `
			UPDATE app_user SET password_hash = $1, status = 'active', last_login_at = now(),
			       display_name = coalesce(nullif($2, ''), display_name)
			WHERE id = $3 RETURNING role`, hash, displayName, userID).Scan(&p.Role); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, userID, "app_user", userID, "invite_accept"); err != nil {
			return err
		}
		sessionToken, p.SessionID, err = s.newSession(ctx, tx, tenantID, userID, userAgent)
		return err
	})
	if err != nil {
		return "", Principal{}, err
	}
	return sessionToken, p, nil
}

// UserPatch changes a user (merge patch: nil = unchanged).
type UserPatch struct {
	DisplayName *string `json:"display_name"`
	Role        *string `json:"role"`
	// Status: "active" or "disabled". Disabling ends the user's sessions and
	// cancels a pending invitation; re-enabling an invited user is refused.
	Status *string `json:"status"`
}

// ErrLastAdmin protects the organization from losing its last admin.
var ErrLastAdmin = apperr.Conflict("last_admin", "the organization must keep at least one active admin")

// UpdateUser changes another user's name, role or status (admins only).
func (s *Service) UpdateUser(ctx context.Context, p Principal, userID string, in UserPatch) (UserAdmin, error) {
	if !p.IsAdmin() {
		return UserAdmin{}, apperr.Forbidden("only admins can change users")
	}
	if !IsUUID(userID) {
		return UserAdmin{}, apperr.NotFound("user")
	}
	if in.Role != nil && !validRole(*in.Role) {
		return UserAdmin{}, apperr.Invalid("role", "one of %s", strings.Join(Roles, ", "))
	}
	if in.Status != nil && *in.Status != "active" && *in.Status != "disabled" {
		return UserAdmin{}, apperr.Invalid("status", "active or disabled")
	}
	if in.DisplayName != nil {
		n := strings.TrimSpace(*in.DisplayName)
		if n == "" || len(n) > 200 {
			return UserAdmin{}, apperr.Invalid("display_name", "required, at most 200 characters")
		}
		in.DisplayName = &n
	}
	var u UserAdmin
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		// Lock all admins first so two concurrent demotions cannot both pass the check.
		if _, err := tx.Exec(ctx, `SELECT id FROM app_user WHERE role = 'admin' ORDER BY id FOR UPDATE`); err != nil {
			return err
		}
		before, err := scanUserAdmin(tx.QueryRow(ctx, `SELECT `+userAdminCols+` FROM app_user WHERE id = $1 FOR UPDATE`, userID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("user")
		}
		if err != nil {
			return err
		}
		after := before
		if in.DisplayName != nil {
			after.DisplayName = *in.DisplayName
		}
		if in.Role != nil {
			after.Role = *in.Role
			if before.Kind == "service" && after.Role == "admin" {
				return apperr.Invalid("role", "a service account cannot be an admin")
			}
		}
		if in.Status != nil {
			switch {
			case *in.Status == "active" && before.Status == "invited":
				return apperr.Invalid("status", "an invited user becomes active by accepting the invitation")
			case *in.Status == "active" && before.Status == "disabled":
				// Someone disabled before accepting goes back to invited
				// (needs a new invitation), since they have no password.
				var hasPassword bool
				if err := tx.QueryRow(ctx, `SELECT password_hash IS NOT NULL FROM app_user WHERE id = $1`, userID).Scan(&hasPassword); err != nil {
					return err
				}
				after.Status = "active"
				if !hasPassword && before.Kind != "service" {
					after.Status = "invited"
				}
			default:
				after.Status = *in.Status
			}
		}
		wasAdmin := before.Role == "admin" && before.Status == "active"
		isAdmin := after.Role == "admin" && after.Status == "active"
		if wasAdmin && !isAdmin {
			var others int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_user WHERE role = 'admin' AND status = 'active' AND id <> $1`,
				userID).Scan(&others); err != nil {
				return err
			}
			if others == 0 {
				return ErrLastAdmin
			}
		}
		u, err = scanUserAdmin(tx.QueryRow(ctx, `
			UPDATE app_user SET display_name = $2, role = $3, status = $4 WHERE id = $1
			RETURNING `+userAdminCols, userID, after.DisplayName, after.Role, after.Status))
		if err != nil {
			return err
		}
		if after.Status == "disabled" && before.Status != "disabled" {
			if _, err := tx.Exec(ctx, `DELETE FROM user_session WHERE user_id = $1`, userID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM user_token WHERE user_id = $1 AND used_at IS NULL`, userID); err != nil {
				return err
			}
		}
		return writeAuditChange(ctx, tx, p.UserID, "app_user", userID, "update", auditView(before), auditView(u))
	})
	return u, err
}

// auditView is the part of a user that goes into the audit log.
func auditView(u UserAdmin) map[string]string {
	return map[string]string{"display_name": u.DisplayName, "role": u.Role, "status": u.Status}
}
