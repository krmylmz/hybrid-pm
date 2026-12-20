-- Assertions for migrations/0026_custom_roles.sql and 0027_billing_template.sql:
-- roles and project blocks stay in their tenant, a user's role must be
-- one of their own tenant's, and app.project_visible honours blocks.

\set ON_ERROR_STOP 1

-- A beta user cannot hold an acme-only role.
INSERT INTO app_role (tenant_id, key, name, permissions) VALUES
  ('11111111-1111-1111-1111-111111111111', 'auditor', 'Auditor', ARRAY['screen.reports']);
DO $$ BEGIN
  BEGIN
    UPDATE app_user SET role = 'auditor' WHERE id = '55555555-5555-5555-5555-555555555555';
    RAISE EXCEPTION 'app_user: role of another tenant accepted';
  EXCEPTION WHEN foreign_key_violation THEN NULL;
  END;
END $$;

-- Visibility: member sees the project; a block hides it; project.all sees all.
INSERT INTO project (id, tenant_id, key, name, currency, reporting_currency) VALUES
  ('26262626-0000-0000-0000-000000000001', '11111111-1111-1111-1111-111111111111', 'RLB', 'Roles', 'TRY', 'TRY');
INSERT INTO app_user (id, tenant_id, email, display_name, role) VALUES
  ('26262626-0000-0000-0000-0000000000a1', '11111111-1111-1111-1111-111111111111', 'm26@acme.test', 'M', 'member'),
  ('26262626-0000-0000-0000-0000000000a2', '11111111-1111-1111-1111-111111111111', 'p26@acme.test', 'P', 'pmo');
INSERT INTO project_member (tenant_id, project_id, user_id, role) VALUES
  ('11111111-1111-1111-1111-111111111111', '26262626-0000-0000-0000-000000000001', '26262626-0000-0000-0000-0000000000a1', 'member');

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '11111111-1111-1111-1111-111111111111';
DO $$ BEGIN
  IF NOT app.project_visible('26262626-0000-0000-0000-000000000001', '26262626-0000-0000-0000-0000000000a1') THEN
    RAISE EXCEPTION 'project_visible: member cannot see';
  END IF;
  IF NOT app.project_visible('26262626-0000-0000-0000-000000000001', '26262626-0000-0000-0000-0000000000a2') THEN
    RAISE EXCEPTION 'project_visible: project.all role cannot see';
  END IF;
  IF NOT app.role_has('pmo', 'project.all') OR app.role_has('member', 'project.all') THEN
    RAISE EXCEPTION 'role_has wrong';
  END IF;
END $$;
INSERT INTO project_block (tenant_id, project_id, user_id) VALUES
  ('11111111-1111-1111-1111-111111111111', '26262626-0000-0000-0000-000000000001', '26262626-0000-0000-0000-0000000000a1'),
  ('11111111-1111-1111-1111-111111111111', '26262626-0000-0000-0000-000000000001', '26262626-0000-0000-0000-0000000000a2');
DO $$ BEGIN
  IF app.project_visible('26262626-0000-0000-0000-000000000001', '26262626-0000-0000-0000-0000000000a1')
     OR app.project_visible('26262626-0000-0000-0000-000000000001', '26262626-0000-0000-0000-0000000000a2') THEN
    RAISE EXCEPTION 'project_visible: block ignored';
  END IF;
END $$;
COMMIT;

-- Beta sees none of acme's roles, blocks or templates.
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM app_role WHERE key = 'auditor') THEN RAISE EXCEPTION 'RLS: beta sees acme roles'; END IF;
  IF EXISTS (SELECT 1 FROM project_block) THEN RAISE EXCEPTION 'RLS: beta sees acme blocks'; END IF;
  BEGIN
    INSERT INTO billing_template (tenant_id, name, lines) VALUES ('11111111-1111-1111-1111-111111111111', 'x', '[{}]');
    RAISE EXCEPTION 'RLS: cross-tenant template insert allowed';
  EXCEPTION WHEN insufficient_privilege THEN NULL;
  END;
END $$;
COMMIT;
RESET ROLE;

DO $$ BEGIN
  BEGIN
    INSERT INTO billing_template (tenant_id, name, lines) VALUES ('11111111-1111-1111-1111-111111111111', 'empty', '[]');
    RAISE EXCEPTION 'billing_template: empty lines allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

DELETE FROM project_block;
DELETE FROM project_member WHERE project_id = '26262626-0000-0000-0000-000000000001';
DELETE FROM project WHERE id = '26262626-0000-0000-0000-000000000001';
DELETE FROM app_user WHERE id IN ('26262626-0000-0000-0000-0000000000a1', '26262626-0000-0000-0000-0000000000a2');
DELETE FROM app_role WHERE key = 'auditor';

\echo 'sql tests 0026: all passed'
