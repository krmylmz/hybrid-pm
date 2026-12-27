# ADR 0055: Portfolio, program and project managers; approval rules

Status: accepted (2026-12-27)

## Context
Approvals were wired to roles: time to the project managers, overtime to them
or to admins and the PMO, billings and the month close to admins and the PMO;
budgets needed no approval. Portfolios and programs had an owner who could do
nothing. The owner of the product asked for assignable portfolio, program and
project managers, and for every approval step to be given to them per project.

Two flaws of the old wiring: overtime was announced to project managers who
could not approve it, and an approval permission alone (time, billing) did not
work without "all projects".

## Decision
- **Managers.** `portfolio.owner_id` is the manager of the portfolio or
  program. They have the rights of a project manager in every project below
  it (nested programs included), without being on its team, and none elsewhere. Project managers stay project members with role
  `pm`, on any number of projects, and edit only those.
- **Rules.** `approval_rule`: per step, the levels that decide it. A project's
  own rule wins over the organization's default, which wins over the built-in
  one. Steps: `time`, `overtime`, `budget_define`, `budget_increase`,
  `budget_decrease`, `billing`, `period`. Levels: `pm`, `program` and
  `portfolio` (manager of the nearest one above the project) and `pmo` (the
  holders of the step's permission). **Any one of them is enough.**
- Holders of a step's permission (`time.approve_all`, `overtime.approve`,
  `budget.approve`, `billing.approve`, `period.close`) may decide it in every
  project, also without seeing the project otherwise. If nobody on the chosen
  levels can decide, the step goes to them, so nothing gets stuck.
- `app.can_decide(project, user, step)` is the single answer to "may they".
- Built-in defaults keep what was: time, overtime and budgets go to the
  project managers; billings and the month close to the permission holders.
  `time_policy.overtime_approval = admin_pmo` became an organization rule.
- **Budget changes.** Whoever may decide the step changes the line at once; so
  does a program or portfolio manager when the step is left to the project manager.
  Otherwise the change is stored as `budget_change` and answered with 202; the
  budget stays as it is until someone approves. One waiting change per line.
  Label and note need no approval; another currency counts as an increase.
- **Month close per project.** `project_period` closes an ended month for one
  project. The organization's close stays and covers all projects. Reopening
  needs `period.reopen` and a reason in both.
- Rules are edited with `approvals.manage` (admin and PMO by default). When a
  step goes to the program or portfolio manager, only `portfolios.manage`
  moves the project elsewhere: a project manager must not pick their approver.
- **Inbox.** İşlerim > Onaylar shows time, budget changes and due billings;
  approvers are notified (`budget_requested`, `billing_due`).

- A project manager cannot block the project's program or portfolio manager;
  only `portfolios.manage` can.

## Consequences
- No sequential chain (first the project, then the portfolio manager) and no
  amount limits; both can be added to `approval_rule` later.
- Leave has no approval step, and a trip is still accepted by its traveller.
- Self-approval of time stays with `time.self_approve`.
