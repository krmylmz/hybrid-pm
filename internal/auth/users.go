package auth

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// InviteTTL is how long an invitation link works.
const InviteTTL = 7 * 24 * time.Hour

// IsAdmin reports whether the caller may manage users (FR-105, ADR 0046).
func (p Principal) IsAdmin() bool { return p.Can(perm.UsersManage) }

// UserAdmin is a user as seen in user administration.
type UserAdmin struct {
	User
	RoleName           string     `json:"role_name"`
	Username           *string    `json:"username"`
	Status             string     `json:"status"`
	BlockedReason      *string    `json:"blocked_reason"`
	MustChangePassword bool       `json:"must_change_password"`
	CanWrite           bool       `json:"can_write"` // the role may change data
	Kind               string     `json:"kind"`      // human or service (API-only account, ADR 0030)
	CreatedAt          time.Time  `json:"created_at"`
	LastLoginAt        *time.Time `json:"last_login_at"`
}

const userAdminCols = `id, email, display_name, role,
	coalesce((SELECT r.name FROM app_role r WHERE r.key = app_user.role), role),
	coalesce((SELECT 'data.write' = ANY (r.permissions) FROM app_role r WHERE r.key = app_user.role), false),
	username, locale, time_zone, status, blocked_reason, must_change_password, kind, created_at, last_login_at`

func scanUserAdmin(row pgx.Row) (UserAdmin, error) {
	var u UserAdmin
	err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Role, &u.RoleName, &u.CanWrite, &u.Username, &u.Locale, &u.TimeZone,
		&u.Status, &u.BlockedReason, &u.MustChangePassword, &u.Kind, &u.CreatedAt, &u.LastLoginAt)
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
	switch {
	case len(in.Email) > 254 || !emailRe.MatchString(in.Email):
		return UserAdmin{}, "", apperr.Invalid("email", "not a valid e-mail address")
	case in.DisplayName == "" || len(in.DisplayName) > 200:
		return UserAdmin{}, "", apperr.Invalid("display_name", "required, at most 200 characters")
	}
	var u UserAdmin
	var token string
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		if in.Role == "" {
			in.Role = DefaultRole // the preset, if the organization kept it
		}
		if _, err := roleOf(ctx, tx, in.Role, "role"); err != nil {
			return err
		}
		var err error
		u, err = scanUserAdmin(tx.QueryRow(ctx, `
			INSERT INTO app_user (tenant_id, email, display_name, role, status, locale)
			VALUES ($1, $2, $3, $4, 'invited',
				coalesce((SELECT locale FROM app_user WHERE id = $5), 'tr')) RETURNING `+userAdminCols,
			p.TenantID, in.Email, in.DisplayName, in.Role, p.UserID)) // starts in the inviter's language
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
		var perms []string
		if err := tx.QueryRow(ctx, `
			UPDATE app_user u SET password_hash = $1, status = 'active', last_login_at = now(),
			       display_name = coalesce(nullif($2, ''), display_name), must_change_password = false
			WHERE id = $3 RETURNING role, `+rolePerms, hash, displayName, userID).Scan(&p.Role, &perms); err != nil {
			return err
		}
		p.Perms = perm.Of(perms)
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
	// Status: "active" or "disabled" (blocked). Blocking ends the user's
	// sessions and cancels a pending invitation; unblocking someone who
	// never set a password puts them back to invited.
	Status *string `json:"status"`
	// BlockedReason is kept while the user is blocked ("" clears it).
	BlockedReason *string `json:"blocked_reason"`
	// Username is an optional sign-in name besides the e-mail ("" clears it).
	Username *string `json:"username"`
}

var usernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,39}$`)

// ErrUsernameTaken means another user of the tenant has that username.
var ErrUsernameTaken = apperr.Conflict("username_taken", "another user already has this username")

// cleanUsername lowercases a username; "" means none.
func cleanUsername(v string) (*string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return nil, nil
	}
	if !usernameRe.MatchString(v) || strings.Contains(v, "@") {
		return nil, apperr.Invalid("username", "3-40 chars: lowercase letters, digits, '.', '_', '-'")
	}
	return &v, nil
}

// UpdateUser changes another user's name, role, username or status (users.manage).
func (s *Service) UpdateUser(ctx context.Context, p Principal, userID string, in UserPatch) (UserAdmin, error) {
	if !p.IsAdmin() {
		return UserAdmin{}, apperr.Forbidden("only users whose role manages users can change users")
	}
	if !IsUUID(userID) {
		return UserAdmin{}, apperr.NotFound("user")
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
	var reason *string
	if in.BlockedReason != nil {
		var err error
		if reason, err = cleanDescription(in.BlockedReason); err != nil {
			return UserAdmin{}, apperr.Invalid("blocked_reason", "at most 500 characters")
		}
	}
	var username *string
	if in.Username != nil {
		var err error
		if username, err = cleanUsername(*in.Username); err != nil {
			return UserAdmin{}, err
		}
	}
	var u UserAdmin
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		// Serialize with role changes so two concurrent demotions cannot both pass the check.
		if err := lockRoles(ctx, tx); err != nil {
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
		if in.Username != nil {
			if before.Kind == "service" && username != nil {
				return apperr.Invalid("username", "a service account does not sign in")
			}
			after.Username = username
		}
		if in.Role != nil && *in.Role != before.Role {
			perms, err := roleOf(ctx, tx, *in.Role, "role")
			if err != nil {
				return err
			}
			if before.Kind == "service" && grantsAdmin(perms) {
				return apperr.Invalid("role", "a service account cannot manage users, roles or tokens")
			}
			after.Role = *in.Role
		}
		if in.Status != nil {
			switch {
			case *in.Status == "active" && before.Status == "invited":
				return apperr.Invalid("status", "an invited user becomes active by accepting the invitation or getting a password")
			case *in.Status == "active" && before.Status == "disabled":
				// Someone blocked before accepting goes back to invited
				// (needs a new invitation or a password), since they have none.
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
		if in.BlockedReason != nil {
			after.BlockedReason = reason
		}
		if after.Status != "disabled" {
			after.BlockedReason = nil
		}
		u, err = scanUserAdmin(tx.QueryRow(ctx, `
			UPDATE app_user SET display_name = $2, role = $3, status = $4, blocked_reason = $5, username = $6 WHERE id = $1
			RETURNING `+userAdminCols, userID, after.DisplayName, after.Role, after.Status, after.BlockedReason, after.Username))
		if isUniqueViolation(err) {
			return ErrUsernameTaken
		}
		if err != nil {
			return err
		}
		if err := ensureKeeper(ctx, tx); err != nil {
			return err
		}
		if after.Status == "disabled" && before.Status != "disabled" {
			if err := endAccess(ctx, tx, userID); err != nil {
				return err
			}
		}
		return writeAuditChange(ctx, tx, p.UserID, "app_user", userID, "update", auditView(before), auditView(u))
	})
	return u, err
}

// endAccess signs a user out everywhere and voids their pending links.
func endAccess(ctx context.Context, tx pgx.Tx, userID string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM user_session WHERE user_id = $1`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM user_token WHERE user_id = $1 AND used_at IS NULL`, userID)
	return err
}

// SetPasswordInput is a password an admin chooses for someone (ADR 0047).
type SetPasswordInput struct {
	Password string `json:"password"`
	// Username, when set, also gives the user a sign-in name.
	Username *string `json:"username"`
	// MustChange asks the user to pick their own password at next sign-in (default true).
	MustChange *bool `json:"must_change"`
}

// SetUserPassword sets another user's password (users.manage, signed in):
// an invited user who never answered the e-mail becomes active with it, an
// active user's old password and sessions stop working. Blocked users stay
// blocked. Service accounts have no password.
func (s *Service) SetUserPassword(ctx context.Context, p Principal, userID string, in SetPasswordInput) (UserAdmin, error) {
	if !p.IsAdmin() || p.TokenID != "" {
		return UserAdmin{}, apperr.Forbidden("only users whose role manages users, signed in, can set passwords")
	}
	if !IsUUID(userID) {
		return UserAdmin{}, apperr.NotFound("user")
	}
	if err := CheckPasswordPolicy(in.Password); err != nil {
		return UserAdmin{}, apperr.Invalid("password", "%s", err.Error())
	}
	var username *string
	if in.Username != nil {
		var err error
		if username, err = cleanUsername(*in.Username); err != nil {
			return UserAdmin{}, err
		}
	}
	mustChange := in.MustChange == nil || *in.MustChange
	hash, err := HashPassword(in.Password, s.Params)
	if err != nil {
		return UserAdmin{}, err
	}
	var u UserAdmin
	err = db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		before, err := scanUserAdmin(tx.QueryRow(ctx, `SELECT `+userAdminCols+` FROM app_user WHERE id = $1 FOR UPDATE`, userID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("user")
		}
		if err != nil {
			return err
		}
		if before.Kind == "service" {
			return apperr.Invalid("user", "a service account has no password")
		}
		if in.Username == nil {
			username = before.Username
		}
		status := before.Status
		if status == "invited" {
			status = "active"
		}
		u, err = scanUserAdmin(tx.QueryRow(ctx, `
			UPDATE app_user SET password_hash = $2, status = $3, username = $4, must_change_password = $5 AND id <> $6
			WHERE id = $1 RETURNING `+userAdminCols, userID, hash, status, username, mustChange, p.UserID))
		if isUniqueViolation(err) {
			return ErrUsernameTaken
		}
		if err != nil {
			return err
		}
		// Old sessions and any pending invitation or reset link stop working.
		if err := endAccess(ctx, tx, userID); err != nil {
			return err
		}
		return writeAuditChange(ctx, tx, p.UserID, "app_user", userID, "set_password", auditView(before), auditView(u))
	})
	return u, err
}

// auditView is the part of a user that goes into the audit log.
func auditView(u UserAdmin) map[string]string {
	m := map[string]string{"display_name": u.DisplayName, "role": u.Role, "status": u.Status}
	if u.Username != nil {
		m["username"] = *u.Username
	}
	if u.BlockedReason != nil {
		m["blocked_reason"] = *u.BlockedReason
	}
	return m
}
