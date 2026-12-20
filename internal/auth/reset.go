package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Token purposes in user_token.
const (
	PurposePasswordReset = "password_reset"
	PurposeInvite        = "invite"
)

// PasswordResetTTL is how long a reset link works.
const PasswordResetTTL = time.Hour

// ErrInvalidToken covers unknown, used and expired links alike.
var ErrInvalidToken = apperr.Invalid("token", "link is invalid or has expired")

// Recipient is who an e-mailed link goes to.
type Recipient struct {
	Email       string
	DisplayName string
	Locale      string
}

// RequestPasswordReset creates a reset token for an active user. When the
// organization or user does not exist it returns ok=false and no error, so
// callers answer the same either way and do not reveal who has an account.
// A new request replaces older unused reset links of that user.
func (s *Service) RequestPasswordReset(ctx context.Context, tenantSlug, email string) (token string, to Recipient, ok bool, err error) {
	email = normEmail(email)
	var tenantID string
	err = s.Pool.QueryRow(ctx, `SELECT id FROM tenant WHERE slug = $1`,
		strings.ToLower(strings.TrimSpace(tenantSlug))).Scan(&tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Recipient{}, false, nil
	}
	if err != nil {
		return "", Recipient{}, false, err
	}
	err = db.InTenant(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `
			SELECT id, email, display_name, locale FROM app_user
			WHERE lower(email) = $1 AND status = 'active' AND kind = 'human'`, email).
			Scan(&userID, &to.Email, &to.DisplayName, &to.Locale)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM user_token WHERE user_id = $1 AND purpose = $2 AND used_at IS NULL`,
			userID, PurposePasswordReset); err != nil {
			return err
		}
		token, err = newUserToken(ctx, tx, tenantID, userID, "", PurposePasswordReset, PasswordResetTTL)
		if err != nil {
			return err
		}
		ok = true
		return writeAudit(ctx, tx, "", "app_user", userID, "password_reset_requested")
	})
	if err != nil || !ok {
		return "", Recipient{}, false, err
	}
	return token, to, true, nil
}

// ResetPassword sets a new password with a reset token. The token is used
// up, and every session of the user is ended (sign out everywhere).
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) error {
	if err := CheckPasswordPolicy(newPassword); err != nil {
		return apperr.Invalid("password", "%s", err.Error())
	}
	tenantID, secret, ok := parseToken(token)
	if !ok {
		return ErrInvalidToken
	}
	hash, err := HashPassword(newPassword, s.Params)
	if err != nil {
		return err
	}
	return db.InTenant(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		userID, err := useToken(ctx, tx, secret, PurposePasswordReset, "u.status = 'active'")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE app_user SET password_hash = $1, must_change_password = false WHERE id = $2`, hash, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_session WHERE user_id = $1`, userID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, userID, "app_user", userID, "password_reset")
	})
}

// ChangePassword changes the caller's password after checking the current
// one. The caller's other sessions are ended; the current one stays.
func (s *Service) ChangePassword(ctx context.Context, p Principal, current, newPassword string) error {
	if p.TokenID != "" {
		return apperr.Forbidden("the password cannot be changed with an API token")
	}
	if err := CheckPasswordPolicy(newPassword); err != nil {
		return apperr.Invalid("new_password", "%s", err.Error())
	}
	if len(current) > MaxPasswordLen {
		return ErrBadCredentials
	}
	return db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		var old *string
		if err := tx.QueryRow(ctx, `SELECT password_hash FROM app_user WHERE id = $1 FOR UPDATE`, p.UserID).Scan(&old); err != nil {
			return err
		}
		if old == nil {
			s.burnHash(current)
			return ErrBadCredentials
		}
		if _, err := VerifyPassword(current, *old, s.Params); err != nil {
			return ErrBadCredentials
		}
		hash, err := HashPassword(newPassword, s.Params)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE app_user SET password_hash = $1, must_change_password = false WHERE id = $2`, hash, p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_session WHERE user_id = $1 AND id <> $2`, p.UserID, p.SessionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_token WHERE user_id = $1 AND purpose = $2 AND used_at IS NULL`,
			p.UserID, PurposePasswordReset); err != nil {
			return err
		}
		return writeAudit(ctx, tx, p.UserID, "app_user", p.UserID, "password_change")
	})
}

// newUserToken stores sha256(secret) and returns "<tenant_id>.<secret>".
func newUserToken(ctx context.Context, tx pgx.Tx, tenantID, userID, createdBy, purpose string, ttl time.Duration) (string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	sum := sha256.Sum256(secret)
	var by any
	if createdBy != "" {
		by = createdBy
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO user_token (tenant_id, user_id, purpose, token_hash, created_by, expires_at)
		VALUES ($1, $2, $3, $4, $5, now() + make_interval(secs => $6))`,
		tenantID, userID, purpose, sum[:], by, ttl.Seconds()); err != nil {
		return "", err
	}
	return tenantID + "." + base64.RawURLEncoding.EncodeToString(secret), nil
}

// useToken marks a live token of the given purpose as used and returns its
// user. userCond is an extra SQL condition on the joined app_user u.
// Concurrent uses of one token serialize on the row lock; the loser sees
// used_at set and gets ErrInvalidToken.
func useToken(ctx context.Context, tx pgx.Tx, secret []byte, purpose, userCond string) (string, error) {
	sum := sha256.Sum256(secret)
	var tokenID, userID string
	err := tx.QueryRow(ctx, `
		SELECT t.id, t.user_id FROM user_token t JOIN app_user u ON u.id = t.user_id
		WHERE t.token_hash = $1 AND t.purpose = $2 AND t.used_at IS NULL AND t.expires_at > now()
		  AND `+userCond+`
		FOR UPDATE OF t`, sum[:], purpose).Scan(&tokenID, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrInvalidToken
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE user_token SET used_at = now() WHERE id = $1`, tokenID); err != nil {
		return "", err
	}
	// Other unused links of the same kind die with it.
	_, err = tx.Exec(ctx, `DELETE FROM user_token WHERE user_id = $1 AND purpose = $2 AND used_at IS NULL`, userID, purpose)
	return userID, err
}

// writeAudit appends a security event to audit_log (no secrets in it).
func writeAudit(ctx context.Context, tx pgx.Tx, actorID, entity, entityID, action string) error {
	return writeAuditChange(ctx, tx, actorID, entity, entityID, action, nil, nil)
}

// writeAuditChange appends an event with before/after snapshots (nil = none).
func writeAuditChange(ctx context.Context, tx pgx.Tx, actorID, entity, entityID, action string, before, after any) error {
	var actor, eid any
	if actorID != "" {
		actor = actorID
	}
	if entityID != "" {
		eid = entityID
	}
	enc := func(v any) ([]byte, error) {
		if v == nil {
			return nil, nil
		}
		return json.Marshal(v)
	}
	b, err := enc(before)
	if err != nil {
		return err
	}
	a, err := enc(after)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (tenant_id, actor_id, entity, entity_id, action, before, after)
		VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $6)`, actor, entity, eid, action, b, a)
	return err
}

func sha256Sum(b []byte) [32]byte { return sha256.Sum256(b) }
