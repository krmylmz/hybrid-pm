-- 0004_project_member: project-level roles (FR-106).
--
-- A user's access to a project comes from their system role (app_user.role)
-- and their role in that project:
--   * system admin and pmo: every project, full control (no row needed);
--   * everyone else: only projects they are a member of, with the project
--     role below; a system viewer or guest stays read-only everywhere.
-- Project roles: pm (manage project, members, scheduling), member (edit
-- work items and links), viewer (read only).

CREATE TABLE project_member (
  tenant_id  uuid NOT NULL REFERENCES tenant(id),
  project_id uuid NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  user_id    uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  role       text NOT NULL CHECK (role IN ('pm','member','viewer')),
  added_by   uuid REFERENCES app_user(id),
  added_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (project_id, user_id)
);
CREATE INDEX project_member_user_idx ON project_member (user_id);

-- Backfill: each existing project's owner becomes its project manager.
-- project has FORCE ROW LEVEL SECURITY, which would hide its rows from a
-- non-superuser owner running this migration without app.tenant_id; lift
-- it for this transaction only.
ALTER TABLE project NO FORCE ROW LEVEL SECURITY;
INSERT INTO project_member (tenant_id, project_id, user_id, role)
SELECT tenant_id, id, owner_id, 'pm' FROM project WHERE owner_id IS NOT NULL;
ALTER TABLE project FORCE ROW LEVEL SECURITY;

ALTER TABLE project_member ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_member FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON project_member
  USING (tenant_id = app.current_tenant())
  WITH CHECK (tenant_id = app.current_tenant());
