package project

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/importlog"
)

// Import review (ADR 0037): the people named in a file (MS Project
// resources, Jira assignees) are matched to users and resources, and the
// importer chooses per person what happens: use a user, use a resource,
// create a new resource (admin/PMO) or leave the work unassigned.

// ImportOptions are the choices made on the import review screen.
type ImportOptions struct {
	People []PersonChoice `json:"people"`
	// AddMembers adds matched users who are not project members as members,
	// so they see the work assigned to them (default true).
	AddMembers *bool `json:"add_members"`
	// Jira: create the file's sprints (default true), back to back from
	// SprintStart (default: project start, else today), SprintDays long
	// (calendar days, default 14).
	Sprints     *bool  `json:"sprints"`
	SprintStart string `json:"sprint_start"`
	SprintDays  int    `json:"sprint_days"`
}

// PersonChoice is the importer's decision for one person of the file.
type PersonChoice struct {
	Name   string `json:"name"`   // as written in the file
	Action string `json:"action"` // user, resource, create, skip; "" = automatic match
	ID     string `json:"id"`     // the user (action user) or resource (action resource)
}

// ImportPerson is a person found in the file and what the import does with them.
type ImportPerson struct {
	Name  string   `json:"name"`
	Email string   `json:"email,omitempty"`
	Group string   `json:"group,omitempty"`
	Items int      `json:"items"`          // items assigned to them in the file
	Hours float64  `json:"hours"`          // planned hours in the file
	Rate  *float64 `json:"rate,omitempty"` // MS Project standard rate (per hour)
	// MaxUnits is MS Project's availability (1 = full time).
	MaxUnits   float64 `json:"-"`
	Action     string  `json:"action"` // resolved: user, resource, create, skip
	Auto       bool    `json:"auto"`   // matched without a choice
	UserID     *string `json:"user_id"`
	ResourceID *string `json:"resource_id"`
	Match      string  `json:"match,omitempty"` // matched user's or resource's name
}

// ImportSprint is a sprint named in a Jira file.
type ImportSprint struct {
	Name      string `json:"name"`
	Items     int    `json:"items"`
	Exists    bool   `json:"exists"` // a sprint of this name is already in the project
	State     string `json:"state,omitempty"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	id        string
}

// ImportResult reports an import (or its dry run).
type ImportResult struct {
	DryRun           bool           `json:"dry_run"`
	Items            int            `json:"items"`
	ByType           map[string]int `json:"by_type"`
	Dependencies     int            `json:"dependencies"`
	Assigned         int            `json:"assigned"`    // items with an assignee (a user)
	Assignments      int            `json:"assignments"` // resource assignments (planned hours)
	ResourcesCreated int            `json:"resources_created"`
	RatesCreated     int            `json:"rates_created"`
	MembersAdded     int            `json:"members_added"`
	SprintsCreated   int            `json:"sprints_created"`
	People           []ImportPerson `json:"people"`
	Sprints          []ImportSprint `json:"sprints"`
	// CanCreateResources: the caller may create resources (admin/PMO).
	CanCreateResources bool             `json:"can_create_resources"`
	Log                []importlog.Note `json:"log"`
	// Warnings repeats the warning messages of Log (older API clients).
	Warnings []string `json:"warnings"`
}

func newImportResult(a Actor, dryRun bool) ImportResult {
	return ImportResult{DryRun: dryRun, ByType: map[string]int{}, People: []ImportPerson{}, Sprints: []ImportSprint{},
		CanCreateResources: canManageRates(a), Log: []importlog.Note{}, Warnings: []string{}}
}

func (r *ImportResult) note(n ...importlog.Note) {
	for _, x := range n {
		r.Log = append(r.Log, x)
		if x.Level == importlog.Warning {
			r.Warnings = append(r.Warnings, x.Message)
		}
	}
}

func (r *ImportResult) person(name string) *ImportPerson {
	for i := range r.People {
		if strings.EqualFold(r.People[i].Name, name) {
			return &r.People[i]
		}
	}
	return nil
}

var personActions = map[string]bool{"": true, "user": true, "resource": true, "create": true, "skip": true}

// resolvePeople matches each person to a user or resource, following the
// importer's choices, and creates the resources chosen for creation.
// Automatic matching: a user by e-mail, then by display name, then a
// resource by name; a name that fits more than one is not matched.
func resolvePeople(ctx context.Context, tx pgx.Tx, a Actor, p Project, res *ImportResult, opts ImportOptions, rateFrom, currency string, hoursPerDay float64) error {
	choice := map[string]PersonChoice{}
	for _, c := range opts.People {
		if !personActions[c.Action] {
			return apperr.Invalid("people", "action must be one of user, resource, create, skip")
		}
		choice[strings.ToLower(strings.TrimSpace(c.Name))] = c
	}
	type user struct{ id, email, name, resource string }
	type resource struct{ id, name, user string }
	var users []user
	rows, err := tx.Query(ctx, `SELECT u.id::text, lower(u.email), u.display_name, coalesce(r.id::text, '')
		FROM app_user u LEFT JOIN resource r ON r.user_id = u.id
		WHERE u.status = 'active' AND u.kind = 'human'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var u user
		if err := rows.Scan(&u.id, &u.email, &u.name, &u.resource); err != nil {
			rows.Close()
			return err
		}
		users = append(users, u)
	}
	rows.Close()
	var resources []resource
	rows, err = tx.Query(ctx, `SELECT id::text, display_name, coalesce(user_id::text, '') FROM resource`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r resource
		if err := rows.Scan(&r.id, &r.name, &r.user); err != nil {
			rows.Close()
			return err
		}
		resources = append(resources, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	str := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	useUser := func(pp *ImportPerson, u user) {
		pp.Action, pp.UserID, pp.ResourceID, pp.Match = "user", &u.id, str(u.resource), u.name
	}
	useResource := func(pp *ImportPerson, r resource) {
		pp.Action, pp.ResourceID, pp.UserID, pp.Match = "resource", &r.id, str(r.user), r.name
	}
	for i := range res.People {
		pp := &res.People[i]
		c, chosen := choice[strings.ToLower(pp.Name)]
		switch c.Action {
		case "user":
			found := false
			for _, u := range users {
				if u.id == c.ID {
					useUser(pp, u)
					found = true
				}
			}
			if !found {
				return apperr.Invalid("people", "%s: no such active user", pp.Name)
			}
		case "resource":
			found := false
			for _, r := range resources {
				if r.id == c.ID {
					useResource(pp, r)
					found = true
				}
			}
			if !found {
				return apperr.Invalid("people", "%s: no such resource", pp.Name)
			}
		case "create":
			if !res.CanCreateResources {
				return apperr.Forbidden("creating resources needs the admin or PMO role")
			}
			pp.Action = "create"
		case "skip":
			pp.Action = "skip"
		default:
			pp.Auto = true
			pp.Action = "skip"
			name, email := strings.ToLower(pp.Name), strings.ToLower(pp.Email)
			var byMail, byName []user
			for _, u := range users {
				if email != "" && u.email == email || strings.Contains(name, "@") && u.email == name {
					byMail = append(byMail, u)
				}
				if strings.ToLower(u.name) == name {
					byName = append(byName, u)
				}
			}
			var rs []resource
			for _, r := range resources {
				if strings.ToLower(r.name) == name {
					rs = append(rs, r)
				}
			}
			switch {
			case len(byMail) == 1:
				useUser(pp, byMail[0])
			case len(byName) == 1:
				useUser(pp, byName[0])
			case len(rs) == 1:
				useResource(pp, rs[0])
			case len(byName) > 1 || len(rs) > 1:
				res.note(importlog.Warn("person_ambiguous", pp.Name, "matches more than one user or resource; choose one on the review screen"))
			}
		}
		_ = chosen
	}
	// Create the resources chosen for creation, with the file's rate.
	for i := range res.People {
		pp := &res.People[i]
		if pp.Action != "create" {
			if pp.Rate != nil && *pp.Rate > 0 && pp.ResourceID != nil {
				res.note(importlog.Inform("rate_not_applied", pp.Name, "the file's rate {rate}/h is not applied to the existing resource; rates stay as they are", "rate", *pp.Rate))
			}
			continue
		}
		name := pp.Name
		if r := []rune(name); len(r) > 200 {
			name = string(r[:200])
		}
		capacity := 8.0
		if hoursPerDay > 0 {
			capacity = hoursPerDay
		}
		if pp.MaxUnits > 0 {
			capacity = math.Min(24, math.Round(capacity*pp.MaxUnits*100)/100)
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO resource (tenant_id, display_name, department, daily_capacity_hours, is_generic)
			VALUES (app.current_tenant(), $1, $2, $3, true) RETURNING id::text`, name, nilIfEmpty(pp.Group), capacity).Scan(&id); err != nil {
			return err
		}
		r, err := getResource(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, a, "resource", id, "create", nil, map[string]any{"resource": r, "source": "import", "project": p.Key}); err != nil {
			return err
		}
		pp.ResourceID, pp.Match = &id, name
		res.ResourcesCreated++
		res.note(importlog.Inform("resource_created", pp.Name, "resource created"))
		if pp.Rate != nil && *pp.Rate > 0 {
			if currency == "" {
				currency = p.Currency
			}
			var rid string
			if err := tx.QueryRow(ctx, `INSERT INTO rate_card (tenant_id, resource_id, cost_rate, currency, valid_during)
				VALUES (app.current_tenant(), $1, round($2::numeric, 2), $3, daterange($4::date, NULL)) RETURNING id::text`,
				id, *pp.Rate, currency, rateFrom).Scan(&rid); err != nil {
				return err
			}
			if err := audit(ctx, tx, a, "rate_card", rid, "create", nil, map[string]any{"resource_id": id, "cost_rate": *pp.Rate, "currency": currency, "valid_from": rateFrom, "source": "import"}); err != nil {
				return err
			}
			res.RatesCreated++
			res.note(importlog.Inform("rate_created", pp.Name, "cost rate {rate} {currency}/h from {from}", "rate", *pp.Rate, "currency", currency, "from", rateFrom))
		}
	}
	for _, pp := range res.People {
		if pp.Action == "skip" {
			res.note(importlog.Warn("person_skipped", pp.Name, "no matching user or resource; {items} item(s) left unassigned", "items", pp.Items))
		}
	}
	// Matched users who are not members would not see their work.
	if opts.AddMembers == nil || *opts.AddMembers {
		seen := map[string]bool{}
		for _, pp := range res.People {
			if pp.UserID == nil || seen[*pp.UserID] {
				continue
			}
			seen[*pp.UserID] = true
			tag, err := tx.Exec(ctx, `INSERT INTO project_member (tenant_id, project_id, user_id, role, added_by)
				VALUES (app.current_tenant(), $1, $2, 'member', $3) ON CONFLICT (project_id, user_id) DO NOTHING`,
				p.ID, *pp.UserID, nilIfEmpty(a.UserID))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				res.MembersAdded++
				res.note(importlog.Inform("member_added", pp.Name, "added to the project team as member"))
			}
		}
	}
	return nil
}

// addAssignment plans a resource's hours on an imported item.
func addAssignment(ctx context.Context, tx pgx.Tx, a Actor, item WorkItem, resourceID string, hours float64) error {
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO assignment (tenant_id, work_item_id, resource_id, planned_hours)
		VALUES (app.current_tenant(), $1, $2, round($3::numeric, 2))
		ON CONFLICT (work_item_id, resource_id) DO UPDATE SET planned_hours = assignment.planned_hours + excluded.planned_hours
		RETURNING id::text`, item.ID, resourceID, max(0, min(hours, 99999999))).Scan(&id); err != nil {
		return err
	}
	return audit(ctx, tx, a, "assignment", id, "create", nil, map[string]any{"work_item": item.Key, "resource_id": resourceID, "planned_hours": hours, "source": "import"})
}

func fmtHours(h float64) string { return fmt.Sprintf("%g", math.Round(h*100)/100) }
