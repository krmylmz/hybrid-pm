-- Assertions for migrations/0005_baseline.sql. Runs after the earlier files
-- (role hpm_test_app, tenants acme and beta, acme project HPM).

\set ON_ERROR_STOP 1

INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '88888888-8888-8888-8888-888888888888', tenant_id, id, 'task', 900, '900', 'Baselined' FROM project WHERE key = 'HPM';
INSERT INTO baseline (id, tenant_id, project_id, name, start_date, finish_date)
SELECT '99999999-9999-9999-9999-999999999999', tenant_id, id, 'Plan', '2027-01-04', '2027-01-08' FROM project WHERE key = 'HPM';
INSERT INTO baseline_item (tenant_id, baseline_id, work_item_id, wbs, title, item_type, is_summary, start_date, finish_date, duration_days)
VALUES ('11111111-1111-1111-1111-111111111111', '99999999-9999-9999-9999-999999999999',
        '88888888-8888-8888-8888-888888888888', '1', 'Baselined', 'task', false, '2027-01-04', '2027-01-08', 5);

DO $$ BEGIN
  BEGIN
    UPDATE baseline_item SET finish_date = '2027-02-01';
    RAISE EXCEPTION 'baseline_item: update allowed';
  EXCEPTION WHEN raise_exception THEN
    IF SQLERRM <> 'baseline_item is immutable' THEN RAISE; END IF;
  END;
  BEGIN
    INSERT INTO baseline (tenant_id, project_id, name, start_date, finish_date)
    SELECT tenant_id, id, 'PLAN', '2027-01-04', '2027-01-08' FROM project WHERE key = 'HPM';
    RAISE EXCEPTION 'baseline: duplicate name (case-insensitive) allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO baseline (tenant_id, project_id, name, start_date, finish_date)
    SELECT tenant_id, id, 'Bad', '2027-01-08', '2027-01-04' FROM project WHERE key = 'HPM';
    RAISE EXCEPTION 'baseline: finish before start allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

-- RLS on both tables.
SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM baseline) + (SELECT count(*) FROM baseline_item) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme baselines';
  END IF;
  BEGIN
    INSERT INTO baseline_item (tenant_id, baseline_id, work_item_id, wbs, title, item_type, is_summary, start_date, finish_date, duration_days)
    VALUES ('11111111-1111-1111-1111-111111111111', '99999999-9999-9999-9999-999999999999',
            '88888888-8888-8888-8888-888888888888', '2', 'x', 'task', false, '2027-01-04', '2027-01-04', 1);
    RAISE EXCEPTION 'RLS: cross-tenant baseline item insert allowed';
  EXCEPTION WHEN insufficient_privilege THEN NULL;
  END;
END $$;
COMMIT;
BEGIN;
SET LOCAL app.tenant_id = '11111111-1111-1111-1111-111111111111';
DO $$ BEGIN
  IF (SELECT count(*) FROM baseline_item) <> 1 THEN
    RAISE EXCEPTION 'RLS: acme cannot see its baseline item';
  END IF;
END $$;
COMMIT;
RESET ROLE;

-- Deleting a baseline removes its items.
DELETE FROM baseline WHERE id = '99999999-9999-9999-9999-999999999999';
DO $$ BEGIN
  IF (SELECT count(*) FROM baseline_item) <> 0 THEN
    RAISE EXCEPTION 'baseline_item: not removed with its baseline';
  END IF;
END $$;

\echo 'sql tests 0005: all passed'
