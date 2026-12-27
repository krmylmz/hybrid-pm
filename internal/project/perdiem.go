package project

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Per diem table (ADR 0054): the daily allowance of each country. A trip's
// per diem estimate may follow it until the trip is activated. Everyone may
// read it; the keepers of the exchange rates (fx.manage) edit it.

type PerDiemRate struct {
	Country   string    `json:"country"`
	Amount    float64   `json:"amount"`
	Currency  string    `json:"currency"`
	UpdatedBy *string   `json:"updated_by"` // display name
	UpdatedAt time.Time `json:"updated_at"`
}

type PerDiemInput struct {
	Amount   *float64 `json:"amount"`
	Currency string   `json:"currency"`
}

const perDiemSelect = `SELECT r.country, r.amount::float8, r.currency, u.display_name, r.updated_at
	FROM per_diem_rate r LEFT JOIN app_user u ON u.id = r.updated_by`

func scanPerDiem(row pgx.Row) (PerDiemRate, error) {
	var r PerDiemRate
	err := row.Scan(&r.Country, &r.Amount, &r.Currency, &r.UpdatedBy, &r.UpdatedAt)
	return r, err
}

// perDiemOf returns the rate of a country, nil when there is none.
func perDiemOf(ctx context.Context, tx pgx.Tx, country string) (*PerDiemRate, error) {
	r, err := scanPerDiem(tx.QueryRow(ctx, perDiemSelect+` WHERE r.country = $1`, country))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

func (s *Service) ListPerDiemRates(ctx context.Context, a Actor) ([]PerDiemRate, error) {
	out := []PerDiemRate{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, perDiemSelect+` ORDER BY r.country`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanPerDiem(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// SetPerDiemRate enters or replaces a country's rate. Plans that follow the
// table change with it; active and completed trips keep theirs.
func (s *Service) SetPerDiemRate(ctx context.Context, a Actor, country string, in PerDiemInput) (PerDiemRate, error) {
	var out PerDiemRate
	if err := requireFX(a); err != nil {
		return out, err
	}
	if err := checkTripCountry(country); err != nil {
		return out, err
	}
	if in.Amount == nil || *in.Amount < 0.01 {
		return out, apperr.Invalid("amount", "must be positive")
	}
	if err := validAmount("amount", *in.Amount); err != nil {
		return out, err
	}
	cur, err := checkCurrency("currency", in.Currency)
	if err != nil {
		return out, err
	}
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		old, err := perDiemOf(ctx, tx, country)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO per_diem_rate (tenant_id, country, amount, currency, updated_by)
			VALUES (app.current_tenant(), $1, round($2::numeric, 2), $3, $4)
			ON CONFLICT (tenant_id, country) DO UPDATE SET amount = excluded.amount, currency = excluded.currency,
				updated_by = excluded.updated_by, updated_at = now()`, country, *in.Amount, cur, nilIfEmpty(a.UserID)); err != nil {
			return mapDBError(err)
		}
		r, err := perDiemOf(ctx, tx, country)
		if err != nil {
			return err
		}
		out = *r
		var before any
		if old != nil {
			before = old
		}
		return audit(ctx, tx, a, "per_diem_rate", "", "set", before, out)
	})
	return out, err
}

func (s *Service) DeletePerDiemRate(ctx context.Context, a Actor, country string) error {
	if err := requireFX(a); err != nil {
		return err
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		old, err := perDiemOf(ctx, tx, country)
		if err != nil {
			return err
		}
		if old == nil {
			return apperr.NotFound("per diem rate")
		}
		// Plans that followed the table keep its last amount.
		if err := fixPerDiem(ctx, tx, `t.country = $1 AND x.status IN ('draft','pending','accepted')`, country); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM per_diem_rate WHERE country = $1`, country); err != nil {
			return err
		}
		if err := releasePerDiem(ctx, tx); err != nil {
			return err
		}
		return audit(ctx, tx, a, "per_diem_rate", "", "delete", old, nil)
	})
}

// fixPerDiem writes today's table amount into the estimates that follow it.
func fixPerDiem(ctx context.Context, tx pgx.Tx, where string, arg any) error {
	_, err := tx.Exec(ctx, `UPDATE trip_cost c SET unit_amount = r.amount, currency = r.currency
		FROM trip_traveller x JOIN trip t ON t.id = x.trip_id JOIN per_diem_rate r ON r.country = t.country
		WHERE c.traveller_id = x.id AND c.from_table AND `+where, arg)
	return err
}

// releasePerDiem turns the lines of open plans whose country has no rate
// (any more) into ordinary, hand-typed ones.
func releasePerDiem(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `UPDATE trip_cost c SET from_table = false
		FROM trip_traveller x JOIN trip t ON t.id = x.trip_id
		WHERE c.traveller_id = x.id AND c.from_table AND x.status IN ('draft','pending','accepted')
			AND NOT EXISTS (SELECT 1 FROM per_diem_rate r WHERE r.country = t.country)`)
	return err
}
