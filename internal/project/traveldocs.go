package project

import (
	"context"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Travel documents (ADR 0053): personal data of a user. The person edits and
// sees everything, roles with travel.documents see it, project managers only
// get a verdict per trip. Contents never go into the audit log,
// notifications, e-mails or exports.

// TravelDocument is one document. No numbers, no scans.
type TravelDocument struct {
	Kind string `json:"kind"` // passport, visa, residence, licence
	// Area: issuing country (passport, licence) or where it is valid (visa,
	// residence: a country or SCHENGEN).
	Area          string   `json:"area"`
	ValidFrom     *string  `json:"valid_from"`
	ValidUntil    *string  `json:"valid_until"`
	VisaType      *string  `json:"visa_type"`
	Entries       *string  `json:"entries"` // single, multiple (visa)
	Classes       []string `json:"classes"` // licence
	International bool     `json:"international"`
}

type TravelDocuments struct {
	Citizenships []string         `json:"citizenships"`
	Documents    []TravelDocument `json:"documents"`
}

// TripDocuments says whether the person's documents fit the trip. Checks
// are for the person alone; a manager only gets Status.
type TripDocuments struct {
	Status string     `json:"status"` // not_needed, ok, expiring, missing
	Checks []DocCheck `json:"checks,omitempty"`
}

type DocCheck struct {
	Kind   string `json:"kind"`   // passport, visa, licence
	Status string `json:"status"` // ok, expiring, missing
}

const schengenArea = "SCHENGEN"

// schengen lists the area's members, 29 as of December 2026 (Cyprus aims
// for 2027). This is where a Schengen visa is valid, not a visa rule.
var schengen = []string{"AT", "BE", "BG", "CH", "CZ", "DE", "DK", "EE", "ES", "FI", "FR", "GR", "HR", "HU", "IS", "IT",
	"LI", "LT", "LU", "LV", "MT", "NL", "NO", "PL", "PT", "RO", "SE", "SI", "SK"}

var (
	licenceClassRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,3}$`)
	carClassRe     = regexp.MustCompile(`^[BCD]`)
)

// checkDocuments compares a person's documents with one trip (pure):
//   - passport, unless a citizen of the destination (or a Schengen citizen
//     inside Schengen): valid to the last day, "expiring" when it ends within
//     six months after it, which many countries ask for;
//   - visa, when the planner marked it: a visa or residence permit for the
//     destination that covers all days;
//   - driving licence, when a vehicle is planned: a car class or above,
//     valid to the last day.
func checkDocuments(d TravelDocuments, country, start, end string, visa, drives bool) TripDocuments {
	out := TripDocuments{Status: "not_needed"}
	add := func(kind, status string) {
		out.Checks = append(out.Checks, DocCheck{kind, status})
		rank := []string{"not_needed", "ok", "expiring", "missing"}
		if slices.Index(rank, status) > slices.Index(rank, out.Status) {
			out.Status = status
		}
	}
	inSchengen := slices.Contains(schengen, country)
	atHome := slices.ContainsFunc(d.Citizenships, func(c string) bool {
		return c == country || inSchengen && slices.Contains(schengen, c)
	})
	if !atHome {
		status := "missing"
		soon := end
		if t, err := time.Parse(time.DateOnly, end); err == nil {
			soon = t.AddDate(0, 6, 0).Format(time.DateOnly)
		}
		for _, x := range d.Documents {
			if x.Kind != "passport" || x.ValidUntil == nil || *x.ValidUntil < end {
				continue
			}
			if *x.ValidUntil >= soon {
				status = "ok"
				break
			}
			status = "expiring"
		}
		add("passport", status)
	}
	if visa {
		status := "missing"
		for _, x := range d.Documents {
			if (x.Kind == "visa" || x.Kind == "residence") && (x.Area == country || x.Area == schengenArea && inSchengen) &&
				(x.ValidFrom == nil || *x.ValidFrom <= start) && x.ValidUntil != nil && *x.ValidUntil >= end {
				status = "ok"
			}
		}
		add("visa", status)
	}
	if drives {
		status := "missing"
		for _, x := range d.Documents {
			if x.Kind == "licence" && slices.ContainsFunc(x.Classes, carClassRe.MatchString) && (x.ValidUntil == nil || *x.ValidUntil >= end) {
				status = "ok"
			}
		}
		add("licence", status)
	}
	return out
}

// loadDocuments reads the documents of some users.
func loadDocuments(ctx context.Context, tx pgx.Tx, users []string) (map[string]*TravelDocuments, error) {
	out := map[string]*TravelDocuments{}
	for _, u := range users {
		out[u] = &TravelDocuments{Citizenships: []string{}, Documents: []TravelDocument{}}
	}
	rows, err := tx.Query(ctx, `SELECT user_id, country FROM user_citizenship WHERE user_id = ANY($1::uuid[]) ORDER BY country`, users)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var u, c string
		if err := rows.Scan(&u, &c); err != nil {
			return nil, err
		}
		out[u].Citizenships = append(out[u].Citizenships, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	docs, err := tx.Query(ctx, `SELECT user_id, kind, area, to_char(valid_from, 'YYYY-MM-DD'), to_char(valid_until, 'YYYY-MM-DD'), visa_type, entries, classes, international
		FROM travel_document WHERE user_id = ANY($1::uuid[])
		ORDER BY array_position(ARRAY['passport','visa','residence','licence'], kind), valid_until DESC NULLS FIRST, id`, users)
	if err != nil {
		return nil, err
	}
	defer docs.Close()
	for docs.Next() {
		var u string
		var x TravelDocument
		if err := docs.Scan(&u, &x.Kind, &x.Area, &x.ValidFrom, &x.ValidUntil, &x.VisaType, &x.Entries, &x.Classes, &x.International); err != nil {
			return nil, err
		}
		out[u].Documents = append(out[u].Documents, x)
	}
	return out, docs.Err()
}

// addVerdicts fills Documents of the open plans in ts. Only call it for
// readers: write results go to the audit log and must not carry verdicts.
func addVerdicts(ctx context.Context, tx pgx.Tx, ts []Trip, checks bool) error {
	var users []string
	for _, t := range ts {
		for _, v := range t.Travellers {
			if v.UserID != nil && !slices.Contains(users, *v.UserID) {
				users = append(users, *v.UserID)
			}
		}
	}
	if len(users) == 0 {
		return nil
	}
	docs, err := loadDocuments(ctx, tx, users)
	if err != nil {
		return err
	}
	for i := range ts {
		for j := range ts[i].Travellers {
			v := &ts[i].Travellers[j]
			if v.UserID == nil || v.Status == "done" || v.Status == "cancelled" {
				continue
			}
			drives := slices.ContainsFunc(v.Costs, func(c TripCost) bool { return c.Kind == "vehicle" })
			d := checkDocuments(*docs[*v.UserID], ts[i].Country, v.StartDate, v.EndDate, v.VisaRequired, drives)
			if !checks {
				d.Checks = nil
			}
			v.Documents = &d
		}
	}
	return nil
}

// MyTravelDocuments are the caller's own.
func (s *Service) MyTravelDocuments(ctx context.Context, a Actor) (TravelDocuments, error) {
	if a.UserID == "" {
		return TravelDocuments{}, apperr.Forbidden("needs a user")
	}
	return s.documentsOf(ctx, a, a.UserID)
}

// UserTravelDocuments are someone's, for roles with travel.documents.
func (s *Service) UserTravelDocuments(ctx context.Context, a Actor, userID string) (TravelDocuments, error) {
	if !a.Can(perm.TravelDocuments) {
		return TravelDocuments{}, apperr.Forbidden("your role does not allow seeing travel documents")
	}
	if !uuidRe.MatchString(userID) {
		return TravelDocuments{}, apperr.NotFound("user")
	}
	return s.documentsOf(ctx, a, userID)
}

func (s *Service) documentsOf(ctx context.Context, a Actor, userID string) (TravelDocuments, error) {
	var out TravelDocuments
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_user WHERE id = $1 AND kind = 'human')`, userID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return apperr.NotFound("user")
		}
		m, err := loadDocuments(ctx, tx, []string{userID})
		if err != nil {
			return err
		}
		out = *m[userID]
		return nil
	})
	return out, err
}

func (x *TravelDocument) check() error {
	bad := func(field, msg string) error { return apperr.Invalid(field, "%s", msg) }
	if !slices.Contains([]string{"passport", "visa", "residence", "licence"}, x.Kind) {
		return bad("kind", "must be passport, visa, residence or licence")
	}
	permit := x.Kind == "visa" || x.Kind == "residence"
	if !countryRe.MatchString(x.Area) && !(permit && x.Area == schengenArea) {
		return bad("area", "must be an ISO 3166 two-letter code; visas and residence permits may use SCHENGEN")
	}
	for field, d := range map[string]*string{"valid_from": x.ValidFrom, "valid_until": x.ValidUntil} {
		if d != nil && (*d == "" || checkDate(field, d) != nil) {
			return bad(field, "must be a date in YYYY-MM-DD form")
		}
	}
	if x.ValidUntil == nil && x.Kind != "licence" {
		return bad("valid_until", "required")
	}
	if x.ValidFrom == nil && x.Kind == "visa" {
		return bad("valid_from", "required")
	}
	if x.ValidFrom != nil && x.ValidUntil != nil && *x.ValidUntil < *x.ValidFrom {
		return bad("valid_until", "must not be before valid_from")
	}
	if x.VisaType != nil && (!permit || len([]rune(*x.VisaType)) > 60) {
		return bad("visa_type", "only for visas and residence permits, at most 60 characters")
	}
	if x.Entries != nil && (x.Kind != "visa" || *x.Entries != "single" && *x.Entries != "multiple") {
		return bad("entries", "only for visas: single or multiple")
	}
	if (x.Kind == "licence") != (len(x.Classes) > 0) || len(x.Classes) > 20 {
		return bad("classes", "a driving licence needs its classes, other documents have none")
	}
	for _, c := range x.Classes {
		if !licenceClassRe.MatchString(c) {
			return bad("classes", "must be classes such as B, C1 or D")
		}
	}
	if x.International && x.Kind != "licence" {
		return bad("international", "only for driving licences")
	}
	return nil
}

// SetMyTravelDocuments replaces the caller's own documents. The audit log
// keeps who and when, not what.
func (s *Service) SetMyTravelDocuments(ctx context.Context, a Actor, in TravelDocuments) (TravelDocuments, error) {
	if a.UserID == "" {
		return TravelDocuments{}, apperr.Forbidden("needs a user")
	}
	if len(in.Citizenships) > 10 {
		return TravelDocuments{}, apperr.Invalid("citizenships", "at most 10")
	}
	for _, c := range in.Citizenships {
		if !countryRe.MatchString(c) {
			return TravelDocuments{}, apperr.Invalid("citizenships", "must be ISO 3166 two-letter codes such as TR")
		}
	}
	if len(in.Documents) > 50 {
		return TravelDocuments{}, apperr.Invalid("documents", "at most 50")
	}
	for i := range in.Documents {
		if err := in.Documents[i].check(); err != nil {
			return TravelDocuments{}, err
		}
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		// One save at a time per person: both replace everything.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM app_user WHERE id = $1 FOR UPDATE`, a.UserID); err != nil {
			return err
		}
		for _, q := range []string{`DELETE FROM user_citizenship WHERE user_id = $1`, `DELETE FROM travel_document WHERE user_id = $1`} {
			if _, err := tx.Exec(ctx, q, a.UserID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_citizenship (tenant_id, user_id, country)
			SELECT DISTINCT app.current_tenant(), $1::uuid, c FROM unnest($2::text[]) c`, a.UserID, in.Citizenships); err != nil {
			return mapDBError(err)
		}
		for _, x := range in.Documents {
			classes := x.Classes
			if classes == nil {
				classes = []string{}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO travel_document (tenant_id, user_id, kind, area, valid_from, valid_until, visa_type, entries, classes, international)
				VALUES (app.current_tenant(), $1, $2, $3, $4::date, $5::date, $6, $7, $8, $9)`,
				a.UserID, x.Kind, x.Area, x.ValidFrom, x.ValidUntil, nullIfBlank(x.VisaType), x.Entries, classes, x.International); err != nil {
				return mapDBError(err)
			}
		}
		return audit(ctx, tx, a, "travel_documents", a.UserID, "update", nil, nil)
	})
	if err != nil {
		return TravelDocuments{}, err
	}
	return s.documentsOf(ctx, a, a.UserID)
}
