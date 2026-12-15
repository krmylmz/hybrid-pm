-- Assertions for migrations/0004_project_member.sql. Runs after the earlier
-- files (role hpm_test_app, tenants acme and beta, acme project HPM).

\set ON_ERROR_STOP 1

INSERT INTO app_user (id, tenant_id, email, display_name) VALUES
  ('77777777-7777-7777-7777-777777777777', '11111111-1111-1111-1111-111111111111', 'pm@acme.test', 'PM');

INSERT INTO project_member (tenant_id, project_id, user_id, role)
SELECT tenant_id, id, '77777777-7777-7777-7777-777777777777', 'pm' FROM project WHERE key = 'HPM';

DO $$ BEGIN
  BEGIN
    UPDATE project_member SET role = 'owner' WHERE user_id = '77777777-7777-7777-7777-777777777777';
    RAISE EXCEPTION 'project_member: unknown role accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO project_member (tenant_id, project_id, user_id, role)
    SELECT tenant_id, id, '77777777-7777-7777-7777-777777777777', 'member' FROM project WHERE key = 'HPM';
    RAISE EXCEPTION 'project_member: duplicate membership accepted';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
END $$;

-- RLS: another tenant cannot see or create acme memberships.
SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM project_member) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme project members';
  END IF;
  BEGIN
    INSERT INTO project_member (tenant_id, project_id, user_id, role) VALUES
      ('11111111-1111-1111-1111-111111111111', gen_random_uuid(), '77777777-7777-7777-7777-777777777777', 'pm');
    RAISE EXCEPTION 'RLS: cross-tenant member insert allowed';
  EXCEPTION WHEN insufficient_privilege THEN NULL;
  END;
END $$;
COMMIT;
BEGIN;
SET LOCAL app.tenant_id = '11111111-1111-1111-1111-111111111111';
DO $$ BEGIN
  IF (SELECT count(*) FROM project_member) <> 1 THEN
    RAISE EXCEPTION 'RLS: acme cannot see its project member';
  END IF;
END $$;
COMMIT;
RESET ROLE;

-- Deleting a user removes their memberships.
DELETE FROM app_user WHERE id = '77777777-7777-7777-7777-777777777777';
DO $$ BEGIN
  IF (SELECT count(*) FROM project_member) <> 0 THEN
    RAISE EXCEPTION 'project_member: not removed with its user';
  END IF;
END $$;

\echo 'sql tests 0004: all passed'
