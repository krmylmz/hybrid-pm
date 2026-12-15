package project

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
)

// Opt is a PATCH field (JSON merge patch semantics): absent = leave as is,
// null = clear, value = set.
type Opt[T any] struct {
	Set   bool // the key was present
	Valid bool // the value was not null
	V     T
}

func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Valid = false
		return nil
	}
	o.Valid = true
	return json.Unmarshal(b, &o.V)
}

// arg returns the value to bind: nil for null.
func (o Opt[T]) arg() any {
	if !o.Valid {
		return nil
	}
	return o.V
}

// update collects SET clauses for a dynamic UPDATE.
type update struct {
	sets []string
	args []any
}

func (u *update) bind(v any) string {
	u.args = append(u.args, v)
	return "$" + strconv.Itoa(len(u.args))
}

func (u *update) set(col, cast string, v any) {
	u.sets = append(u.sets, col+" = "+u.bind(v)+cast)
}

func (u *update) clause() string { return strings.Join(u.sets, ", ") }

// checkDate validates an ISO date string (YYYY-MM-DD).
func checkDate(field string, v *string) error {
	if v == nil {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, *v); err != nil {
		return apperr.Invalid(field, "must be a date in YYYY-MM-DD form")
	}
	return nil
}

func checkOptDate(field string, o Opt[string]) error {
	if o.Set && o.Valid {
		return checkDate(field, &o.V)
	}
	return nil
}

func checkNonNeg(field string, v *float64) error {
	if v != nil && *v < 0 {
		return apperr.Invalid(field, "must not be negative")
	}
	return nil
}

func ptrOf[T any](o Opt[T]) *T {
	if !o.Set || !o.Valid {
		return nil
	}
	return &o.V
}

func trimmed(s string) string { return strings.TrimSpace(s) }
