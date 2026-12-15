-- 0005_baseline: project baselines (FR-405).
--
-- A baseline is a named, frozen copy of a project's plan: for every live
-- work item its computed dates, duration, effort and story points at the
-- moment it was taken. A project may keep several; plans are compared
-- against any of them. Items are never changed after capture.

CREATE TABLE baseline (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenant(id),
  project_id  uuid NOT NULL REFERENCES project(id),
  name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
  note        text,
  start_date  date NOT NULL,
  finish_date date NOT NULL,
  created_by  uuid REFERENCES app_user(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  CHECK (finish_date >= start_date)
);
CREATE UNIQUE INDEX baseline_name_uq ON baseline (project_id, lower(name));

CREATE TABLE baseline_item (
  tenant_id      uuid NOT NULL REFERENCES tenant(id),
  baseline_id    uuid NOT NULL REFERENCES baseline(id) ON DELETE CASCADE,
  work_item_id   uuid NOT NULL REFERENCES work_item(id),
  wbs            text NOT NULL,
  title          text NOT NULL,
  item_type      text NOT NULL,
  is_summary     boolean NOT NULL,
  start_date     date NOT NULL,
  finish_date    date NOT NULL,
  duration_days  integer NOT NULL CHECK (duration_days >= 0),
  estimate_hours numeric(10,2),
  story_points   numeric(6,2),
  PRIMARY KEY (baseline_id, work_item_id),
  CHECK (finish_date >= start_date)
);
CREATE INDEX baseline_item_work_item_idx ON baseline_item (work_item_id);

-- Captured rows never change; deleting a whole baseline removes them.
CREATE FUNCTION app.reject_baseline_item_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'baseline_item is immutable';
END $$;
CREATE TRIGGER baseline_item_immutable BEFORE UPDATE ON baseline_item
  FOR EACH ROW EXECUTE FUNCTION app.reject_baseline_item_update();

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['baseline','baseline_item'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())',
      t);
  END LOOP;
END $$;
