-- Assertions for migrations/0002_auth.sql. Runs after 0001_core_test.sql
-- (which creates role hpm_test_app and tenants acme and beta).

\set ON_ERROR_STOP 1

-- Guard for the rule "every tenant-owned table has RLS (ENABLE + FORCE)":
-- any table with a tenant_id column must have both flags and a policy.
DO $$
DECLARE bad text;
BEGIN
  SELECT string_agg(c.relname, ', ') INTO bad
  FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = 'public'
  JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped
  WHERE c.relkind = 'r'
    AND (NOT c.relrowsecurity OR NOT c.relforcerowsecurity
         OR NOT EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'tables with tenant_id but without forced RLS: %', bad;
  END IF;
END $$;

INSERT INTO app_user (id, tenant_id, email, display_name, role, password_hash) VALUES
  ('44444444-4444-4444-4444-444444444444', '11111111-1111-1111-1111-111111111111', 'a@acme.test', 'A', 'admin', '$argon2id$x'),
  ('55555555-5555-5555-5555-555555555555', '22222222-2222-2222-2222-222222222222', 'b@beta.test', 'B', 'member', NULL);

-- Unknown roles are refused (a role must exist in the user's tenant).
DO $$ BEGIN
  BEGIN
    UPDATE app_user SET role = 'superuser' WHERE email = 'a@acme.test';
    RAISE EXCEPTION 'app_user: unknown role accepted';
  EXCEPTION WHEN foreign_key_violation THEN NULL;
  END;
END $$;

INSERT INTO user_session (tenant_id, user_id, token_hash, expires_at) VALUES
  ('11111111-1111-1111-1111-111111111111', '44444444-4444-4444-4444-444444444444',
   decode(repeat('ab', 32), 'hex'), now() + interval '1 day');

-- Token hashes are exactly 32 bytes (sha256).
DO $$ BEGIN
  BEGIN
    INSERT INTO user_session (tenant_id, user_id, token_hash, expires_at) VALUES
      ('11111111-1111-1111-1111-111111111111', '44444444-4444-4444-4444-444444444444',
       '\x01', now() + interval '1 day');
    RAISE EXCEPTION 'user_session: short token hash accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

-- RLS on sessions: another tenant cannot see or create acme sessions.
SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM user_session) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme sessions';
  END IF;
  IF (SELECT count(*) FROM app_user) <> 1 THEN
    RAISE EXCEPTION 'RLS: beta sees acme users';
  END IF;
  BEGIN
    INSERT INTO user_session (tenant_id, user_id, token_hash, expires_at) VALUES
      ('11111111-1111-1111-1111-111111111111', '44444444-4444-4444-4444-444444444444',
       decode(repeat('cd', 32), 'hex'), now() + interval '1 day');
    RAISE EXCEPTION 'RLS: cross-tenant session insert was allowed';
  EXCEPTION WHEN insufficient_privilege THEN NULL;
  END;
END $$;
COMMIT;

BEGIN;
SET LOCAL app.tenant_id = '11111111-1111-1111-1111-111111111111';
DO $$ BEGIN
  IF (SELECT count(*) FROM user_session) <> 1 THEN
    RAISE EXCEPTION 'RLS: acme cannot see its own session';
  END IF;
END $$;
COMMIT;
RESET ROLE;

-- Deleting a user removes their sessions.
DELETE FROM app_user WHERE id = '44444444-4444-4444-4444-444444444444';
DO $$ BEGIN
  IF (SELECT count(*) FROM user_session) <> 0 THEN
    RAISE EXCEPTION 'user_session: not removed with its user';
  END IF;
END $$;

\echo 'sql tests 0002: all passed'
