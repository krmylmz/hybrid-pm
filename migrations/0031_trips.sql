-- 0031_trips: business trips (ADR 0052).
--
-- A trip belongs to a project (optionally to one of its work items) and has
-- travellers, each with their own dates, estimated costs and answer: the
-- plan is sent to the person, who accepts or declines it, and a project
-- manager then activates it. Active estimates are reserved in the travel
-- budget; actual travel costs are ordinary cost_entry rows (so billing locks
-- and the hakediş comparison see them once) that name their travel heading.

CREATE TABLE trip (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  project_id   uuid NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  work_item_id uuid REFERENCES work_item(id) ON DELETE SET NULL,
  purpose      text NOT NULL CHECK (length(btrim(purpose)) BETWEEN 1 AND 200),
  city         text NOT NULL CHECK (length(btrim(city)) BETWEEN 1 AND 100),
  country      char(2) NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
  note         text CHECK (note IS NULL OR length(note) <= 2000),
  created_by   uuid REFERENCES app_user(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX trip_project_idx ON trip (project_id);

CREATE TABLE trip_traveller (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenant(id),
  trip_id        uuid NOT NULL REFERENCES trip(id) ON DELETE CASCADE,
  resource_id    uuid NOT NULL REFERENCES resource(id),
  start_date     date NOT NULL,
  end_date       date NOT NULL,
  -- draft → pending (sent to the person) → accepted → active → done;
  -- declined goes back to draft with a reason; cancelled ends it.
  status         text NOT NULL DEFAULT 'draft'
                 CHECK (status IN ('draft','pending','accepted','active','done','cancelled')),
  decline_reason text CHECK (decline_reason IS NULL OR length(decline_reason) <= 1000),
  responded_at   timestamptz,
  activated_by   uuid REFERENCES app_user(id),
  activated_at   timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now(),
  CHECK (end_date >= start_date),
  CHECK (end_date - start_date <= 366)
);
CREATE UNIQUE INDEX trip_traveller_uq ON trip_traveller (trip_id, resource_id) WHERE status <> 'cancelled';
CREATE INDEX trip_traveller_resource_idx ON trip_traveller (resource_id, start_date);

-- Estimated costs of one traveller: quantity (nights, days, pieces) x unit amount.
CREATE TABLE trip_cost (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  traveller_id uuid NOT NULL REFERENCES trip_traveller(id) ON DELETE CASCADE,
  kind         text NOT NULL CHECK (kind IN ('ticket','accommodation','per_diem','vehicle','visa','other')),
  quantity     numeric(8,2) NOT NULL DEFAULT 1 CHECK (quantity > 0),
  unit_amount  numeric(14,2) NOT NULL CHECK (unit_amount >= 0),
  currency     char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$')
);
CREATE INDEX trip_cost_traveller_idx ON trip_cost (traveller_id);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['trip', 'trip_traveller', 'trip_cost'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())', t);
  END LOOP;
END $$;

-- Travel headings on budget lines and actual costs. A travel cost entered
-- without one (before this migration, or on the Hakediş tab) counts as "other".
ALTER TABLE budget_line
  ADD COLUMN travel_kind text CHECK (travel_kind IN ('ticket','accommodation','per_diem','vehicle','visa','other')),
  ADD CONSTRAINT budget_line_travel_ck CHECK (travel_kind IS NULL OR category = 'expense');
ALTER TABLE cost_entry
  ADD COLUMN travel_kind text CHECK (travel_kind IN ('ticket','accommodation','per_diem','vehicle','visa','other')),
  ADD COLUMN trip_traveller_id uuid REFERENCES trip_traveller(id),
  ADD CONSTRAINT cost_entry_travel_ck CHECK (category = 'travel' OR (travel_kind IS NULL AND trip_traveller_id IS NULL));
CREATE INDEX cost_entry_traveller_idx ON cost_entry (trip_traveller_id) WHERE trip_traveller_id IS NOT NULL;

-- Travel days (person-days) the project may use; NULL = not limited.
ALTER TABLE project ADD COLUMN travel_days integer CHECK (travel_days BETWEEN 0 AND 100000);

-- Trip notifications: sent to the traveller, answered, activated, called off.
ALTER TABLE notification DROP CONSTRAINT notification_kind_check;
ALTER TABLE notification ADD CONSTRAINT notification_kind_check CHECK (kind IN ('mention','assigned','comment','status',
  'time_rejected','time_submitted','time_approved','deadline_soon','milestone_soon','budget_threshold',
  'help_raised','help_taken','help_resolved','help_comment',
  'trip_proposed','trip_accepted','trip_declined','trip_activated','trip_cancelled'));

-- New permission tab.travel: whoever sees the budget tab sees travel. The
-- table owner is subject to RLS too (FORCE), so lift that for the update.
ALTER TABLE app_role NO FORCE ROW LEVEL SECURITY;
UPDATE app_role SET permissions = array_append(permissions, 'tab.travel')
WHERE 'tab.budget' = ANY (permissions) AND NOT 'tab.travel' = ANY (permissions);
ALTER TABLE app_role FORCE ROW LEVEL SECURITY;
