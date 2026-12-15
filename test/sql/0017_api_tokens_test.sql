-- Assertions for migrations/0017_api_tokens.sql: service account rules,
-- token checks and tenant isolation.

\set ON_ERROR_STOP 1

INSERT INTO app_user (id, tenant_id, email, display_name, role, kind) VALUES
  ('99999999-0017-0000-0000-000000000001', '11111111-1111-1111-1111-111111111111', 'ci@service.invalid', 'CI', 'member', 'service');
INSERT INTO api_token (tenant_id, user_id, name, scope, token_hash, prefix, expires_at) VALUES
  ('11111111-1111-1111-1111-111111111111', '99999999-0017-0000-0000-000000000001', 'ci', 'read', '\x01', 'hpmt_ab', now() + interval '1 day');

DO $$ BEGIN
  BEGIN
    UPDATE app_user SET role = 'admin' WHERE id = '99999999-0017-0000-0000-000000000001';
    RAISE EXCEPTION 'service account: admin role allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE app_user SET password_hash = '$argon2id$x' WHERE id = '99999999-0017-0000-0000-000000000001';
    RAISE EXCEPTION 'service account: password allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO api_token (tenant_id, user_id, name, scope, token_hash, prefix, expires_at) VALUES
      ('11111111-1111-1111-1111-111111111111', '99999999-0017-0000-0000-000000000001', 'x', 'admin', '\x02', 'p', now() + interval '1 day');
    RAISE EXCEPTION 'api_token: unknown scope allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO api_token (tenant_id, user_id, name, scope, token_hash, prefix, expires_at) VALUES
      ('11111111-1111-1111-1111-111111111111', '99999999-0017-0000-0000-000000000001', 'x', 'read', '\x01', 'p', now() + interval '1 day');
    RAISE EXCEPTION 'api_token: duplicate hash allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
END $$;

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM api_token) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme tokens';
  END IF;
END $$;
COMMIT;
RESET ROLE;

DO $$ BEGIN
  IF (SELECT count(*) FROM api_token) <> 1 THEN RAISE EXCEPTION 'api_token: fixture missing'; END IF;
END $$;
DELETE FROM api_token;
DELETE FROM app_user WHERE id = '99999999-0017-0000-0000-000000000001';

\echo 'sql tests 0017: all passed'
