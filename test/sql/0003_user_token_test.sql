-- Assertions for migrations/0003_user_token.sql. Runs after 0002_auth_test.sql
-- (which creates role hpm_test_app and tenants acme and beta).

\set ON_ERROR_STOP 1

INSERT INTO app_user (id, tenant_id, email, display_name) VALUES
  ('66666666-6666-6666-6666-666666666666', '11111111-1111-1111-1111-111111111111', 'c@acme.test', 'C');

INSERT INTO user_token (tenant_id, user_id, purpose, token_hash, expires_at) VALUES
  ('11111111-1111-1111-1111-111111111111', '66666666-6666-6666-6666-666666666666',
   'password_reset', decode(repeat('cd', 32), 'hex'), now() + interval '1 hour');

DO $$ BEGIN
  BEGIN
    INSERT INTO user_token (tenant_id, user_id, purpose, token_hash, expires_at) VALUES
      ('11111111-1111-1111-1111-111111111111', '66666666-6666-6666-6666-666666666666',
       'magic', decode(repeat('ce', 32), 'hex'), now() + interval '1 hour');
    RAISE EXCEPTION 'user_token: unknown purpose accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO user_token (tenant_id, user_id, purpose, token_hash, expires_at) VALUES
      ('11111111-1111-1111-1111-111111111111', '66666666-6666-6666-6666-666666666666',
       'invite', '\x01', now() + interval '1 hour');
    RAISE EXCEPTION 'user_token: short token hash accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO user_token (tenant_id, user_id, purpose, token_hash, created_at, expires_at) VALUES
      ('11111111-1111-1111-1111-111111111111', '66666666-6666-6666-6666-666666666666',
       'invite', decode(repeat('cf', 32), 'hex'), now(), now() - interval '1 second');
    RAISE EXCEPTION 'user_token: expiry before creation accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

-- RLS: another tenant cannot see or create acme tokens.
SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM user_token) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme tokens';
  END IF;
  BEGIN
    INSERT INTO user_token (tenant_id, user_id, purpose, token_hash, expires_at) VALUES
      ('11111111-1111-1111-1111-111111111111', '66666666-6666-6666-6666-666666666666',
       'password_reset', decode(repeat('d0', 32), 'hex'), now() + interval '1 hour');
    RAISE EXCEPTION 'RLS: cross-tenant token insert allowed';
  EXCEPTION WHEN insufficient_privilege THEN NULL;
  END;
END $$;
COMMIT;
BEGIN;
SET LOCAL app.tenant_id = '11111111-1111-1111-1111-111111111111';
DO $$ BEGIN
  IF (SELECT count(*) FROM user_token) <> 1 THEN
    RAISE EXCEPTION 'RLS: acme cannot see its token';
  END IF;
END $$;
COMMIT;
RESET ROLE;

-- Deleting a user removes their tokens.
DELETE FROM app_user WHERE id = '66666666-6666-6666-6666-666666666666';
DO $$ BEGIN
  IF (SELECT count(*) FROM user_token) <> 0 THEN
    RAISE EXCEPTION 'user_token: not removed with its user';
  END IF;
END $$;

\echo 'sql tests 0003: all passed'
