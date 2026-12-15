-- 0015_calendars_leave: working calendars become editable (FR-404, ADR 0024):
-- one default calendar per tenant, an optional country for built-in
-- holidays, and personal leave per resource (FR-701 capacity).

ALTER TABLE calendar
  ADD COLUMN is_default boolean NOT NULL DEFAULT false,
  ADD COLUMN country    text CHECK (country ~ '^[A-Z]{2}$'),
  ADD COLUMN created_at timestamptz NOT NULL DEFAULT now(),
  ADD CONSTRAINT calendar_name_ck CHECK (length(btrim(name)) BETWEEN 1 AND 100),
  ADD CONSTRAINT calendar_working_days_ck CHECK (working_days <@ '{1,2,3,4,5,6,7}'::smallint[]),
  ADD CONSTRAINT calendar_parent_ck CHECK (parent_id IS NULL OR parent_id <> id);
CREATE UNIQUE INDEX calendar_default_uq ON calendar (tenant_id) WHERE is_default;
CREATE UNIQUE INDEX calendar_name_uq ON calendar (tenant_id, lower(name));

ALTER TABLE calendar_exception
  ADD CONSTRAINT calendar_exception_hours_ck CHECK (hours IS NULL OR (hours > 0 AND hours <= 24)),
  ADD CONSTRAINT calendar_exception_note_ck CHECK (note IS NULL OR length(note) <= 200);

-- Personal leave: whole days (hours NULL) or part of each day.
CREATE TABLE resource_leave (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenant(id),
  resource_id uuid NOT NULL REFERENCES resource(id) ON DELETE CASCADE,
  start_date  date NOT NULL,
  end_date    date NOT NULL,
  hours       numeric(4,2) CHECK (hours > 0 AND hours <= 24),
  kind        text NOT NULL DEFAULT 'annual' CHECK (kind IN ('annual','sick','training','other')),
  note        text CHECK (note IS NULL OR length(note) <= 200),
  created_by  uuid REFERENCES app_user(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  CHECK (end_date >= start_date),
  CHECK (end_date - start_date <= 366)
);
CREATE INDEX resource_leave_resource_idx ON resource_leave (resource_id, start_date);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['resource_leave'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())',
      t);
  END LOOP;
END $$;
