-- 0012_board: board columns per project (FR-409).
--
-- A column shows one work item status; its category (todo, in_progress,
-- done) tells burn-down, sprint close and the backlog which statuses count
-- as finished. A project without rows uses the default columns in code.

CREATE TABLE board_column (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenant(id),
  project_id uuid NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  status     text NOT NULL CHECK (status ~ '^[a-z][a-z0-9_]{0,39}$'),
  name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 60),
  category   text NOT NULL CHECK (category IN ('todo','in_progress','done')),
  position   smallint NOT NULL CHECK (position >= 0),
  wip_limit  smallint CHECK (wip_limit > 0),
  UNIQUE (project_id, status)
);
CREATE INDEX board_column_project_idx ON board_column (project_id, position);

ALTER TABLE board_column ENABLE ROW LEVEL SECURITY;
ALTER TABLE board_column FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON board_column
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
