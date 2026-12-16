-- 0021_progress_history: percent complete over time (FR-607, FR-805,
-- ADR 0041). One row per work item and UTC day with the item's reported
-- percent and status at the end of that day, written by a trigger on every
-- change, so earned value has a history and the S-curve an EV line.

CREATE TABLE progress_snapshot (
  tenant_id        uuid NOT NULL REFERENCES tenant(id),
  work_item_id     uuid NOT NULL REFERENCES work_item(id) ON DELETE CASCADE,
  day              date NOT NULL,
  percent_complete smallint CHECK (percent_complete BETWEEN 0 AND 100),
  status           text NOT NULL,
  PRIMARY KEY (work_item_id, day)
);

CREATE FUNCTION app.snapshot_progress() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' AND NEW.percent_complete IS NOT DISTINCT FROM OLD.percent_complete
     AND NEW.status = OLD.status THEN
    RETURN NEW;
  END IF;
  INSERT INTO progress_snapshot (tenant_id, work_item_id, day, percent_complete, status)
  VALUES (NEW.tenant_id, NEW.id, (now() AT TIME ZONE 'UTC')::date, NEW.percent_complete, NEW.status)
  ON CONFLICT (work_item_id, day) DO UPDATE
    SET percent_complete = EXCLUDED.percent_complete, status = EXCLUDED.status;
  RETURN NEW;
END $$;
CREATE TRIGGER work_item_progress AFTER INSERT OR UPDATE OF percent_complete, status ON work_item
  FOR EACH ROW EXECUTE FUNCTION app.snapshot_progress();

-- History so far from the audit log (each day's last write), then today's
-- state for items the log does not cover. RLS is lifted for this
-- transaction only, as in 0004.
ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;
ALTER TABLE work_item NO FORCE ROW LEVEL SECURITY;
INSERT INTO progress_snapshot (tenant_id, work_item_id, day, percent_complete, status)
SELECT DISTINCT ON (l.entity_id, (l.at AT TIME ZONE 'UTC')::date)
  l.tenant_id, l.entity_id, (l.at AT TIME ZONE 'UTC')::date,
  CASE WHEN jsonb_typeof(l.after -> 'percent_complete') = 'number' THEN (l.after ->> 'percent_complete')::smallint END,
  l.after ->> 'status'
FROM audit_log l JOIN work_item w ON w.id = l.entity_id
WHERE l.entity = 'work_item' AND l.action IN ('create', 'update') AND l.after ? 'status'
ORDER BY l.entity_id, (l.at AT TIME ZONE 'UTC')::date, l.at DESC, l.id DESC;
INSERT INTO progress_snapshot (tenant_id, work_item_id, day, percent_complete, status)
SELECT tenant_id, id, (now() AT TIME ZONE 'UTC')::date, percent_complete, status FROM work_item
ON CONFLICT (work_item_id, day) DO NOTHING;
ALTER TABLE work_item FORCE ROW LEVEL SECURITY;
ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;

ALTER TABLE progress_snapshot ENABLE ROW LEVEL SECURITY;
ALTER TABLE progress_snapshot FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON progress_snapshot
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
