package project

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Resources and rate cards (FR-601, ADR 0013). Resources are tenant-wide:
// a person (user_id set) or a generic placeholder such as "Senior
// developer". Every signed-in user may list resources (assignment pickers
// need them); only system admin and pmo create or change them and see or
// edit rate cards, since rates are sensitive.

// Resource is a person or a generic role that work is assigned to.
type Resource struct {
	ID                 string   `json:"id"`
	UserID             *string  `json:"user_id"`
	DisplayName        string   `json:"display_name"`
	RoleName           *string  `json:"role_name"`
	Department         *string  `json:"department"`
	DailyCapacityHours float64  `json:"daily_capacity_hours"`
	Generic            bool     `json:"generic"`
	Skills             []string `json:"skills"`
	CalendarID         *string  `json:"calendar_id"` // nil = the tenant's default calendar
	// The linked user's name and e-mail (pilot feedback: which resource is
	// this person?); nil for generic resources.
	UserName  *string `json:"user_name"`
	UserEmail *string `json:"user_email"`
}

type ResourceCreate struct {
	UserID             *string  `json:"user_id"`
	DisplayName        string   `json:"display_name"`
	RoleName           *string  `json:"role_name"`
	Department         *string  `json:"department"`
	DailyCapacityHours *float64 `json:"daily_capacity_hours"`
}

type ResourcePatch struct {
	DisplayName        Opt[string]  `json:"display_name"`
	RoleName           Opt[string]  `json:"role_name"`
	Department         Opt[string]  `json:"department"`
	DailyCapacityHours Opt[float64] `json:"daily_capacity_hours"`
	CalendarID         Opt[string]  `json:"calendar_id"`
	// UserID links the resource to a user (a person) or, with null, unlinks
	// it (a generic resource). A user has at most one resource.
	UserID Opt[string] `json:"user_id"`
}

// RateCard is a cost (and optional bill) rate per hour, for one resource or
// for every resource with a role name, valid from ValidFrom to ValidTo
// (inclusive; nil = open-ended). Periods of one resource or role never overlap.
type RateCard struct {
	ID         string   `json:"id"`
	ResourceID *string  `json:"resource_id"`
	RoleName   *string  `json:"role_name"`
	CostRate   float64  `json:"cost_rate"`
	BillRate   *float64 `json:"bill_rate"`
	Currency   string   `json:"currency"`
	ValidFrom  string   `json:"valid_from"`
	ValidTo    *string  `json:"valid_to"`
}

type RateCardCreate struct {
	ResourceID *string  `json:"resource_id"`
	RoleName   *string  `json:"role_name"`
	CostRate   *float64 `json:"cost_rate"`
	BillRate   *float64 `json:"bill_rate"`
	Currency   string   `json:"currency"`
	ValidFrom  string   `json:"valid_from"`
	ValidTo    *string  `json:"valid_to"`
}

// canManageRates: roles that manage resources and see rates.
func canManageRates(a Actor) bool { return a.Can(perm.ResourcesManage) }

func requireRates(a Actor) error {
	if !canManageRates(a) {
		return apperr.Forbidden("your role cannot manage resources and rates")
	}
	return nil
}

func requireFX(a Actor) error {
	if !a.Can(perm.FXManage) {
		return apperr.Forbidden("your role cannot manage exchange rates")
	}
	return nil
}

const resourceCols = `id, user_id, display_name, role_name, department, daily_capacity_hours::float8, is_generic, skills, calendar_id,
	(SELECT u.display_name FROM app_user u WHERE u.id = resource.user_id), (SELECT u.email FROM app_user u WHERE u.id = resource.user_id)`

func scanResource(row pgx.Row) (Resource, error) {
	var r Resource
	err := row.Scan(&r.ID, &r.UserID, &r.DisplayName, &r.RoleName, &r.Department, &r.DailyCapacityHours, &r.Generic, &r.Skills, &r.CalendarID,
		&r.UserName, &r.UserEmail)
	return r, err
}

func getResource(ctx context.Context, tx pgx.Tx, id string) (Resource, error) {
	if !uuidRe.MatchString(id) {
		return Resource{}, apperr.NotFound("resource")
	}
	r, err := scanResource(tx.QueryRow(ctx, `SELECT `+resourceCols+` FROM resource WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return r, apperr.NotFound("resource")
	}
	return r, err
}

func checkCapacity(v *float64) error {
	if v != nil && (*v < 0 || *v > 24) {
		return apperr.Invalid("daily_capacity_hours", "must be between 0 and 24")
	}
	return nil
}

// ListResources returns the tenant's resources by name.
func (s *Service) ListResources(ctx context.Context, a Actor) ([]Resource, error) {
	out := []Resource{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+resourceCols+` FROM resource ORDER BY lower(display_name), id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanResource(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// CreateResource adds a person (user_id) or a generic resource.
func (s *Service) CreateResource(ctx context.Context, a Actor, in ResourceCreate) (Resource, error) {
	if err := requireRates(a); err != nil {
		return Resource{}, err
	}
	name := trimmed(in.DisplayName)
	if name == "" || len(name) > 200 {
		return Resource{}, apperr.Invalid("display_name", "required, at most 200 characters")
	}
	if err := checkCapacity(in.DailyCapacityHours); err != nil {
		return Resource{}, err
	}
	capacity := 8.0
	if in.DailyCapacityHours != nil {
		capacity = *in.DailyCapacityHours
	}
	var r Resource
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if err := checkRef(ctx, tx, "user_id", `SELECT 1 FROM app_user WHERE id = $1`, in.UserID); err != nil {
			return err
		}
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO resource (tenant_id, user_id, display_name, role_name, department, daily_capacity_hours, is_generic)
			VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $1::uuid IS NULL) RETURNING id`,
			in.UserID, name, nullIfBlank(in.RoleName), nullIfBlank(in.Department), capacity).Scan(&id)
		if isUnique(err) {
			return apperr.Conflict("resource_user_taken", "this user already has a resource")
		}
		if err != nil {
			return err
		}
		if r, err = getResource(ctx, tx, id); err != nil {
			return err
		}
		return audit(ctx, tx, a, "resource", r.ID, "create", nil, r)
	})
	return r, err
}

// UpdateResource changes a resource's name, role, department or capacity.
// A new role name changes which role rates apply from now on; costs already
// recorded on time entries keep their snapshot.
func (s *Service) UpdateResource(ctx context.Context, a Actor, id string, in ResourcePatch) (Resource, error) {
	if err := requireRates(a); err != nil {
		return Resource{}, err
	}
	var r Resource
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := getResource(ctx, tx, id)
		if err != nil {
			return err
		}
		u := &update{}
		if in.DisplayName.Set {
			n := trimmed(in.DisplayName.V)
			if !in.DisplayName.Valid || n == "" || len(n) > 200 {
				return apperr.Invalid("display_name", "required, at most 200 characters")
			}
			u.set("display_name", "", n)
		}
		if in.RoleName.Set {
			u.set("role_name", "", nullIfBlank(ptrOf(in.RoleName)))
		}
		if in.Department.Set {
			u.set("department", "", nullIfBlank(ptrOf(in.Department)))
		}
		if in.DailyCapacityHours.Set {
			if !in.DailyCapacityHours.Valid {
				return apperr.Invalid("daily_capacity_hours", "must be between 0 and 24")
			}
			if err := checkCapacity(&in.DailyCapacityHours.V); err != nil {
				return err
			}
			u.set("daily_capacity_hours", "", in.DailyCapacityHours.V)
		}
		if in.CalendarID.Set {
			if err := checkRef(ctx, tx, "calendar_id", `SELECT 1 FROM calendar WHERE id = $1`, ptrOf(in.CalendarID)); err != nil {
				return err
			}
			u.set("calendar_id", "::uuid", in.CalendarID.arg())
		}
		if in.UserID.Set {
			if err := checkRef(ctx, tx, "user_id", `SELECT 1 FROM app_user WHERE id = $1`, ptrOf(in.UserID)); err != nil {
				return err
			}
			u.set("user_id", "::uuid", in.UserID.arg())
			u.set("is_generic", "", !in.UserID.Valid)
		}
		if len(u.sets) > 0 {
			_, err := tx.Exec(ctx, `UPDATE resource SET `+u.clause()+` WHERE id = `+u.bind(before.ID), u.args...)
			if isUnique(err) {
				return apperr.Conflict("resource_user_taken", "this user already has a resource; unlink it there first")
			}
			if err != nil {
				return err
			}
		}
		if r, err = getResource(ctx, tx, before.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "resource", r.ID, "update", before, r)
	})
	return r, err
}

const rateCols = `id, resource_id, role_name, cost_rate::float8, bill_rate::float8, currency,
	to_char(lower(valid_during), 'YYYY-MM-DD'), to_char(upper(valid_during) - 1, 'YYYY-MM-DD')`

func scanRate(row pgx.Row) (RateCard, error) {
	var r RateCard
	err := row.Scan(&r.ID, &r.ResourceID, &r.RoleName, &r.CostRate, &r.BillRate, &r.Currency, &r.ValidFrom, &r.ValidTo)
	return r, err
}

// ListRateCards returns rate cards, optionally of one resource (its own and
// those of its role), by resource or role, then period.
func (s *Service) ListRateCards(ctx context.Context, a Actor, resourceID string) ([]RateCard, error) {
	if err := requireRates(a); err != nil {
		return nil, err
	}
	out := []RateCard{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		q := `SELECT ` + rateCols + ` FROM rate_card`
		var args []any
		if resourceID != "" {
			r, err := getResource(ctx, tx, resourceID)
			if err != nil {
				return err
			}
			q += ` WHERE resource_id = $1 OR (role_name IS NOT NULL AND role_name = $2)`
			args = append(args, r.ID, r.RoleName)
		}
		rows, err := tx.Query(ctx, q+` ORDER BY role_name NULLS FIRST, resource_id, lower(valid_during)`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanRate(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// CreateRateCard adds a rate for a resource or a role. An overlapping period
// for the same resource or role is a conflict: close the old period first
// (delete it and add it again with an end date).
func (s *Service) CreateRateCard(ctx context.Context, a Actor, in RateCardCreate) (RateCard, error) {
	if err := requireRates(a); err != nil {
		return RateCard{}, err
	}
	role := nullIfBlank(in.RoleName)
	if (in.ResourceID == nil) == (role == nil) {
		return RateCard{}, apperr.Invalid("resource_id", "give either resource_id or role_name")
	}
	if in.CostRate == nil {
		return RateCard{}, apperr.Invalid("cost_rate", "required")
	}
	if err := checkNonNeg("cost_rate", in.CostRate); err != nil {
		return RateCard{}, err
	}
	if err := checkNonNeg("bill_rate", in.BillRate); err != nil {
		return RateCard{}, err
	}
	if !currencyRe.MatchString(in.Currency) {
		return RateCard{}, apperr.Invalid("currency", "must be an ISO 4217 code such as TRY")
	}
	if err := checkDate("valid_from", &in.ValidFrom); err != nil {
		return RateCard{}, err
	}
	if err := checkDate("valid_to", in.ValidTo); err != nil {
		return RateCard{}, err
	}
	if in.ValidTo != nil && *in.ValidTo < in.ValidFrom {
		return RateCard{}, apperr.Invalid("valid_to", "must not be before valid_from")
	}
	var r RateCard
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if in.ResourceID != nil {
			if _, err := getResource(ctx, tx, *in.ResourceID); err != nil {
				return apperr.Invalid("resource_id", "does not exist")
			}
		}
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO rate_card (tenant_id, resource_id, role_name, cost_rate, bill_rate, currency, valid_during)
			VALUES (app.current_tenant(), $1, $2, $3, $4, $5, daterange($6::date, $7::date, '[]')) RETURNING id`,
			in.ResourceID, role, *in.CostRate, in.BillRate, in.Currency, in.ValidFrom, in.ValidTo).Scan(&id)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23P01" { // exclusion_violation
			return apperr.Conflict("rate_period_overlap", "another rate of this resource or role covers part of this period")
		}
		if err != nil {
			return mapDBError(err)
		}
		if r, err = scanRate(tx.QueryRow(ctx, `SELECT `+rateCols+` FROM rate_card WHERE id = $1`, id)); err != nil {
			return err
		}
		return audit(ctx, tx, a, "rate_card", r.ID, "create", nil, r)
	})
	return r, err
}

// DeleteRateCard removes a rate. Time entries keep the cost they recorded.
func (s *Service) DeleteRateCard(ctx context.Context, a Actor, id string) error {
	if err := requireRates(a); err != nil {
		return err
	}
	if !uuidRe.MatchString(id) {
		return apperr.NotFound("rate card")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		r, err := scanRate(tx.QueryRow(ctx, `SELECT `+rateCols+` FROM rate_card WHERE id = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("rate card")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rate_card WHERE id = $1`, id); err != nil {
			return err
		}
		return audit(ctx, tx, a, "rate_card", r.ID, "delete", r, nil)
	})
}

// rateRow is a rate card for cost computations.
type rateRow struct {
	resourceID, role string
	from, to         string // to = "" open-ended; inclusive
	cost             float64
	currency         string
}

// fxRow is one manual exchange rate: 1 base = rate quote.
type fxRow struct {
	base, quote, date string
	rate              float64
}
