package project

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Exchange rates (FR-606, ADR 0005): entered by hand, one rate per currency
// pair and day. Conversions use the latest rate on or before the day, direct
// or inverse (see costInputs.fxOn). Everyone may read rates; admins and the
// PMO enter and delete them.

// FXRate says 1 Base = Rate Quote on RateDate.
type FXRate struct {
	Base      string    `json:"base"`
	Quote     string    `json:"quote"`
	RateDate  string    `json:"rate_date"`
	Rate      float64   `json:"rate"`
	Source    string    `json:"source"`
	EnteredBy *string   `json:"entered_by"` // display name
	UpdatedAt time.Time `json:"updated_at"`
}

type FXRateInput struct {
	Base     string   `json:"base"`
	Quote    string   `json:"quote"`
	RateDate string   `json:"rate_date"`
	Rate     *float64 `json:"rate"`
}

// FXFilter narrows the rate list; empty fields match everything.
type FXFilter struct {
	Currency string // base or quote
	From, To string // rate_date range, inclusive
}

const fxCols = `f.base, f.quote, to_char(f.rate_date, 'YYYY-MM-DD'), f.rate::float8, f.source, u.display_name, f.updated_at`

const fxFrom = ` FROM fx_rate f LEFT JOIN app_user u ON u.id = f.entered_by`

func scanFX(row pgx.Row) (FXRate, error) {
	var f FXRate
	err := row.Scan(&f.Base, &f.Quote, &f.RateDate, &f.Rate, &f.Source, &f.EnteredBy, &f.UpdatedAt)
	return f, err
}

func checkPair(base, quote string) error {
	if !currencyRe.MatchString(base) {
		return apperr.Invalid("base", "must be an ISO 4217 code such as EUR")
	}
	if !currencyRe.MatchString(quote) {
		return apperr.Invalid("quote", "must be an ISO 4217 code such as TRY")
	}
	if base == quote {
		return apperr.Invalid("quote", "must differ from base")
	}
	return nil
}

// ListFXRates returns rates, newest day first (at most 1,000).
func (s *Service) ListFXRates(ctx context.Context, a Actor, f FXFilter) ([]FXRate, error) {
	for field, v := range map[string]string{"from": f.From, "to": f.To} {
		if v != "" {
			if err := checkDate(field, &v); err != nil {
				return nil, err
			}
		}
	}
	out := []FXRate{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+fxCols+fxFrom+`
			WHERE ($1 = '' OR f.base = $1 OR f.quote = $1)
			  AND ($2 = '' OR f.rate_date >= $2::date) AND ($3 = '' OR f.rate_date <= $3::date)
			ORDER BY f.rate_date DESC, f.base, f.quote LIMIT 1000`, f.Currency, f.From, f.To)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanFX(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// SetFXRate enters or replaces the rate of a pair on a day. Costs and
// earned value read rates when computed, so a change shows at once;
// costs recorded on time entries keep their snapshot.
func (s *Service) SetFXRate(ctx context.Context, a Actor, in FXRateInput) (FXRate, error) {
	if err := requireRates(a); err != nil {
		return FXRate{}, err
	}
	if err := checkPair(in.Base, in.Quote); err != nil {
		return FXRate{}, err
	}
	if err := checkDate("rate_date", &in.RateDate); err != nil || in.RateDate == "" {
		return FXRate{}, apperr.Invalid("rate_date", "must be a date in YYYY-MM-DD form")
	}
	if in.Rate == nil || *in.Rate <= 0 || *in.Rate >= 1e10 {
		return FXRate{}, apperr.Invalid("rate", "must be a positive number below 10,000,000,000")
	}
	var out FXRate
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := scanFX(tx.QueryRow(ctx, `SELECT `+fxCols+fxFrom+` WHERE f.base = $1 AND f.quote = $2 AND f.rate_date = $3::date`,
			in.Base, in.Quote, in.RateDate))
		var prev any
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		default:
			prev = before
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO fx_rate (tenant_id, base, quote, rate_date, rate, source, entered_by)
			VALUES (app.current_tenant(), $1, $2, $3::date, $4, 'manual', $5)
			ON CONFLICT (tenant_id, base, quote, rate_date)
			DO UPDATE SET rate = excluded.rate, source = 'manual', entered_by = excluded.entered_by, updated_at = now()`,
			in.Base, in.Quote, in.RateDate, *in.Rate, nilIfEmpty(a.UserID)); err != nil {
			return mapDBError(err)
		}
		if out, err = scanFX(tx.QueryRow(ctx, `SELECT `+fxCols+fxFrom+` WHERE f.base = $1 AND f.quote = $2 AND f.rate_date = $3::date`,
			in.Base, in.Quote, in.RateDate)); err != nil {
			return err
		}
		action := "create"
		if prev != nil {
			action = "update"
		}
		return audit(ctx, tx, a, "fx_rate", "", action, prev, out)
	})
	return out, err
}

// DeleteFXRate removes the rate of a pair on a day.
func (s *Service) DeleteFXRate(ctx context.Context, a Actor, base, quote, day string) error {
	if err := requireRates(a); err != nil {
		return err
	}
	if checkPair(base, quote) != nil || checkDate("rate_date", &day) != nil {
		return apperr.NotFound("exchange rate")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := scanFX(tx.QueryRow(ctx, `SELECT `+fxCols+fxFrom+` WHERE f.base = $1 AND f.quote = $2 AND f.rate_date = $3::date`, base, quote, day))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("exchange rate")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fx_rate WHERE base = $1 AND quote = $2 AND rate_date = $3::date`, base, quote, day); err != nil {
			return err
		}
		return audit(ctx, tx, a, "fx_rate", "", "delete", before, nil)
	})
}
