-- 0034_managers_approvals: portfolio and program managers, approval rules
-- per project, budget change requests and project period close (ADR 0055).
--
-- portfolio.owner_id becomes the manager of the portfolio or program: that
-- person sees (read only) every project under it. For each approval step an
-- organization default and, per project, its own rule say who decides:
-- the project's managers, its program manager, its portfolio manager or the
-- holders of the step's organization-wide permission ("pmo").

CREATE INDEX portfolio_owner_idx ON portfolio (owner_id) WHERE owner_id IS NOT NULL;

CREATE TABLE approval_rule (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenant(id),
  project_id uuid REFERENCES project(id) ON DELETE CASCADE, -- NULL = the organization's default
  step       text NOT NULL CHECK (step IN ('time', 'overtime', 'billing', 'budget_define', 'budget_increase', 'budget_decrease', 'period')),
  levels     text[] NOT NULL CHECK (cardinality(levels) BETWEEN 1 AND 4 AND levels <@ ARRAY['pm', 'program', 'portfolio', 'pmo']),
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by uuid REFERENCES app_user(id),
  UNIQUE NULLS NOT DISTINCT (tenant_id, project_id, step)
);

-- A budget change waiting for (or given) a decision. before / after are the
-- line as it was and as it will be; after is what approval writes.
CREATE TABLE budget_change (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenant(id),
  project_id     uuid NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  budget_line_id uuid REFERENCES budget_line(id) ON DELETE SET NULL, -- NULL: a new line (or since deleted)
  step           text NOT NULL CHECK (step IN ('budget_define', 'budget_increase', 'budget_decrease')),
  before         jsonb,
  after          jsonb,
  status         text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'withdrawn')),
  requested_by   uuid REFERENCES app_user(id),
  requested_at   timestamptz NOT NULL DEFAULT now(),
  decided_by     uuid REFERENCES app_user(id),
  decided_at     timestamptz,
  decision_note  text CHECK (decision_note IS NULL OR length(decision_note) <= 2000),
  CHECK (before IS NOT NULL OR after IS NOT NULL),
  CHECK ((status = 'pending') = (decided_at IS NULL))
);
CREATE INDEX budget_change_project_idx ON budget_change (project_id, requested_at DESC);
CREATE UNIQUE INDEX budget_change_pending_idx ON budget_change (budget_line_id) WHERE status = 'pending' AND budget_line_id IS NOT NULL;

-- A month closed for one project; the organization-wide close (time_period)
-- stays and covers every project.
CREATE TABLE project_period (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenant(id),
  project_id    uuid NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  month         date NOT NULL CHECK (month = date_trunc('month', month)::date),
  closed        boolean NOT NULL DEFAULT true,
  closed_at     timestamptz,
  closed_by     uuid REFERENCES app_user(id),
  reopened_at   timestamptz,
  reopened_by   uuid REFERENCES app_user(id),
  reopen_reason text CHECK (reopen_reason IS NULL OR length(reopen_reason) <= 2000),
  UNIQUE (project_id, month),
  CHECK (NOT closed OR closed_at IS NOT NULL),
  CHECK (closed OR reopened_at IS NOT NULL)
);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['approval_rule', 'budget_change', 'project_period'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())', t);
  END LOOP;
END $$;

-- The portfolios and programs a project sits in, nearest first.
CREATE FUNCTION app.project_groups(p uuid) RETURNS TABLE (id uuid, kind text, owner_id uuid, depth integer) LANGUAGE sql STABLE AS $$
  WITH RECURSIVE up AS (
    SELECT f.id, f.kind, f.owner_id, f.parent_id, 1 AS depth FROM project x JOIN portfolio f ON f.id = x.portfolio_id WHERE x.id = p
    UNION ALL
    SELECT f.id, f.kind, f.owner_id, f.parent_id, up.depth + 1 FROM up JOIN portfolio f ON f.id = up.parent_id WHERE up.depth < 50
  )
  SELECT up.id, up.kind, up.owner_id, up.depth FROM up
$$;

-- The project's program or portfolio manager: the nearest group of that
-- kind that has an active one.
CREATE FUNCTION app.project_lead(p uuid, k text) RETURNS uuid LANGUAGE sql STABLE AS $$
  SELECT g.owner_id FROM app.project_groups(p) g JOIN app_user u ON u.id = g.owner_id
  WHERE g.kind = k AND u.status = 'active' ORDER BY g.depth LIMIT 1
$$;

-- Whether a user manages a portfolio or program above the project.
CREATE FUNCTION app.project_overseen(p uuid, u uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT EXISTS (SELECT 1 FROM app.project_groups(p) g WHERE g.owner_id = u)
$$;

CREATE OR REPLACE FUNCTION app.project_visible(p uuid, u uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT NOT EXISTS (SELECT 1 FROM project_block b WHERE b.project_id = p AND b.user_id = u)
     AND (EXISTS (SELECT 1 FROM app_user x JOIN app_role r ON r.tenant_id = x.tenant_id AND r.key = x.role
                  WHERE x.id = u AND 'project.all' = ANY (r.permissions))
          OR EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = p AND m.user_id = u)
          OR app.project_overseen(p, u))
$$;

-- Who decides a step of a project: its own rule, else the organization's
-- default, else the built-in one (what the code did before this migration).
CREATE FUNCTION app.approval_levels(p uuid, s text) RETURNS text[] LANGUAGE sql STABLE AS $$
  SELECT coalesce(
    (SELECT r.levels FROM approval_rule r WHERE r.step = s AND r.project_id = p),
    (SELECT r.levels FROM approval_rule r WHERE r.step = s AND r.project_id IS NULL AND r.tenant_id = app.current_tenant()),
    CASE WHEN s IN ('billing', 'period') THEN ARRAY['pmo'] ELSE ARRAY['pm'] END)
$$;

-- The permission that decides a step in every project, whatever its rule.
CREATE FUNCTION app.approval_permission(s text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE s WHEN 'time' THEN 'time.approve_all' WHEN 'overtime' THEN 'overtime.approve'
    WHEN 'billing' THEN 'billing.approve' WHEN 'period' THEN 'period.close' ELSE 'budget.approve' END
$$;

CREATE FUNCTION app.can_decide(p uuid, u uuid, s text) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT coalesce((
    SELECT app.role_has(x.role, 'data.write') AND NOT app.project_blocked(p, u) AND (
      app.role_has(x.role, app.approval_permission(s))
      OR ('pm' = ANY (l.levels) AND EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = p AND m.user_id = u AND m.role = 'pm'))
      OR ('program' = ANY (l.levels) AND app.project_lead(p, 'program') = u)
      OR ('portfolio' = ANY (l.levels) AND app.project_lead(p, 'portfolio') = u))
    FROM app_user x CROSS JOIN (SELECT app.approval_levels(p, s) AS levels) l
    WHERE x.id = u AND x.status = 'active'), false)
$$;

-- Time of a month closed for the organization or for the entry's project.
CREATE FUNCTION app.time_closed(t uuid, item uuid, d date) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT EXISTS (SELECT 1 FROM time_period p WHERE p.tenant_id = t AND p.month = date_trunc('month', d)::date AND p.closed)
      OR EXISTS (SELECT 1 FROM project_period p JOIN work_item w ON w.project_id = p.project_id
                 WHERE w.id = item AND p.month = date_trunc('month', d)::date AND p.closed)
$$;

CREATE OR REPLACE FUNCTION app.lock_closed_period() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP <> 'INSERT' AND app.time_closed(OLD.tenant_id, OLD.work_item_id, OLD.entry_date) THEN
    RAISE EXCEPTION 'time of % is closed', to_char(OLD.entry_date, 'YYYY-MM') USING ERRCODE = 'HP001';
  END IF;
  IF TG_OP <> 'DELETE' AND app.time_closed(NEW.tenant_id, NEW.work_item_id, NEW.entry_date) THEN
    RAISE EXCEPTION 'time of % is closed', to_char(NEW.entry_date, 'YYYY-MM') USING ERRCODE = 'HP001';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END $$;

ALTER TABLE notification DROP CONSTRAINT notification_kind_check;
ALTER TABLE notification ADD CONSTRAINT notification_kind_check CHECK (kind IN ('mention','assigned','comment','status',
  'time_submitted','time_approved','time_rejected','deadline_soon','milestone_soon','budget_threshold',
  'help_raised','help_taken','help_resolved','help_comment',
  'trip_proposed','trip_accepted','trip_declined','trip_activated','trip_cancelled',
  'budget_requested','budget_approved','budget_rejected','billing_due'));

-- The table owner is subject to RLS too (FORCE), so lift that for the data moves.
ALTER TABLE app_role NO FORCE ROW LEVEL SECURITY;
ALTER TABLE time_policy NO FORCE ROW LEVEL SECURITY;
ALTER TABLE approval_rule NO FORCE ROW LEVEL SECURITY;

-- The overtime approval choice of the time policy becomes a rule.
INSERT INTO approval_rule (tenant_id, step, levels, updated_by)
SELECT tenant_id, 'overtime', ARRAY['pmo'], updated_by FROM time_policy WHERE overtime_approval = 'admin_pmo';

-- Nobody loses a right: who approved all time also approved its overtime
-- unless the policy reserved it, and who managed every project changed
-- every budget.
UPDATE app_role r SET permissions = array_append(permissions, 'overtime.approve')
WHERE 'time.approve_all' = ANY (permissions) AND NOT 'overtime.approve' = ANY (permissions)
  AND NOT EXISTS (SELECT 1 FROM time_policy p WHERE p.tenant_id = r.tenant_id AND p.overtime_approval = 'admin_pmo');
UPDATE app_role SET permissions = array_append(permissions, 'budget.approve')
WHERE 'project.all' = ANY (permissions) AND 'data.write' = ANY (permissions) AND NOT 'budget.approve' = ANY (permissions);
UPDATE app_role SET permissions = array_append(permissions, 'approvals.manage')
WHERE 'portfolios.manage' = ANY (permissions) AND NOT 'approvals.manage' = ANY (permissions);

ALTER TABLE approval_rule FORCE ROW LEVEL SECURITY;
ALTER TABLE time_policy FORCE ROW LEVEL SECURITY;
ALTER TABLE app_role FORCE ROW LEVEL SECURITY;

ALTER TABLE time_policy DROP COLUMN overtime_approval;
