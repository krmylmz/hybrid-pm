-- Assertions for migrations/0023_time_period_close.sql: a closed month locks
-- its time entries (in and out), months are first days, tenant isolation.

\set ON_ERROR_STOP 1

INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '99999999-0023-0000-0000-000000000001', tenant_id, id, 'task', 9023, 'w9023', 'Period' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO time_entry (id, tenant_id, resource_id, work_item_id, entry_date, hours)
VALUES ('99999999-0023-0000-0000-000000000002', '11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333',
        '99999999-0023-0000-0000-000000000001', '2025-03-10', 2),
       ('99999999-0023-0000-0000-000000000003', '11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333',
        '99999999-0023-0000-0000-000000000001', '2025-04-10', 2);
INSERT INTO time_period (tenant_id, month, closed_at) VALUES ('11111111-1111-1111-1111-111111111111', '2025-03-01', now());
INSERT INTO time_policy (tenant_id, auto_close_day) VALUES ('11111111-1111-1111-1111-111111111111', 3);

DO $$ BEGIN
  BEGIN
    UPDATE time_entry SET hours = 3 WHERE id = '99999999-0023-0000-0000-000000000002';
    RAISE EXCEPTION 'closed month: update allowed';
  EXCEPTION WHEN SQLSTATE 'HP001' THEN NULL;
  END;
  BEGIN
    DELETE FROM time_entry WHERE id = '99999999-0023-0000-0000-000000000002';
    RAISE EXCEPTION 'closed month: delete allowed';
  EXCEPTION WHEN SQLSTATE 'HP001' THEN NULL;
  END;
  BEGIN
    UPDATE time_entry SET entry_date = '2025-03-11' WHERE id = '99999999-0023-0000-0000-000000000003';
    RAISE EXCEPTION 'closed month: moving an entry in allowed';
  EXCEPTION WHEN SQLSTATE 'HP001' THEN NULL;
  END;
  BEGIN
    INSERT INTO time_entry (tenant_id, resource_id, work_item_id, entry_date, hours)
    VALUES ('11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333',
            '99999999-0023-0000-0000-000000000001', '2025-03-31', 1);
    RAISE EXCEPTION 'closed month: insert allowed';
  EXCEPTION WHEN SQLSTATE 'HP001' THEN NULL;
  END;
  BEGIN
    INSERT INTO time_period (tenant_id, month, closed_at) VALUES ('11111111-1111-1111-1111-111111111111', '2025-05-02', now());
    RAISE EXCEPTION 'time_period: month not a first day allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO time_period (tenant_id, month, closed, closed_at) VALUES ('11111111-1111-1111-1111-111111111111', '2025-06-01', false, now());
    RAISE EXCEPTION 'time_period: open without a reopen allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE time_policy SET auto_close_day = 31;
    RAISE EXCEPTION 'time_policy: day 31 allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  -- Open months still change; reopening unlocks.
  UPDATE time_entry SET hours = 5 WHERE id = '99999999-0023-0000-0000-000000000003';
  UPDATE time_period SET closed = false, reopened_at = now() WHERE month = '2025-03-01';
  UPDATE time_entry SET hours = 3 WHERE id = '99999999-0023-0000-0000-000000000002';
END $$;

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM time_period) <> 0 THEN RAISE EXCEPTION 'RLS: beta sees acme time periods'; END IF;
  IF (SELECT count(*) FROM time_policy) <> 0 THEN RAISE EXCEPTION 'RLS: beta sees acme time policy'; END IF;
END $$;
COMMIT;
RESET ROLE;

DELETE FROM time_entry WHERE work_item_id = '99999999-0023-0000-0000-000000000001';
DELETE FROM time_period WHERE tenant_id = '11111111-1111-1111-1111-111111111111';
DELETE FROM time_policy WHERE tenant_id = '11111111-1111-1111-1111-111111111111';
DELETE FROM work_item WHERE id = '99999999-0023-0000-0000-000000000001';

\echo 'sql tests 0023: all passed'
