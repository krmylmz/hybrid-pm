package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// API tokens and service accounts (FR-1002, ADR 0030). A token acts as its
// user (a person or a service account) with that user's roles, narrowed by
// its scope: "read" allows GET only, "write" everything the user may do.
// Format: hpmt_<tenant_id>.<secret>; only sha256(secret) is stored.

const (
	tokenPrefix      = "hpmt_"
	defaultTokenDays = 90
	maxTokenDays     = 365
)

// IsAPIToken reports whether a bearer value is an API token (not a session).
func IsAPIToken(tok string) bool { return strings.HasPrefix(tok, tokenPrefix) }

// APIToken is a token as listed; the secret is shown once, at creation.
type APIToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scope      string     `json:"scope"`
	Prefix     string     `json:"prefix"`
	UserID     string     `json:"user_id"`
	User       string     `json:"user"` // display name
	UserKind   string     `json:"user_kind"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

// TokenInput creates a token. UserID names a service account (admins
// only); empty = a personal token for the caller.
type TokenInput struct {
	Name          string `json:"name"`
	Scope         string `json:"scope"`
	ExpiresInDays int    `json:"expires_in_days"`
	UserID        string `json:"user_id"`
}

// ServiceAccountInput creates an API-only user.
type ServiceAccountInput struct {
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

var errTokenSession = apperr.Forbidden("API tokens are managed from a signed-in session, not with a token")

const tokenCols = `t.id, t.name, t.scope, t.prefix, t.user_id, u.display_name, u.kind, t.created_at, t.expires_at, t.last_used_at, t.revoked_at`
const tokenFrom = ` FROM api_token t JOIN app_user u ON u.id = t.user_id`

func scanToken(row pgx.Row) (APIToken, error) {
	var t APIToken
	err := row.Scan(&t.ID, &t.Name, &t.Scope, &t.Prefix, &t.UserID, &t.User, &t.UserKind, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt)
	return t, err
}

// CreateToken issues a token and returns it with its secret (shown once).
func (s *Service) CreateToken(ctx context.Context, p Principal, in TokenInput) (APIToken, string, error) {
	if p.TokenID != "" {
		return APIToken{}, "", errTokenSession
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Scope == "" {
		in.Scope = "read"
	}
	if in.ExpiresInDays == 0 {
		in.ExpiresInDays = defaultTokenDays
	}
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 100:
		return APIToken{}, "", apperr.Invalid("name", "required, at most 100 characters")
	case in.Scope != "read" && in.Scope != "write":
		return APIToken{}, "", apperr.Invalid("scope", "read or write")
	case in.ExpiresInDays < 1 || in.ExpiresInDays > maxTokenDays:
		return APIToken{}, "", apperr.Invalid("expires_in_days", "between 1 and %d", maxTokenDays)
	case in.UserID != "" && !p.Can(perm.TokensAll):
		return APIToken{}, "", apperr.Forbidden("only admins create tokens for service accounts")
	case in.UserID != "" && !IsUUID(in.UserID):
		return APIToken{}, "", apperr.Invalid("user_id", "must be a service account id")
	}
	owner := p.UserID
	if in.UserID != "" {
		owner = in.UserID
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return APIToken{}, "", err
	}
	token := tokenPrefix + p.TenantID + "." + base64.RawURLEncoding.EncodeToString(secret)
	sum := sha256.Sum256(secret)
	// Prefix: enough to recognise a token in a list, useless to guess it.
	prefix := tokenPrefix + hex.EncodeToString(sum[:3])
	var t APIToken
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		if in.UserID != "" {
			var kind, status string
			err := tx.QueryRow(ctx, `SELECT kind, status FROM app_user WHERE id = $1`, owner).Scan(&kind, &status)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (kind != "service" || status != "active")) {
				return apperr.Invalid("user_id", "must be an active service account")
			}
			if err != nil {
				return err
			}
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO api_token (tenant_id, user_id, name, scope, token_hash, prefix, created_by, expires_at)
			VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $6, now() + make_interval(days => $7)) RETURNING id`,
			owner, in.Name, in.Scope, sum[:], prefix, p.UserID, in.ExpiresInDays).Scan(&id); err != nil {
			return err
		}
		var err error
		if t, err = scanToken(tx.QueryRow(ctx, `SELECT `+tokenCols+tokenFrom+` WHERE t.id = $1`, id)); err != nil {
			return err
		}
		return writeAuditChange(ctx, tx, p.UserID, "api_token", id, "create", nil, t)
	})
	if err != nil {
		return APIToken{}, "", err
	}
	return t, token, nil
}

// ListTokens returns the caller's tokens; admins see every token.
func (s *Service) ListTokens(ctx context.Context, p Principal) ([]APIToken, error) {
	out := []APIToken{}
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+tokenCols+tokenFrom+` WHERE ($1 OR t.user_id = $2)
			ORDER BY t.revoked_at IS NOT NULL, t.created_at DESC`, p.Can(perm.TokensAll), p.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			t, err := scanToken(rows)
			if err != nil {
				return err
			}
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}

// RevokeToken ends a token at once; own tokens, or any for admins.
func (s *Service) RevokeToken(ctx context.Context, p Principal, id string) error {
	if p.TokenID != "" {
		return errTokenSession
	}
	if !IsUUID(id) {
		return apperr.NotFound("token")
	}
	return db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE api_token SET revoked_at = now()
			WHERE id = $1 AND revoked_at IS NULL AND ($2 OR user_id = $3)`, id, p.Can(perm.TokensAll), p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("token")
		}
		return writeAudit(ctx, tx, p.UserID, "api_token", id, "revoke")
	})
}

// CreateServiceAccount adds an API-only user (admins only). It cannot
// sign in, is never an admin and gets no notifications.
func (s *Service) CreateServiceAccount(ctx context.Context, p Principal, in ServiceAccountInput) (UserAdmin, error) {
	if !p.Can(perm.TokensAll) || p.TokenID != "" {
		return UserAdmin{}, apperr.Forbidden("only users whose role manages all tokens, signed in, create service accounts")
	}
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	switch {
	case in.DisplayName == "" || len(in.DisplayName) > 200:
		return UserAdmin{}, apperr.Invalid("display_name", "required, at most 200 characters")
	}
	tag := make([]byte, 6)
	if _, err := rand.Read(tag); err != nil {
		return UserAdmin{}, err
	}
	var u UserAdmin
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		if in.Role == "" {
			in.Role = DefaultRole
		}
		perms, err := roleOf(ctx, tx, in.Role, "role")
		if err != nil {
			return err
		}
		if grantsAdmin(perms) {
			return apperr.Invalid("role", "a service account cannot manage users, roles or tokens")
		}
		// .invalid never resolves (RFC 2606): the address can receive no mail.
		u, err = scanUserAdmin(tx.QueryRow(ctx, `
			INSERT INTO app_user (tenant_id, email, display_name, role, status, kind)
			VALUES ($1, $2, $3, $4, 'active', 'service') RETURNING `+userAdminCols,
			p.TenantID, "svc-"+hex.EncodeToString(tag)+"@service.invalid", in.DisplayName, in.Role))
		if err != nil {
			return err
		}
		return writeAuditChange(ctx, tx, p.UserID, "app_user", u.ID, "create_service_account", nil, u)
	})
	return u, err
}

// authenticateToken resolves an API token to its principal.
func (s *Service) authenticateToken(ctx context.Context, token string) (Principal, error) {
	tenantID, secret, ok := parseToken(strings.TrimPrefix(token, tokenPrefix))
	if !ok {
		return Principal{}, ErrUnauthenticated
	}
	sum := sha256.Sum256(secret)
	p := Principal{TenantID: tenantID}
	err := db.InTenant(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		var lastUsed *time.Time
		var perms []string
		err := tx.QueryRow(ctx, `
			SELECT t.id, t.user_id, u.role, `+rolePerms+`, t.scope, t.last_used_at
			FROM api_token t JOIN app_user u ON u.id = t.user_id
			WHERE t.token_hash = $1 AND t.revoked_at IS NULL AND t.expires_at > now() AND u.status = 'active'`,
			sum[:]).Scan(&p.TokenID, &p.UserID, &p.Role, &perms, &p.Scope, &lastUsed)
		p.Perms = perm.Of(perms)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnauthenticated
		}
		if err != nil {
			return err
		}
		if lastUsed == nil || time.Since(*lastUsed) > 5*time.Minute {
			_, err = tx.Exec(ctx, `UPDATE api_token SET last_used_at = now() WHERE id = $1`, p.TokenID)
		}
		return err
	})
	if err != nil {
		return Principal{}, err
	}
	return p, nil
}
