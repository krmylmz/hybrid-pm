package project

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Hakediş templates (FR-608, ADR 0048): an organization's usual payment
// terms. Roles with billing.templates manage them; a project's managers
// apply one on the Hakediş tab, which plans one billing per line.

// TemplateLine is one billing of a template.
type TemplateLine struct {
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`    // advance, progress, final
	Percent float64 `json:"percent"` // share of the contract
	// Position in the contract period: 0 = start, 100 = end.
	Position   float64 `json:"position"`
	OffsetDays int     `json:"offset_days"` // calendar days after that point (may be negative)
}

// BillingTemplate is a named list of lines.
type BillingTemplate struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description *string        `json:"description"`
	Lines       []TemplateLine `json:"lines"`
	Percent     float64        `json:"percent"` // sum of the lines
	UpdatedAt   time.Time      `json:"updated_at"`
}

// BillingTemplateInput creates or replaces a template.
type BillingTemplateInput struct {
	Name        string         `json:"name"`
	Description *string        `json:"description"`
	Lines       []TemplateLine `json:"lines"`
}

// ApplyTemplate plans a template's billings in a project.
type ApplyTemplate struct {
	// Replace deletes the project's planned (not approved) billings first.
	Replace bool `json:"replace"`
	// Start and End override the contract period ("" = contract dates, else today).
	Start string `json:"start"`
	End   string `json:"end"`
}

const maxTemplateLines = 24

func requireTemplates(a Actor) error {
	if !a.Can(perm.BillingTemplates) {
		return apperr.Forbidden("your role cannot manage hakediş templates")
	}
	return nil
}

func (in *BillingTemplateInput) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 200 {
		return apperr.Invalid("name", "1 to 200 characters")
	}
	if in.Description != nil {
		d := strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(d) > 1000 {
			return apperr.Invalid("description", "at most 1000 characters")
		}
		in.Description = &d
		if d == "" {
			in.Description = nil
		}
	}
	if len(in.Lines) == 0 || len(in.Lines) > maxTemplateLines {
		return apperr.Invalid("lines", "1 to %d billings", maxTemplateLines)
	}
	var sum float64
	finals := 0
	for i := range in.Lines {
		l := &in.Lines[i]
		field := "lines[" + strconv.Itoa(i) + "]"
		l.Name = strings.TrimSpace(l.Name)
		if l.Name == "" || utf8.RuneCountInString(l.Name) > 200 {
			return apperr.Invalid(field+".name", "1 to 200 characters")
		}
		if !billingKinds[l.Kind] {
			return apperr.Invalid(field+".kind", "advance, progress or final")
		}
		if l.Percent <= 0 || l.Percent > 100 || math.Round(l.Percent*100) != l.Percent*100 {
			return apperr.Invalid(field+".percent", "more than 0 and at most 100, in hundredths")
		}
		if l.Position < 0 || l.Position > 100 {
			return apperr.Invalid(field+".position", "0 (contract start) to 100 (contract end)")
		}
		if l.OffsetDays < -3650 || l.OffsetDays > 3650 {
			return apperr.Invalid(field+".offset_days", "at most 3650 days either way")
		}
		if l.Kind == "final" {
			finals++
		}
		sum += l.Percent
	}
	if round2(sum) > 100 {
		return apperr.Invalid("lines", "the billings add up to %.2f %% (at most 100 %%)", round2(sum))
	}
	if finals > 1 {
		return apperr.Invalid("lines", "at most one final billing")
	}
	return nil
}

const templateCols = `id, name, description, lines, updated_at`

func scanTemplate(row pgx.Row) (BillingTemplate, error) {
	var t BillingTemplate
	var raw []byte
	if err := row.Scan(&t.ID, &t.Name, &t.Description, &raw, &t.UpdatedAt); err != nil {
		return t, err
	}
	if err := json.Unmarshal(raw, &t.Lines); err != nil {
		return t, err
	}
	for _, l := range t.Lines {
		t.Percent += l.Percent
	}
	t.Percent = round2(t.Percent)
	return t, nil
}

// ListBillingTemplates returns the organization's templates, by name.
// Everyone whose role shows the Hakediş tab may read them.
func (s *Service) ListBillingTemplates(ctx context.Context, a Actor) ([]BillingTemplate, error) {
	if !a.Can(perm.TabBilling) && !a.Can(perm.BillingTemplates) {
		return nil, apperr.Forbidden("your role cannot see hakediş")
	}
	out := []BillingTemplate{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+templateCols+` FROM billing_template ORDER BY lower(name)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			t, err := scanTemplate(rows)
			if err != nil {
				return err
			}
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}

var errTemplateTaken = apperr.Conflict("template_taken", "a template with this name already exists")

// CreateBillingTemplate adds a template.
func (s *Service) CreateBillingTemplate(ctx context.Context, a Actor, in BillingTemplateInput) (BillingTemplate, error) {
	var out BillingTemplate
	if err := requireTemplates(a); err != nil {
		return out, err
	}
	if err := in.validate(); err != nil {
		return out, err
	}
	lines, _ := json.Marshal(in.Lines)
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		out, err = scanTemplate(tx.QueryRow(ctx, `INSERT INTO billing_template (tenant_id, name, description, lines, created_by)
			VALUES (app.current_tenant(), $1, $2, $3, $4) RETURNING `+templateCols, in.Name, in.Description, lines, nilIfEmpty(a.UserID)))
		if isUnique(err) {
			return errTemplateTaken
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, a, "billing_template", out.ID, "create", nil, out)
	})
	return out, err
}

// UpdateBillingTemplate replaces a template. Billings planned from it
// earlier stay as they are.
func (s *Service) UpdateBillingTemplate(ctx context.Context, a Actor, id string, in BillingTemplateInput) (BillingTemplate, error) {
	var out BillingTemplate
	if err := requireTemplates(a); err != nil {
		return out, err
	}
	if !uuidRe.MatchString(id) {
		return out, apperr.NotFound("template")
	}
	if err := in.validate(); err != nil {
		return out, err
	}
	lines, _ := json.Marshal(in.Lines)
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := scanTemplate(tx.QueryRow(ctx, `SELECT `+templateCols+` FROM billing_template WHERE id = $1 FOR UPDATE`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("template")
		}
		if err != nil {
			return err
		}
		out, err = scanTemplate(tx.QueryRow(ctx, `UPDATE billing_template SET name = $2, description = $3, lines = $4, updated_at = now()
			WHERE id = $1 RETURNING `+templateCols, id, in.Name, in.Description, lines))
		if isUnique(err) {
			return errTemplateTaken
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, a, "billing_template", id, "update", before, out)
	})
	return out, err
}

// DeleteBillingTemplate removes a template (planned billings stay).
func (s *Service) DeleteBillingTemplate(ctx context.Context, a Actor, id string) error {
	if err := requireTemplates(a); err != nil {
		return err
	}
	if !uuidRe.MatchString(id) {
		return apperr.NotFound("template")
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := scanTemplate(tx.QueryRow(ctx, `SELECT `+templateCols+` FROM billing_template WHERE id = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("template")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM billing_template WHERE id = $1`, id); err != nil {
			return err
		}
		return audit(ctx, tx, a, "billing_template", id, "delete", before, nil)
	})
}

// templateDates places each line in the period: start + position % of
// the period's days + offset days.
func templateDates(lines []TemplateLine, start, end time.Time) []string {
	days := end.Sub(start).Hours() / 24
	out := make([]string, len(lines))
	for i, l := range lines {
		d := int(math.Round(days*l.Position/100)) + l.OffsetDays
		out[i] = start.AddDate(0, 0, d).Format(time.DateOnly)
	}
	return out
}

// ApplyBillingTemplate plans the template's billings in a project
// (project managers), in one transaction: all or nothing.
func (s *Service) ApplyBillingTemplate(ctx context.Context, a Actor, key, id string, in ApplyTemplate, today time.Time) ([]Billing, error) {
	out := []Billing{}
	if !uuidRe.MatchString(id) {
		return out, apperr.NotFound("template")
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := billingProject(ctx, tx, a, key)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		tpl, err := scanTemplate(tx.QueryRow(ctx, `SELECT `+templateCols+` FROM billing_template WHERE id = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("template")
		}
		if err != nil {
			return err
		}
		c, err := loadContract(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		pick := func(field, given string, contract *string) (time.Time, error) {
			v := given
			if v == "" && contract != nil {
				v = *contract
			}
			if v == "" {
				return today, nil
			}
			d, err := time.Parse(time.DateOnly, v)
			if err != nil {
				return d, apperr.Invalid(field, "a date in YYYY-MM-DD form")
			}
			return d, nil
		}
		var cs, ce *string
		if c != nil {
			cs, ce = c.StartDate, c.EndDate
		}
		start, err := pick("start", in.Start, cs)
		if err != nil {
			return err
		}
		end, err := pick("end", in.End, ce)
		if err != nil {
			return err
		}
		if end.Before(start) {
			return apperr.Invalid("end", "on or after the start")
		}
		if in.Replace {
			rows, err := tx.Query(ctx, `SELECT `+billingCols+billingFrom+` WHERE b.project_id = $1 AND b.status = 'planned'`, p.ID)
			if err != nil {
				return err
			}
			var gone []Billing
			for rows.Next() {
				b, err := scanBilling(rows)
				if err != nil {
					rows.Close()
					return err
				}
				gone = append(gone, b)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, b := range gone {
				if _, err := tx.Exec(ctx, `DELETE FROM billing WHERE id = $1`, b.ID); err != nil {
					return err
				}
				if err := audit(ctx, tx, a, "billing", b.ID, "delete", b, nil); err != nil {
					return err
				}
			}
		}
		for i, due := range templateDates(tpl.Lines, start, end) {
			l := tpl.Lines[i]
			if err := checkBillingPlan(ctx, tx, p.ID, "", l.Percent, due); err != nil {
				if e, ok := apperr.As(err); ok && e.Field == "percent" {
					return apperr.Invalid("replace", "the plan would exceed 100 %% of the contract: replace the planned billings or edit them first")
				}
				return err
			}
			var bid string
			if err := tx.QueryRow(ctx, `INSERT INTO billing (tenant_id, project_id, seq, name, kind, percent, due_date)
				VALUES (app.current_tenant(), $1, (SELECT coalesce(max(seq), 0) + 1 FROM billing WHERE project_id = $1), $2, $3, $4, $5::date)
				RETURNING id`, p.ID, l.Name, l.Kind, l.Percent, due).Scan(&bid); err != nil {
				return mapDBError(err)
			}
			b, err := scanBilling(tx.QueryRow(ctx, `SELECT `+billingCols+billingFrom+` WHERE b.id = $1`, bid))
			if err != nil {
				return err
			}
			if err := audit(ctx, tx, a, "billing", bid, "create", nil, map[string]any{"billing": b, "template": tpl.Name}); err != nil {
				return err
			}
			out = append(out, b)
		}
		return nil
	})
	return out, err
}
