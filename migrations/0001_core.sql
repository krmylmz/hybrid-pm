-- 0001_core: tenants, people, calendars, rates, projects, work items,
-- dependencies, assignments, time entries, budgets, FX and audit log.
--
-- Conventions
--   * Every tenant-owned table has tenant_id and row level security (RLS).
--     The app sets `SET LOCAL app.tenant_id = '<uuid>'` per transaction and
--     connects as a role that does NOT own the tables, so RLS always applies.
--   * Money is numeric(14,2) with an ISO 4217 currency code next to it.
--   * Hours are numeric; story points are a separate field and are never
--     converted to hours (ADR 0004).
--   * Soft delete via deleted_at; hard delete only through the GDPR/KVKK path.

CREATE EXTENSION IF NOT EXISTS ltree;
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE SCHEMA IF NOT EXISTS app;

-- Current tenant from the transaction-local setting; NULL when unset, which
-- makes every RLS policy below match nothing (fail closed).
CREATE FUNCTION app.current_tenant() RETURNS uuid
LANGUAGE sql STABLE AS $$
  SELECT nullif(current_setting('app.tenant_id', true), '')::uuid
$$;

CREATE TABLE tenant (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  slug        text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,62}$'),
  name        text NOT NULL,
  base_currency      char(3) NOT NULL DEFAULT 'TRY',
  reporting_currency char(3) NOT NULL DEFAULT 'USD',
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE app_user (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  email        text NOT NULL,
  display_name text NOT NULL,
  locale       text NOT NULL DEFAULT 'tr',
  time_zone    text NOT NULL DEFAULT 'Europe/Istanbul',
  status       text NOT NULL DEFAULT 'active' CHECK (status IN ('invited','active','disabled')),
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX app_user_email_uq ON app_user (tenant_id, lower(email));

-- Working calendars. A calendar may inherit from a parent (company -> country
-- -> person); exceptions on the child win.
CREATE TABLE calendar (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenant(id),
  parent_id     uuid REFERENCES calendar(id),
  name          text NOT NULL,
  -- ISO weekdays that are working days, 1 = Monday .. 7 = Sunday.
  working_days  smallint[] NOT NULL DEFAULT '{1,2,3,4,5}',
  hours_per_day numeric(4,2) NOT NULL DEFAULT 8 CHECK (hours_per_day > 0 AND hours_per_day <= 24)
);

CREATE TABLE calendar_exception (
  tenant_id   uuid NOT NULL REFERENCES tenant(id),
  calendar_id uuid NOT NULL REFERENCES calendar(id) ON DELETE CASCADE,
  day         date NOT NULL,
  is_working  boolean NOT NULL DEFAULT false,
  hours       numeric(4,2),
  note        text,
  PRIMARY KEY (calendar_id, day)
);

-- A resource is a person (user_id set) or a generic placeholder such as
-- "Senior developer" (user_id NULL, is_generic = true).
CREATE TABLE resource (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            uuid NOT NULL REFERENCES tenant(id),
  user_id              uuid REFERENCES app_user(id),
  display_name         text NOT NULL,
  role_name            text,
  department           text,
  skills               text[] NOT NULL DEFAULT '{}',
  calendar_id          uuid REFERENCES calendar(id),
  daily_capacity_hours numeric(4,2) NOT NULL DEFAULT 8 CHECK (daily_capacity_hours >= 0),
  is_generic           boolean NOT NULL DEFAULT false,
  CHECK (is_generic = (user_id IS NULL))
);
CREATE UNIQUE INDEX resource_user_uq ON resource (tenant_id, user_id) WHERE user_id IS NOT NULL;

-- Cost and bill rates with validity periods. Either per resource or per role.
-- Periods for the same resource (or role) may not overlap.
CREATE TABLE rate_card (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  resource_id  uuid REFERENCES resource(id),
  role_name    text,
  cost_rate    numeric(14,2) NOT NULL CHECK (cost_rate >= 0),
  bill_rate    numeric(14,2) CHECK (bill_rate >= 0),
  currency     char(3) NOT NULL,
  valid_during daterange NOT NULL CHECK (NOT isempty(valid_during)),
  CHECK ((resource_id IS NULL) <> (role_name IS NULL)),
  EXCLUDE USING gist (tenant_id WITH =, resource_id WITH =, valid_during WITH &&)
    WHERE (resource_id IS NOT NULL),
  EXCLUDE USING gist (tenant_id WITH =, role_name WITH =, valid_during WITH &&)
    WHERE (role_name IS NOT NULL)
);

-- Exchange rates are entered manually in the first phases (ADR 0005);
-- `source` leaves room for automatic feeds later.
CREATE TABLE fx_rate (
  tenant_id  uuid NOT NULL REFERENCES tenant(id),
  base       char(3) NOT NULL,
  quote      char(3) NOT NULL,
  rate_date  date NOT NULL,
  rate       numeric(18,8) NOT NULL CHECK (rate > 0),
  source     text NOT NULL DEFAULT 'manual',
  entered_by uuid REFERENCES app_user(id),
  PRIMARY KEY (tenant_id, base, quote, rate_date),
  CHECK (base <> quote)
);

-- Portfolio and program share one table; a program sits under a portfolio.
CREATE TABLE portfolio (
  id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenant(id),
  parent_id uuid REFERENCES portfolio(id),
  kind      text NOT NULL CHECK (kind IN ('portfolio','program')),
  name      text NOT NULL,
  owner_id  uuid REFERENCES app_user(id)
);

CREATE TABLE project (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          uuid NOT NULL REFERENCES tenant(id),
  portfolio_id       uuid REFERENCES portfolio(id),
  key                text NOT NULL CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$'),
  name               text NOT NULL,
  methodology        text NOT NULL DEFAULT 'hybrid' CHECK (methodology IN ('waterfall','agile','hybrid')),
  status             text NOT NULL DEFAULT 'planned' CHECK (status IN ('planned','active','on_hold','closed')),
  health             text CHECK (health IN ('green','amber','red')),
  start_date         date,
  finish_date        date,
  currency           char(3) NOT NULL,
  reporting_currency char(3) NOT NULL,
  calendar_id        uuid REFERENCES calendar(id),
  owner_id           uuid REFERENCES app_user(id),
  customer_name      text,
  settings           jsonb NOT NULL DEFAULT '{}',
  next_item_seq      bigint NOT NULL DEFAULT 1,
  created_at         timestamptz NOT NULL DEFAULT now(),
  archived_at        timestamptz,
  UNIQUE (tenant_id, key),
  CHECK (finish_date IS NULL OR start_date IS NULL OR finish_date >= start_date)
);

CREATE TABLE sprint (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenant(id),
  project_id uuid NOT NULL REFERENCES project(id),
  name       text NOT NULL,
  goal       text,
  start_date date NOT NULL,
  end_date   date NOT NULL,
  state      text NOT NULL DEFAULT 'planned' CHECK (state IN ('planned','active','closed')),
  CHECK (end_date >= start_date)
);

-- One table for every kind of work: phases and tasks (waterfall) and
-- epics, features, stories, subtasks (agile). Views differ, data does not.
CREATE TABLE work_item (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL REFERENCES tenant(id),
  project_id      uuid NOT NULL REFERENCES project(id),
  parent_id       uuid REFERENCES work_item(id),
  item_type       text NOT NULL CHECK (item_type IN
                    ('phase','epic','feature','story','task','subtask','bug','milestone')),
  seq             bigint NOT NULL,          -- human key: <project.key>-<seq>
  path            ltree NOT NULL,           -- materialised hierarchy for fast subtree queries
  sort_order      double precision NOT NULL DEFAULT 0,
  title           text NOT NULL CHECK (length(title) BETWEEN 1 AND 500),
  description     text,
  status          text NOT NULL DEFAULT 'todo',
  priority        smallint NOT NULL DEFAULT 3 CHECK (priority BETWEEN 1 AND 5),
  start_date      date,
  finish_date     date,
  deadline        date,
  constraint_type text NOT NULL DEFAULT 'asap'
                    CHECK (constraint_type IN ('asap','start_no_earlier_than','finish_no_later_than','must_start_on')),
  constraint_date date,
  duration_days   integer CHECK (duration_days >= 0),
  estimate_hours  numeric(10,2) CHECK (estimate_hours >= 0),
  remaining_hours numeric(10,2) CHECK (remaining_hours >= 0),
  story_points    numeric(6,2) CHECK (story_points >= 0),
  sprint_id       uuid REFERENCES sprint(id),
  created_by      uuid REFERENCES app_user(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  deleted_at      timestamptz,
  UNIQUE (project_id, seq),
  CHECK (finish_date IS NULL OR start_date IS NULL OR finish_date >= start_date),
  CHECK (item_type <> 'milestone' OR coalesce(duration_days, 0) = 0),
  CHECK ((constraint_type = 'asap') = (constraint_date IS NULL)),
  CHECK (parent_id IS NULL OR parent_id <> id)
);
CREATE INDEX work_item_project_idx ON work_item (project_id) WHERE deleted_at IS NULL;
CREATE INDEX work_item_parent_idx  ON work_item (parent_id);
CREATE INDEX work_item_path_idx    ON work_item USING gist (path);
CREATE INDEX work_item_sprint_idx  ON work_item (sprint_id) WHERE sprint_id IS NOT NULL;

CREATE TABLE dependency (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenant(id),
  predecessor_id uuid NOT NULL REFERENCES work_item(id) ON DELETE CASCADE,
  successor_id   uuid NOT NULL REFERENCES work_item(id) ON DELETE CASCADE,
  dep_type       char(2) NOT NULL DEFAULT 'FS' CHECK (dep_type IN ('FS','SS','FF','SF')),
  lag_days       integer NOT NULL DEFAULT 0,
  UNIQUE (predecessor_id, successor_id),
  CHECK (predecessor_id <> successor_id)
);
CREATE INDEX dependency_successor_idx ON dependency (successor_id);
-- Cycles are rejected by the scheduling engine before insert (internal/schedule).

CREATE TABLE assignment (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenant(id),
  work_item_id  uuid NOT NULL REFERENCES work_item(id) ON DELETE CASCADE,
  resource_id   uuid NOT NULL REFERENCES resource(id),
  planned_hours numeric(10,2) NOT NULL DEFAULT 0 CHECK (planned_hours >= 0),
  distribution  text NOT NULL DEFAULT 'even' CHECK (distribution IN ('even','front','manual')),
  UNIQUE (work_item_id, resource_id)
);
CREATE INDEX assignment_resource_idx ON assignment (resource_id);

-- Actual effort. Cost is snapshotted at entry time so later rate changes do
-- not rewrite history; revaluation is an explicit operation.
CREATE TABLE time_entry (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenant(id),
  resource_id   uuid NOT NULL REFERENCES resource(id),
  work_item_id  uuid NOT NULL REFERENCES work_item(id),
  entry_date    date NOT NULL,
  hours         numeric(5,2) NOT NULL CHECK (hours > 0 AND hours <= 24),
  activity_type text NOT NULL DEFAULT 'development'
                  CHECK (activity_type IN ('analysis','development','test','meeting','support','other')),
  billable      boolean NOT NULL DEFAULT true,
  overtime      boolean NOT NULL DEFAULT false,
  note          text,
  status        text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','submitted','approved','rejected')),
  cost_rate     numeric(14,2),
  cost_amount   numeric(14,2),
  currency      char(3),
  approved_by   uuid REFERENCES app_user(id),
  approved_at   timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  CHECK ((status = 'approved') = (approved_at IS NOT NULL))
);
CREATE INDEX time_entry_resource_date_idx ON time_entry (resource_id, entry_date);
CREATE INDEX time_entry_item_idx ON time_entry (work_item_id);

CREATE TABLE budget_line (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  project_id   uuid NOT NULL REFERENCES project(id),
  work_item_id uuid REFERENCES work_item(id),   -- e.g. a phase; NULL = whole project
  category     text NOT NULL CHECK (category IN ('labor','expense')),
  label        text NOT NULL,
  amount       numeric(14,2) NOT NULL CHECK (amount >= 0),
  hours        numeric(10,2) CHECK (hours >= 0),
  currency     char(3) NOT NULL,
  revision     integer NOT NULL DEFAULT 1
);

CREATE TABLE audit_log (
  id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tenant_id uuid NOT NULL REFERENCES tenant(id),
  actor_id  uuid,
  entity    text NOT NULL,
  entity_id uuid,
  action    text NOT NULL,
  before    jsonb,
  after     jsonb,
  at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_entity_idx ON audit_log (tenant_id, entity, entity_id);

-- Row level security on every tenant-owned table.
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY[
    'app_user','calendar','calendar_exception','resource','rate_card','fx_rate',
    'portfolio','project','sprint','work_item','dependency','assignment',
    'time_entry','budget_line','audit_log'
  ] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())',
      t);
  END LOOP;
END $$;

-- The audit log is append-only for the application.
CREATE FUNCTION app.reject_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'audit_log is append-only';
END $$;
CREATE TRIGGER audit_log_append_only BEFORE UPDATE OR DELETE ON audit_log
  FOR EACH ROW EXECUTE FUNCTION app.reject_change();
