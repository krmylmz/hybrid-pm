-- 0013_sprint_day: daily sprint snapshots for burn-down / burn-up (FR-803).
--
-- One row per sprint and day (UTC), rewritten whenever the items of the
-- active sprint change that day; days without a row carry the previous one.

CREATE TABLE sprint_day (
  tenant_id       uuid NOT NULL REFERENCES tenant(id),
  sprint_id       uuid NOT NULL REFERENCES sprint(id) ON DELETE CASCADE,
  day             date NOT NULL,
  scope_points    numeric(10,2) NOT NULL DEFAULT 0,
  done_points     numeric(10,2) NOT NULL DEFAULT 0,
  scope_hours     numeric(10,2) NOT NULL DEFAULT 0,
  remaining_hours numeric(10,2) NOT NULL DEFAULT 0,
  scope_items     integer NOT NULL DEFAULT 0,
  done_items      integer NOT NULL DEFAULT 0,
  PRIMARY KEY (sprint_id, day)
);

ALTER TABLE sprint_day ENABLE ROW LEVEL SECURITY;
ALTER TABLE sprint_day FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sprint_day
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
