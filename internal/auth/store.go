package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

var (
	// ErrBadCredentials covers unknown tenant, unknown user, disabled user and
	// wrong password alike, so the response does not reveal which one it was.
	ErrBadCredentials = errors.New("auth: invalid credentials")
	// ErrUnauthenticated means the session token is missing, malformed, unknown or expired.
	ErrUnauthenticated = errors.New("auth: not authenticated")
	// ErrTenantTaken means the organization slug is already in use.
	ErrTenantTaken = apperr.Conflict("tenant_taken", "organization slug already taken")
)

// Principal is the authenticated caller attached to a request.
type Principal struct {
	TenantID  string
	UserID    string
	Role      string
	Perms     perm.Set // the role's permissions (ADR 0046)
	SessionID string   // browser session; empty for API tokens
	TokenID   string   // API token (ADR 0030); empty for sessions
	Scope     string   // token scope: read or write; empty for sessions
}

// CanWrite reports whether the caller's role (and, for an API token, its
// scope) may change data.
func (p Principal) CanWrite() bool { return p.Perms.Has(perm.DataWrite) && p.Scope != "read" }

// Can reports whether the caller's role grants k.
func (p Principal) Can(k perm.Key) bool { return p.Perms.Has(k) }

// rolePerms selects the permissions of app_user u's role.
const rolePerms = `coalesce((SELECT r.permissions FROM app_role r WHERE r.key = u.role), '{}')`

type Tenant struct {
	ID                string `json:"id"`
	Slug              string `json:"slug"`
	Name              string `json:"name"`
	BaseCurrency      string `json:"base_currency"`
	ReportingCurrency string `json:"reporting_currency"`
}

type User struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	Locale      string `json:"locale"`
	TimeZone    string `json:"time_zone"`
}

// Service implements sign-up, sign-in, session lookup and sign-out.
type Service struct {
	Pool       *pgxpool.Pool
	Params     Params        // Argon2id cost for new hashes
	SessionTTL time.Duration // absolute session lifetime

	dummyOnce sync.Once
	dummy     string
}

// NewService returns a Service with production defaults.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{Pool: pool, Params: DefaultParams, SessionTTL: 7 * 24 * time.Hour}
}

// SignupInput creates a new organization (tenant) and its first admin user.
type SignupInput struct {
	TenantSlug  string `json:"tenant_slug"`
	TenantName  string `json:"tenant_name"`
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
}

var (
	slugRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

func normEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func (in *SignupInput) validate() error {
	in.TenantSlug = strings.ToLower(strings.TrimSpace(in.TenantSlug))
	in.TenantName = strings.TrimSpace(in.TenantName)
	in.Email = normEmail(in.Email)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	switch {
	case !slugRe.MatchString(in.TenantSlug):
		return apperr.Invalid("tenant_slug", "2-63 chars: lowercase letters, digits, '-'")
	case in.TenantName == "" || len(in.TenantName) > 200:
		return apperr.Invalid("tenant_name", "required, at most 200 characters")
	case len(in.Email) > 254 || !emailRe.MatchString(in.Email):
		return apperr.Invalid("email", "not a valid e-mail address")
	case in.DisplayName == "" || len(in.DisplayName) > 200:
		return apperr.Invalid("display_name", "required, at most 200 characters")
	}
	if err := CheckPasswordPolicy(in.Password); err != nil {
		return apperr.Invalid("password", "%s", err.Error())
	}
	return nil
}

// Signup creates the tenant, its admin user and a first session in one transaction.
func (s *Service) Signup(ctx context.Context, in SignupInput, userAgent string) (string, Principal, error) {
	if err := in.validate(); err != nil {
		return "", Principal{}, err
	}
	hash, err := HashPassword(in.Password, s.Params)
	if err != nil {
		return "", Principal{}, err
	}
	tenantID, err := newUUID()
	if err != nil {
		return "", Principal{}, err
	}
	var token string
	p := Principal{TenantID: tenantID, Role: FounderRole, Perms: perm.Of(perm.All())}
	err = db.InTenant(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		// tenant itself is not tenant-scoped (no RLS); everything after it is.
		if _, err := tx.Exec(ctx, `INSERT INTO tenant (id, slug, name) VALUES ($1, $2, $3)`,
			tenantID, in.TenantSlug, in.TenantName); err != nil {
			if isUniqueViolation(err) {
				return ErrTenantTaken
			}
			return err
		}
		// A new organization starts with six editable roles; the founder
		// gets the one with every permission (ADR 0046).
		for _, r := range perm.Presets {
			if _, err := tx.Exec(ctx, `INSERT INTO app_role (tenant_id, key, name, permissions) VALUES ($1, $2, $3, $4)`,
				tenantID, r.Key, r.Name, r.Permissions); err != nil {
				return err
			}
		}
		// ...and the usual hakediş terms as an editable template (ADR 0048).
		if _, err := tx.Exec(ctx, `INSERT INTO billing_template (tenant_id, name, description, lines) VALUES ($1, $2, $3, $4)`,
			tenantID, "Avans / Ara %70 / Final", "Avans sözleşme başında, ara hakediş dönem ortasında, final kullanım kontrolü ve kapanışla.",
			`[{"name": "Avans", "kind": "advance", "percent": 10, "position": 0, "offset_days": 0},
			  {"name": "Ara hakediş", "kind": "progress", "percent": 70, "position": 50, "offset_days": 0},
			  {"name": "Final (kullanım kontrolü ve kapanış)", "kind": "final", "percent": 20, "position": 100, "offset_days": 0}]`); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO app_user (tenant_id, email, display_name, role, password_hash, last_login_at)
			VALUES ($1, $2, $3, $4, $5, now()) RETURNING id`,
			tenantID, in.Email, in.DisplayName, FounderRole, hash).Scan(&p.UserID); err != nil {
			return err
		}
		token, p.SessionID, err = s.newSession(ctx, tx, tenantID, p.UserID, userAgent)
		return err
	})
	if err != nil {
		return "", Principal{}, err
	}
	return token, p, nil
}

// Login checks credentials and opens a session. tenantSlug picks the
// organization because e-mail addresses are unique per tenant only.
func (s *Service) Login(ctx context.Context, tenantSlug, email, password, userAgent string) (string, Principal, error) {
	email = normEmail(email)
	if len(password) > MaxPasswordLen {
		return "", Principal{}, ErrBadCredentials
	}
	var tenantID string
	err := s.Pool.QueryRow(ctx, `SELECT id FROM tenant WHERE slug = $1`,
		strings.ToLower(strings.TrimSpace(tenantSlug))).Scan(&tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		s.burnHash(password)
		return "", Principal{}, ErrBadCredentials
	}
	if err != nil {
		return "", Principal{}, err
	}

	var token string
	p := Principal{TenantID: tenantID}
	err = db.InTenant(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		var hash *string
		var perms []string
		// The sign-in name is the e-mail address or, when set, the username.
		err := tx.QueryRow(ctx, `
			SELECT id, role, `+rolePerms+`, password_hash FROM app_user u
			WHERE (lower(email) = $1 OR username = $1) AND status = 'active' AND kind = 'human'
			ORDER BY lower(email) = $1 DESC LIMIT 1`, email).Scan(&p.UserID, &p.Role, &perms, &hash)
		p.Perms = perm.Of(perms)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && hash == nil) {
			s.burnHash(password)
			return ErrBadCredentials
		}
		if err != nil {
			return err
		}
		rehash, err := VerifyPassword(password, *hash, s.Params)
		if err != nil {
			return ErrBadCredentials
		}
		if rehash {
			if h, err := HashPassword(password, s.Params); err == nil {
				if _, err := tx.Exec(ctx, `UPDATE app_user SET password_hash = $1 WHERE id = $2`, h, p.UserID); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE app_user SET last_login_at = now() WHERE id = $1`, p.UserID); err != nil {
			return err
		}
		token, p.SessionID, err = s.newSession(ctx, tx, tenantID, p.UserID, userAgent)
		return err
	})
	if err != nil {
		return "", Principal{}, err
	}
	return token, p, nil
}

// Authenticate resolves a session token to its principal.
func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	if IsAPIToken(token) {
		return s.authenticateToken(ctx, token)
	}
	tenantID, secret, ok := parseToken(token)
	if !ok {
		return Principal{}, ErrUnauthenticated
	}
	sum := sha256.Sum256(secret)
	p := Principal{TenantID: tenantID}
	err := db.InTenant(ctx, s.Pool, tenantID, func(tx pgx.Tx) error {
		var lastSeen time.Time
		var perms []string
		err := tx.QueryRow(ctx, `
			SELECT s.id, s.user_id, u.role, `+rolePerms+`, s.last_seen_at
			FROM user_session s JOIN app_user u ON u.id = s.user_id
			WHERE s.token_hash = $1 AND s.expires_at > now() AND u.status = 'active'`,
			sum[:]).Scan(&p.SessionID, &p.UserID, &p.Role, &perms, &lastSeen)
		p.Perms = perm.Of(perms)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnauthenticated
		}
		if err != nil {
			return err
		}
		// Record activity, but write at most every few minutes per session.
		if time.Since(lastSeen) > 5*time.Minute {
			_, err = tx.Exec(ctx, `UPDATE user_session SET last_seen_at = now() WHERE id = $1`, p.SessionID)
		}
		return err
	})
	if err != nil {
		return Principal{}, err
	}
	return p, nil
}

// Logout deletes the caller's session.
func (s *Service) Logout(ctx context.Context, p Principal) error {
	return db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM user_session WHERE id = $1`, p.SessionID)
		return err
	})
}

// MeUser is the caller as the web client needs it: the user plus what
// their role allows (ADR 0046) and personal settings.
type MeUser struct {
	User
	RoleName           string   `json:"role_name"`
	Permissions        []string `json:"permissions"`
	Username           *string  `json:"username"`
	Theme              string   `json:"theme"`
	MustChangePassword bool     `json:"must_change_password"`
}

// Me returns the caller's user and tenant.
func (s *Service) Me(ctx context.Context, p Principal) (MeUser, Tenant, error) {
	var u MeUser
	var t Tenant
	err := db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT u.id, u.email, u.display_name, u.role, coalesce(r.name, u.role), coalesce(r.permissions, '{}'),
			       u.username, u.theme, u.must_change_password, u.locale, u.time_zone,
			       t.id, t.slug, t.name, t.base_currency, t.reporting_currency
			FROM app_user u JOIN tenant t ON t.id = u.tenant_id
			LEFT JOIN app_role r ON r.key = u.role
			WHERE u.id = $1`, p.UserID).Scan(
			&u.ID, &u.Email, &u.DisplayName, &u.Role, &u.RoleName, &u.Permissions,
			&u.Username, &u.Theme, &u.MustChangePassword, &u.Locale, &u.TimeZone,
			&t.ID, &t.Slug, &t.Name, &t.BaseCurrency, &t.ReportingCurrency)
	})
	if p.Scope == "read" {
		// A read-only token never writes, whatever its user's role.
		u.Permissions = slices.DeleteFunc(u.Permissions, func(k string) bool { return k == perm.DataWrite })
	}
	return u, t, err
}

// Themes are the colour themes of the web client.
var Themes = map[string]bool{"light": true, "dark": true, "ocean": true, "forest": true, "sunset": true}

// SetTheme changes the caller's colour theme.
func (s *Service) SetTheme(ctx context.Context, p Principal, theme string) error {
	if !Themes[theme] {
		return apperr.Invalid("theme", "must be light, dark, ocean, forest or sunset")
	}
	return db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app_user SET theme = $2 WHERE id = $1`, p.UserID, theme)
		return err
	})
}

// Locales are the languages of the web client and of e-mails.
var Locales = map[string]bool{"tr": true, "en": true}

// SetLocale changes the caller's language (web client and e-mails).
func (s *Service) SetLocale(ctx context.Context, p Principal, locale string) error {
	if !Locales[locale] {
		return apperr.Invalid("locale", "must be tr or en")
	}
	return db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app_user SET locale = $2 WHERE id = $1`, p.UserID, locale)
		return err
	})
}

// SetDisplayName changes the caller's own name (Settings > Profile).
// Service accounts are renamed by their owner's admin, not this way.
func (s *Service) SetDisplayName(ctx context.Context, p Principal, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return apperr.Invalid("display_name", "required, at most 200 characters")
	}
	return db.InTenant(ctx, s.Pool, p.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app_user SET display_name = $2 WHERE id = $1 AND kind = 'human'`, p.UserID, name)
		return err
	})
}

func (s *Service) newSession(ctx context.Context, tx pgx.Tx, tenantID, userID, userAgent string) (token, id string, err error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(secret)
	if len(userAgent) > 512 {
		userAgent = userAgent[:512]
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO user_session (tenant_id, user_id, token_hash, expires_at, user_agent)
		VALUES ($1, $2, $3, now() + $4::interval, nullif($5, '')) RETURNING id`,
		tenantID, userID, sum[:], fmt.Sprintf("%d seconds", int64(s.SessionTTL.Seconds())), userAgent).Scan(&id)
	if err != nil {
		return "", "", err
	}
	return tenantID + "." + base64.RawURLEncoding.EncodeToString(secret), id, nil
}

// burnHash spends about as long as a real verification, so a response for an
// unknown tenant or user takes as long as one for a wrong password.
func (s *Service) burnHash(pw string) {
	s.dummyOnce.Do(func() { s.dummy, _ = HashPassword("not-a-real-password", s.Params) })
	_, _ = VerifyPassword(pw, s.dummy, s.Params)
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsUUID reports whether s is a canonical lowercase UUID.
func IsUUID(s string) bool { return uuidRe.MatchString(s) }

func parseToken(tok string) (tenantID string, secret []byte, ok bool) {
	tenantID, enc, found := strings.Cut(tok, ".")
	if !found || !IsUUID(tenantID) {
		return "", nil, false
	}
	secret, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || len(secret) != 32 {
		return "", nil, false
	}
	return tenantID, secret, true
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
