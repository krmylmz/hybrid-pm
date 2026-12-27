package project

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Approval rules (ADR 0055). Every approval step has an organization default
// and, per project, its own rule: which managers decide it. Any one of them
// is enough.
//
//   - pm: the project's managers
//   - program / portfolio: the manager of the nearest program / portfolio
//     the project sits in
//   - pmo: the holders of the step's permission (StepPermission). They may
//     decide in every project anyway; the level says the step goes to them.
//
// When nobody on the chosen levels can decide, the step goes to the
// permission holders. The SQL function app.can_decide is the one place that
// answers "may this person decide this step here".

const (
	StepTime           = "time"            // submitted time
	StepOvertime       = "overtime"        // submitted time with overtime hours
	StepBilling        = "billing"         // hakediş
	StepBudgetDefine   = "budget_define"   // a new budget line, or what it covers
	StepBudgetIncrease = "budget_increase" // a larger amount
	StepBudgetDecrease = "budget_decrease" // a smaller amount, or a line removed
	StepPeriod         = "period"          // closing a month of the project
)

// ApprovalSteps lists the steps in display order.
var ApprovalSteps = []string{StepTime, StepOvertime, StepBudgetDefine, StepBudgetIncrease, StepBudgetDecrease, StepBilling, StepPeriod}

var approvalLevels = []string{"pm", "program", "portfolio", "pmo"}

// ApprovalRule says who decides one step.
type ApprovalRule struct {
	Step   string   `json:"step"`
	Levels []string `json:"levels"`
	// The rest is per project.
	Inherited bool     `json:"inherited"` // the organization's default applies
	Approvers []string `json:"approvers"` // names, as things stand now
	Fallback  bool     `json:"fallback"`  // nobody on the levels: the permission holders decide
	CanDecide bool     `json:"can_decide"`
}

// ApprovalRules is the organization's default or one project's rules.
type ApprovalRules struct {
	Items   []ApprovalRule `json:"items"`
	CanEdit bool           `json:"can_edit"`
	// Leads of the project's groups (project rules only).
	Program   *string `json:"program_manager"`
	Portfolio *string `json:"portfolio_manager"`
	// PortfolioLocked: a step goes to the program or portfolio manager, so
	// only portfolio definers move the project to another one.
	PortfolioLocked bool `json:"portfolio_locked"`
}

// ApprovalRulesPatch sets steps; null returns a project's step to the default.
type ApprovalRulesPatch struct {
	Rules map[string][]string `json:"rules"`
}

func (in ApprovalRulesPatch) validate() error {
	for step, levels := range in.Rules {
		if !slices.Contains(ApprovalSteps, step) {
			return apperr.Invalid("rules", "unknown step %q", step)
		}
		if levels == nil {
			continue
		}
		if len(levels) == 0 {
			return apperr.Invalid("rules", "%s: choose at least one approver", step)
		}
		for i, l := range levels {
			if !slices.Contains(approvalLevels, l) || slices.Contains(levels[:i], l) {
				return apperr.Invalid("rules", "%s: levels are pm, program, portfolio and pmo, each once", step)
			}
		}
	}
	return nil
}

// canDecide reports whether the actor may decide a step of a project.
func canDecide(ctx context.Context, tx pgx.Tx, a Actor, projectID, step string) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT app.can_decide($1, $2, $3)`, projectID, nilIfEmpty(a.UserID), step).Scan(&ok)
	return ok, err
}

// requireDecide fails unless the actor may decide the step: 404 (what) when
// the project is hidden from them, else 403.
func requireDecide(ctx context.Context, tx pgx.Tx, a Actor, projectID, step, what string) error {
	ok, err := canDecide(ctx, tx, a, projectID, step)
	if err != nil || ok {
		return err
	}
	if err := requireFor(ctx, tx, a, projectID, AccessRead, what); err != nil {
		return err
	}
	return apperr.Forbidden("this project's approval rule gives this step to someone else")
}

// approversOf finds who decides a step of a project for the caller, by name
// and for notifications. Only holders of time.self_approve approve their own
// time, so for time steps the caller is left out unless they are one.
func approversOf(ctx context.Context, tx pgx.Tx, a Actor, projectID, step string) (ProjectApprovers, error) {
	out := ProjectApprovers{Names: []string{}, Step: step}
	if err := tx.QueryRow(ctx, `SELECT key, name FROM project WHERE id = $1`, projectID).Scan(&out.ProjectKey, &out.ProjectName); err != nil {
		return out, err
	}
	skip := ""
	if (step == StepTime || step == StepOvertime) && !a.Can(perm.TimeSelfApprove) {
		skip = a.UserID
	}
	collect := func(q string) error {
		rows, err := tx.Query(ctx, `SELECT u.id::text, u.display_name FROM app_user u
			WHERE u.status = 'active' AND u.kind = 'human' AND app.role_has(u.role, 'data.write')
			  AND NOT app.project_blocked($1, u.id) AND u.id::text <> $3 AND (`+q+`)
			ORDER BY lower(u.display_name), u.id`, projectID, step, skip)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			out.userIDs = append(out.userIDs, id)
			out.Names = append(out.Names, name)
		}
		return rows.Err()
	}
	if err := collect(`EXISTS (SELECT 1 FROM unnest(app.approval_levels($1, $2)) l WHERE CASE l
			WHEN 'pm' THEN EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = $1 AND m.user_id = u.id AND m.role = 'pm')
			WHEN 'pmo' THEN app.role_has(u.role, app.approval_permission($2))
			ELSE app.project_lead($1, l) = u.id END)`); err != nil {
		return out, err
	}
	if len(out.userIDs) == 0 {
		out.Fallback = true
		if err := collect(`app.role_has(u.role, app.approval_permission($2))`); err != nil {
			return out, err
		}
	}
	return out, nil
}

// ApprovalDefaults returns the organization's default rules (everyone reads).
func (s *Service) ApprovalDefaults(ctx context.Context, a Actor) (ApprovalRules, error) {
	out := ApprovalRules{Items: []ApprovalRule{}, CanEdit: a.Can(perm.ApprovalsManage)}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		for _, step := range ApprovalSteps {
			r := ApprovalRule{Step: step, Approvers: []string{}}
			if err := tx.QueryRow(ctx, `SELECT app.approval_levels(NULL, $1)`, step).Scan(&r.Levels); err != nil {
				return err
			}
			out.Items = append(out.Items, r)
		}
		return nil
	})
	return out, err
}

// ProjectApprovalRules returns a project's rules with who they mean today.
func (s *Service) ProjectApprovalRules(ctx context.Context, a Actor, key string) (ApprovalRules, error) {
	var out ApprovalRules
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessRead)
		if err != nil {
			return err
		}
		out, err = projectRules(ctx, tx, a, p)
		return err
	})
	return out, err
}

func projectRules(ctx context.Context, tx pgx.Tx, a Actor, p Project) (ApprovalRules, error) {
	out := ApprovalRules{Items: []ApprovalRule{}, CanEdit: a.Can(perm.ApprovalsManage) && p.ArchivedAt == nil}
	if err := tx.QueryRow(ctx, `SELECT (SELECT display_name FROM app_user WHERE id = app.project_lead($1, 'program')),
			(SELECT display_name FROM app_user WHERE id = app.project_lead($1, 'portfolio'))`, p.ID).Scan(&out.Program, &out.Portfolio); err != nil {
		return out, err
	}
	for _, step := range ApprovalSteps {
		r := ApprovalRule{Step: step}
		if err := tx.QueryRow(ctx, `SELECT app.approval_levels($1, $2),
				NOT EXISTS (SELECT 1 FROM approval_rule WHERE project_id = $1 AND step = $2)`, p.ID, step).Scan(&r.Levels, &r.Inherited); err != nil {
			return out, err
		}
		// Named for anyone, not for the caller's own time.
		ap, err := approversOf(ctx, tx, Actor{TenantID: a.TenantID}, p.ID, step)
		if err != nil {
			return out, err
		}
		r.Approvers, r.Fallback = ap.Names, ap.Fallback
		if r.CanDecide, err = canDecide(ctx, tx, a, p.ID, step); err != nil {
			return out, err
		}
		if slices.Contains(r.Levels, "program") || slices.Contains(r.Levels, "portfolio") {
			out.PortfolioLocked = true
		}
		out.Items = append(out.Items, r)
	}
	return out, nil
}

// checkPortfolioMove: when a step goes to the program or portfolio manager,
// a project manager would choose their own approver by moving the project,
// so only portfolio definers move it.
func checkPortfolioMove(ctx context.Context, tx pgx.Tx, a Actor, projectID string) error {
	if a.Can(perm.PortfoliosManage) {
		return nil
	}
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM unnest($2::text[]) s
		WHERE app.approval_levels($1, s) && ARRAY['program', 'portfolio'])`, projectID, ApprovalSteps).Scan(&locked); err != nil {
		return err
	}
	if locked {
		return apperr.Forbidden("the project's approvals go to its program or portfolio manager; only those who define portfolios can move it")
	}
	return nil
}

// SetApprovalDefaults changes the organization's default rules.
func (s *Service) SetApprovalDefaults(ctx context.Context, a Actor, in ApprovalRulesPatch) (ApprovalRules, error) {
	if err := s.setRules(ctx, a, "", in); err != nil {
		return ApprovalRules{}, err
	}
	return s.ApprovalDefaults(ctx, a)
}

// SetProjectApprovalRules changes a project's own rules.
func (s *Service) SetProjectApprovalRules(ctx context.Context, a Actor, key string, in ApprovalRulesPatch) (ApprovalRules, error) {
	if err := s.setRules(ctx, a, key, in); err != nil {
		return ApprovalRules{}, err
	}
	return s.ProjectApprovalRules(ctx, a, key)
}

func (s *Service) setRules(ctx context.Context, a Actor, key string, in ApprovalRulesPatch) error {
	if !a.Can(perm.ApprovalsManage) {
		return apperr.Forbidden("your role cannot change approval rules")
	}
	if err := in.validate(); err != nil {
		return err
	}
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		projectID := ""
		if key != "" {
			p, err := projectFor(ctx, tx, a, key, AccessRead)
			if err != nil {
				return err
			}
			if err := writableProject(ctx, tx, p.ID); err != nil {
				return err
			}
			projectID = p.ID
		}
		load := func() (map[string][]string, error) {
			out := map[string][]string{}
			for _, step := range ApprovalSteps {
				var l []string
				if err := tx.QueryRow(ctx, `SELECT app.approval_levels($1, $2)`, nilIfEmpty(projectID), step).Scan(&l); err != nil {
					return nil, err
				}
				out[step] = l
			}
			return out, nil
		}
		before, err := load()
		if err != nil {
			return err
		}
		for step, levels := range in.Rules {
			if levels == nil {
				_, err = tx.Exec(ctx, `DELETE FROM approval_rule WHERE step = $1 AND project_id IS NOT DISTINCT FROM $2::uuid`, step, nilIfEmpty(projectID))
			} else {
				_, err = tx.Exec(ctx, `INSERT INTO approval_rule (tenant_id, project_id, step, levels, updated_by)
					VALUES (app.current_tenant(), $1, $2, $3, $4)
					ON CONFLICT (tenant_id, project_id, step) DO UPDATE SET levels = $3, updated_by = $4, updated_at = now()`,
					nilIfEmpty(projectID), step, levels, nilIfEmpty(a.UserID))
			}
			if err != nil {
				return mapDBError(err)
			}
		}
		after, err := load()
		if err != nil {
			return err
		}
		return audit(ctx, tx, a, "approval_rule", projectID, "update", before, after)
	})
}

// BillingDue is a planned billing whose date has come and that the caller
// may approve.
type BillingDue struct {
	ID          string  `json:"id"`
	ProjectKey  string  `json:"project_key"`
	ProjectName string  `json:"project_name"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Percent     float64 `json:"percent"`
	Amount      float64 `json:"amount"`
	Currency    string  `json:"currency"`
	DueDate     string  `json:"due_date"`
}

// PendingBillings lists the due billings the caller may approve, one per
// project: they are approved in order.
func (s *Service) PendingBillings(ctx context.Context, a Actor, now time.Time) ([]BillingDue, error) {
	out := []BillingDue{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT * FROM (SELECT DISTINCT ON (p.id) b.id, p.key, p.name, b.name AS billing, b.kind, b.percent::float8,
				round(c.contract_value * b.percent / 100, 2)::float8, c.currency, to_char(b.due_date, 'YYYY-MM-DD') AS due
			FROM billing b JOIN project p ON p.id = b.project_id JOIN project_contract c ON c.project_id = p.id
			WHERE b.status = 'planned' AND p.archived_at IS NULL AND b.due_date <= $2::date
			ORDER BY p.id, b.due_date, b.seq) x
			WHERE app.can_decide((SELECT id FROM project WHERE key = x.key), $1, 'billing')
			ORDER BY due, key`, nilIfEmpty(a.UserID), now.UTC().Format(time.DateOnly))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b BillingDue
			if err := rows.Scan(&b.ID, &b.ProjectKey, &b.ProjectName, &b.Name, &b.Kind, &b.Percent, &b.Amount, &b.Currency, &b.DueDate); err != nil {
				return err
			}
			out = append(out, b)
		}
		return rows.Err()
	})
	return out, err
}
