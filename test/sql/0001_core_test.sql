-- Assertions for migrations/0001_core.sql. Run against a fresh database after
-- migrating, as a superuser:  psql -v ON_ERROR_STOP=1 -f test/sql/0001_core_test.sql
-- Each block raises an exception when an expectation fails.

\set ON_ERROR_STOP 1

CREATE ROLE hpm_test_app NOLOGIN;
GRANT USAGE ON SCHEMA app TO hpm_test_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO hpm_test_app;

INSERT INTO tenant (id, slug, name) VALUES
  ('11111111-1111-1111-1111-111111111111', 'acme', 'Acme'),
  ('22222222-2222-2222-2222-222222222222', 'beta', 'Beta');

-- Roles are tenant data (0026_custom_roles); the fixtures use the six classic ones.
INSERT INTO app_role (tenant_id, key, name, permissions)
SELECT t, r, r, CASE WHEN r IN ('admin', 'pmo') THEN ARRAY['project.all', 'data.write'] ELSE '{}' END
FROM unnest(ARRAY['11111111-1111-1111-1111-111111111111', '22222222-2222-2222-2222-222222222222']::uuid[]) t
CROSS JOIN unnest(ARRAY['admin', 'pmo', 'pm', 'member', 'viewer', 'guest']) r;

-- RLS: without a tenant the app role sees nothing; with one it sees only its rows;
-- it cannot write rows for another tenant.
SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '11111111-1111-1111-1111-111111111111';
INSERT INTO project (tenant_id, key, name, currency, reporting_currency)
VALUES ('11111111-1111-1111-1111-111111111111', 'HPM', 'Hybrid PM', 'TRY', 'USD');
COMMIT;

DO $$ BEGIN
  IF (SELECT count(*) FROM project) <> 0 THEN
    RAISE EXCEPTION 'RLS: rows visible without app.tenant_id';
  END IF;
END $$;

BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM project) <> 0 THEN
    RAISE EXCEPTION 'RLS: tenant beta sees tenant acme rows';
  END IF;
  BEGIN
    INSERT INTO project (tenant_id, key, name, currency, reporting_currency)
    VALUES ('11111111-1111-1111-1111-111111111111', 'X1', 'x', 'TRY', 'USD');
    RAISE EXCEPTION 'RLS: cross-tenant insert was allowed';
  EXCEPTION WHEN insufficient_privilege THEN NULL;
  END;
END $$;
COMMIT;

BEGIN;
SET LOCAL app.tenant_id = '11111111-1111-1111-1111-111111111111';
DO $$ BEGIN
  IF (SELECT count(*) FROM project) <> 1 THEN
    RAISE EXCEPTION 'RLS: tenant acme cannot see its own project';
  END IF;
END $$;
COMMIT;
RESET ROLE;

-- Rate cards: periods for the same resource must not overlap.
INSERT INTO resource (id, tenant_id, display_name, is_generic)
VALUES ('33333333-3333-3333-3333-333333333333', '11111111-1111-1111-1111-111111111111', 'Senior developer', true);
INSERT INTO rate_card (tenant_id, resource_id, cost_rate, currency, valid_during)
VALUES ('11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333', 100, 'TRY', '[2027-01-01,2027-07-01)');
DO $$ BEGIN
  BEGIN
    INSERT INTO rate_card (tenant_id, resource_id, cost_rate, currency, valid_during)
    VALUES ('11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333', 120, 'TRY', '[2027-06-01,2028-01-01)');
    RAISE EXCEPTION 'rate_card: overlapping period was allowed';
  EXCEPTION WHEN exclusion_violation THEN NULL;
  END;
  -- Adjacent period is fine.
  INSERT INTO rate_card (tenant_id, resource_id, cost_rate, currency, valid_during)
  VALUES ('11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333', 120, 'TRY', '[2027-07-01,2028-01-01)');
END $$;

-- Work items: a milestone cannot have a duration.
DO $$ BEGIN
  BEGIN
    INSERT INTO work_item (tenant_id, project_id, item_type, seq, path, title, duration_days)
    SELECT tenant_id, id, 'milestone', 1, '1', 'Go-live', 3 FROM project WHERE key = 'HPM';
    RAISE EXCEPTION 'work_item: milestone with duration was allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

-- Audit log is append-only.
INSERT INTO audit_log (tenant_id, entity, action)
VALUES ('11111111-1111-1111-1111-111111111111', 'project', 'create');
DO $$ BEGIN
  BEGIN
    UPDATE audit_log SET action = 'tampered';
    RAISE EXCEPTION 'audit_log: update was allowed';
  EXCEPTION WHEN raise_exception THEN
    IF SQLERRM NOT LIKE '%append-only%' THEN RAISE; END IF;
  END;
END $$;

\echo 'sql tests: all passed'
