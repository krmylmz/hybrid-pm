// Package project implements projects (FR-202, FR-204, FR-206) and their work
// item tree (FR-301..FR-305). All access goes through db.InTenant, so row
// level security applies; references to other rows are also checked here
// because foreign keys do not see RLS.
package project

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Actor is who performs an operation: the tenant scope, the user (for
// audit and defaults) and the user's system role (for project access, FR-106).
type Actor struct {
	TenantID string
	UserID   string
	Role     string
	Perms    perm.Set // what the role allows (ADR 0046)
}

// Can reports whether the actor's role grants k.
func (a Actor) Can(k perm.Key) bool { return a.Perms.Has(k) }

// Service is the project and work item store.
type Service struct{ Pool *pgxpool.Pool }

type Project struct {
	ID                string     `json:"id"`
	Key               string     `json:"key"`
	Name              string     `json:"name"`
	Methodology       string     `json:"methodology"`
	Status            string     `json:"status"`
	Health            *string    `json:"health"`
	StartDate         *string    `json:"start_date"`
	FinishDate        *string    `json:"finish_date"`
	Currency          string     `json:"currency"`
	ReportingCurrency string     `json:"reporting_currency"`
	PortfolioID       *string    `json:"portfolio_id"`
	OwnerID           *string    `json:"owner_id"`
	CustomerName      *string    `json:"customer_name"`
	CalendarID        *string    `json:"calendar_id"` // nil = the tenant's default calendar
	CreatedAt         time.Time  `json:"created_at"`
	ArchivedAt        *time.Time `json:"archived_at"`
	// Access is the caller's access to the project: read, write or manage.
	Access Access `json:"access"`
	// Managers: names of the project managers (project list only).
	Managers []string `json:"managers,omitempty"`
}

type ProjectCreate struct {
	Key               string  `json:"key"`
	Name              string  `json:"name"`
	Methodology       string  `json:"methodology"`
	StartDate         *string `json:"start_date"`
	FinishDate        *string `json:"finish_date"`
	Currency          string  `json:"currency"`           // default: tenant base currency
	ReportingCurrency string  `json:"reporting_currency"` // default: tenant reporting currency
	PortfolioID       *string `json:"portfolio_id"`
	OwnerID           *string `json:"owner_id"` // default: the creator
	CustomerName      *string `json:"customer_name"`
}

// ProjectPatch changes a project. The key is fixed after creation: it is
// part of every work item key. The currencies can change (pilot feedback,
// ADR 0034): stored amounts keep their own currency (rate cards, time entry
// snapshots, budget lines, baselines) and are converted to the new project
// currency with the manual FX table when shown.
type ProjectPatch struct {
	Name         Opt[string] `json:"name"`
	Methodology  Opt[string] `json:"methodology"`
	Status       Opt[string] `json:"status"`
	Health       Opt[string] `json:"health"`
	StartDate    Opt[string] `json:"start_date"`
	FinishDate   Opt[string] `json:"finish_date"`
	PortfolioID  Opt[string] `json:"portfolio_id"`
	OwnerID      Opt[string] `json:"owner_id"`
	CustomerName Opt[string] `json:"customer_name"`
	CalendarID   Opt[string] `json:"calendar_id"`
	Currency     Opt[string] `json:"currency"`
	// ReportingCurrency is the second currency of the project's reports.
	ReportingCurrency Opt[string] `json:"reporting_currency"`
}

var (
	keyRe      = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	uuidRe     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

	methodologies = map[string]bool{"waterfall": true, "agile": true, "hybrid": true}
	statuses      = map[string]bool{"planned": true, "active": true, "on_hold": true, "closed": true}
	healths       = map[string]bool{"green": true, "amber": true, "red": true}
)

const projectCols = `id, key, name, methodology, status, health,
	to_char(start_date, 'YYYY-MM-DD'), to_char(finish_date, 'YYYY-MM-DD'),
	currency, reporting_currency, portfolio_id, owner_id, customer_name, created_at, archived_at, calendar_id`

func scanProject(row pgx.Row) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.Key, &p.Name, &p.Methodology, &p.Status, &p.Health,
		&p.StartDate, &p.FinishDate, &p.Currency, &p.ReportingCurrency,
		&p.PortfolioID, &p.OwnerID, &p.CustomerName, &p.CreatedAt, &p.ArchivedAt, &p.CalendarID)
	return p, err
}

// ListProjects returns the projects the actor can see (all of them for
// system admin and pmo, otherwise those they are a member of); archived
// ones only when asked.
func (s *Service) ListProjects(ctx context.Context, a Actor, includeArchived bool) ([]Project, error) {
	out := []Project{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+projectCols+`, coalesce(m.role, ''), app.project_overseen(project.id, $2),
				ARRAY(SELECT u.display_name FROM project_member x JOIN app_user u ON u.id = x.user_id
					WHERE x.project_id = project.id AND x.role = 'pm' ORDER BY lower(u.display_name))
			FROM project LEFT JOIN project_member m ON m.project_id = project.id AND m.user_id = $2
			WHERE ($1 OR archived_at IS NULL) AND ($3 OR m.user_id IS NOT NULL OR app.project_overseen(project.id, $2))
			  AND NOT app.project_blocked(project.id, $2)
			ORDER BY key`, includeArchived, nilIfEmpty(a.UserID), a.Can(perm.ProjectAll))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p Project
			var role string
			var overseen bool
			err := rows.Scan(&p.ID, &p.Key, &p.Name, &p.Methodology, &p.Status, &p.Health,
				&p.StartDate, &p.FinishDate, &p.Currency, &p.ReportingCurrency,
				&p.PortfolioID, &p.OwnerID, &p.CustomerName, &p.CreatedAt, &p.ArchivedAt, &p.CalendarID, &role, &overseen, &p.Managers)
			if err != nil {
				return err
			}
			if p.Access = max(accessFor(a, role), overseeAccess(overseen)); p.Access == AccessNone {
				continue // a membership row with an unknown role
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// GetProject returns one project by key.
func (s *Service) GetProject(ctx context.Context, a Actor, key string) (Project, error) {
	var p Project
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		p, err = projectFor(ctx, tx, a, key, AccessRead)
		return err
	})
	return p, err
}

func getProject(ctx context.Context, tx pgx.Tx, key string) (Project, error) {
	p, err := scanProject(tx.QueryRow(ctx, `SELECT `+projectCols+` FROM project WHERE key = $1`, strings.ToUpper(key)))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apperr.NotFound("project")
	}
	return p, err
}

func (in *ProjectCreate) validate() error {
	in.Key = strings.ToUpper(trimmed(in.Key))
	in.Name = trimmed(in.Name)
	in.Currency = strings.ToUpper(trimmed(in.Currency))
	in.ReportingCurrency = strings.ToUpper(trimmed(in.ReportingCurrency))
	if in.Methodology == "" {
		in.Methodology = "hybrid"
	}
	switch {
	case !keyRe.MatchString(in.Key):
		return apperr.Invalid("key", "2-10 characters, A-Z and 0-9, starting with a letter")
	case in.Name == "" || len(in.Name) > 200:
		return apperr.Invalid("name", "required, at most 200 characters")
	case !methodologies[in.Methodology]:
		return apperr.Invalid("methodology", "must be waterfall, agile or hybrid")
	case in.Currency != "" && !currencyRe.MatchString(in.Currency):
		return apperr.Invalid("currency", "must be an ISO 4217 code such as TRY")
	case in.ReportingCurrency != "" && !currencyRe.MatchString(in.ReportingCurrency):
		return apperr.Invalid("reporting_currency", "must be an ISO 4217 code such as USD")
	}
	if err := checkDate("start_date", in.StartDate); err != nil {
		return err
	}
	if err := checkDate("finish_date", in.FinishDate); err != nil {
		return err
	}
	if in.StartDate != nil && in.FinishDate != nil && *in.FinishDate < *in.StartDate {
		return apperr.Invalid("finish_date", "must not be before start_date")
	}
	return nil
}

// CreateProject creates a project (FR-202). System admin, pmo and pm may
// create projects; the creator and the owner become its project managers.
func (s *Service) CreateProject(ctx context.Context, a Actor, in ProjectCreate) (Project, error) {
	if !a.Can(perm.ProjectCreate) {
		return Project{}, apperr.Forbidden("only admins, PMO and project managers can create projects")
	}
	if err := in.validate(); err != nil {
		return Project{}, err
	}
	if in.OwnerID == nil {
		in.OwnerID = &a.UserID
	}
	var p Project
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if err := checkRef(ctx, tx, "portfolio_id", `SELECT 1 FROM portfolio WHERE id = $1`, in.PortfolioID); err != nil {
			return err
		}
		if err := checkRef(ctx, tx, "owner_id", `SELECT 1 FROM app_user WHERE id = $1`, in.OwnerID); err != nil {
			return err
		}
		var err error
		p, err = scanProject(tx.QueryRow(ctx, `
			INSERT INTO project (tenant_id, key, name, methodology, start_date, finish_date,
			                     currency, reporting_currency, portfolio_id, owner_id, customer_name)
			SELECT t.id, $1, $2, $3, $4::date, $5::date,
			       coalesce(nullif($6, ''), t.base_currency), coalesce(nullif($7, ''), t.reporting_currency),
			       $8, $9, nullif(trim($10), '')
			FROM tenant t WHERE t.id = app.current_tenant()
			RETURNING `+projectCols,
			in.Key, in.Name, in.Methodology, in.StartDate, in.FinishDate,
			in.Currency, in.ReportingCurrency, in.PortfolioID, in.OwnerID, in.CustomerName))
		if isUnique(err) {
			return apperr.Conflict("key_taken", "a project with this key already exists")
		}
		if err != nil {
			return mapDBError(err)
		}
		for _, u := range []string{a.UserID, *in.OwnerID} {
			if u == "" {
				continue
			}
			if err := addManager(ctx, tx, a, p.ID, u); err != nil {
				return err
			}
		}
		p.Access = AccessManage
		return audit(ctx, tx, a, "project", p.ID, "create", nil, p)
	})
	return p, err
}

// UpdateProject applies a merge patch to a project.
func (s *Service) UpdateProject(ctx context.Context, a Actor, key string, in ProjectPatch) (Project, error) {
	var u update
	if in.Name.Set {
		v := trimmed(in.Name.V)
		if !in.Name.Valid || v == "" || len(v) > 200 {
			return Project{}, apperr.Invalid("name", "required, at most 200 characters")
		}
		u.set("name", "", v)
	}
	if in.Methodology.Set {
		if !in.Methodology.Valid || !methodologies[in.Methodology.V] {
			return Project{}, apperr.Invalid("methodology", "must be waterfall, agile or hybrid")
		}
		u.set("methodology", "", in.Methodology.V)
	}
	if in.Status.Set {
		if !in.Status.Valid || !statuses[in.Status.V] {
			return Project{}, apperr.Invalid("status", "must be planned, active, on_hold or closed")
		}
		u.set("status", "", in.Status.V)
	}
	if in.Health.Set {
		if in.Health.Valid && !healths[in.Health.V] {
			return Project{}, apperr.Invalid("health", "must be green, amber, red or null")
		}
		u.set("health", "", in.Health.arg())
	}
	for _, d := range []struct {
		col string
		o   Opt[string]
	}{{"start_date", in.StartDate}, {"finish_date", in.FinishDate}} {
		if err := checkOptDate(d.col, d.o); err != nil {
			return Project{}, err
		}
		if d.o.Set {
			u.set(d.col, "::date", d.o.arg())
		}
	}
	if in.CustomerName.Set {
		u.set("customer_name", "", nullIfBlank(ptrOf(in.CustomerName)))
	}
	for _, c := range []struct {
		col string
		o   Opt[string]
	}{{"currency", in.Currency}, {"reporting_currency", in.ReportingCurrency}} {
		if !c.o.Set {
			continue
		}
		v := strings.ToUpper(trimmed(c.o.V))
		if !c.o.Valid || !currencyRe.MatchString(v) {
			return Project{}, apperr.Invalid(c.col, "must be an ISO 4217 code such as TRY")
		}
		u.set(c.col, "", v)
	}
	if in.PortfolioID.Set {
		u.set("portfolio_id", "", in.PortfolioID.arg())
	}
	if in.CalendarID.Set {
		u.set("calendar_id", "", in.CalendarID.arg())
	}
	if in.OwnerID.Set {
		u.set("owner_id", "", in.OwnerID.arg())
	}

	var p Project
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := projectFor(ctx, tx, a, key, AccessManage)
		if err != nil {
			return err
		}
		if before.ArchivedAt != nil {
			return errArchived
		}
		if err := checkRef(ctx, tx, "portfolio_id", `SELECT 1 FROM portfolio WHERE id = $1`, ptrOf(in.PortfolioID)); err != nil {
			return err
		}
		if to := ptrOf(in.PortfolioID); in.PortfolioID.Set && ((to == nil) != (before.PortfolioID == nil) || to != nil && !strings.EqualFold(*to, *before.PortfolioID)) {
			if err := checkPortfolioMove(ctx, tx, a, before.ID); err != nil {
				return err
			}
		}
		if err := checkRef(ctx, tx, "owner_id", `SELECT 1 FROM app_user WHERE id = $1`, ptrOf(in.OwnerID)); err != nil {
			return err
		}
		if err := checkRef(ctx, tx, "calendar_id", `SELECT 1 FROM calendar WHERE id = $1`, ptrOf(in.CalendarID)); err != nil {
			return err
		}
		if len(u.sets) == 0 {
			p = before
			return nil
		}
		id := u.bind(before.ID)
		p, err = scanProject(tx.QueryRow(ctx, `UPDATE project SET `+u.clause()+` WHERE id = `+id+` RETURNING `+projectCols, u.args...))
		if err != nil {
			return mapDBError(err)
		}
		// The owner is always one of the project's managers.
		if in.OwnerID.Valid {
			if err := addManager(ctx, tx, a, p.ID, in.OwnerID.V); err != nil {
				return err
			}
		}
		p.Access = before.Access
		return audit(ctx, tx, a, "project", p.ID, "update", before, p)
	})
	return p, err
}

// SetArchived archives or restores a project (FR-206). Archived projects are
// read-only and hidden from the default list.
func (s *Service) SetArchived(ctx context.Context, a Actor, key string, archived bool) (Project, error) {
	var p Project
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := projectFor(ctx, tx, a, key, AccessManage)
		if err != nil {
			return err
		}
		p, err = scanProject(tx.QueryRow(ctx, `
			UPDATE project SET archived_at = CASE WHEN $2 THEN coalesce(archived_at, now()) END
			WHERE id = $1 RETURNING `+projectCols, before.ID, archived))
		if err != nil {
			return err
		}
		p.Access = before.Access
		action := "unarchive"
		if archived {
			action = "archive"
		}
		return audit(ctx, tx, a, "project", p.ID, action, before, p)
	})
	return p, err
}

var errArchived = apperr.Conflict("project_archived", "project is archived; restore it first")

// checkRef verifies that an optional reference points at a row this tenant can see.
func checkRef(ctx context.Context, tx pgx.Tx, field, query string, id *string) error {
	if id == nil {
		return nil
	}
	if !uuidRe.MatchString(*id) {
		return apperr.Invalid(field, "must be a UUID")
	}
	var one int
	err := tx.QueryRow(ctx, query, *id).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.Invalid(field, "does not exist")
	}
	return err
}

func nullIfBlank(s *string) any {
	if s == nil || trimmed(*s) == "" {
		return nil
	}
	return trimmed(*s)
}

// audit appends to the tenant's audit log (append-only, FR-1101).
func audit(ctx context.Context, tx pgx.Tx, a Actor, entity, id, action string, before, after any) error {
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
	af, err := enc(after)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (tenant_id, actor_id, entity, entity_id, action, before, after)
		VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $6)`,
		nilIfEmpty(a.UserID), entity, nilIfEmpty(id), action, b, af)
	return err
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// mapDBError turns constraint violations that validation did not catch
// (e.g. a finish date before the stored start date) into 422s.
func mapDBError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23514": // check_violation
			if pg.ConstraintName == "work_item_constraint_date_check" {
				return apperr.Invalid("constraint_date", "required with every constraint_type except asap and alap, and not allowed with them")
			}
			return apperr.Invalid(pg.ConstraintName, "violates a rule: %s", pg.ConstraintName)
		case "HP001": // closed time period (migration 0023)
			return apperr.Conflict("period_closed", pg.Message)
		case "HP002": // billed time / costs, approved billing (migration 0025)
			return apperr.Conflict("billing_closed", pg.Message)
		case "23503": // foreign_key_violation
			return apperr.Invalid(pg.ConstraintName, "refers to a row that does not exist")
		}
	}
	return err
}
