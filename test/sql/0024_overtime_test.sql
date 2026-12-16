-- Assertions for migrations/0024_overtime.sql: overtime part of an entry
-- and the policy's overtime fields stay in range.

\set ON_ERROR_STOP 1

INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '99999999-0024-0000-0000-000000000001', tenant_id, id, 'task', 9024, 'w9024', 'Overtime' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO time_entry (id, tenant_id, resource_id, work_item_id, entry_date, hours, overtime_hours)
VALUES ('99999999-0024-0000-0000-000000000002', '11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333',
        '99999999-0024-0000-0000-000000000001', '2027-02-10', 4, 1);
INSERT INTO time_policy (tenant_id) VALUES ('11111111-1111-1111-1111-111111111111');

DO $$ BEGIN
  IF (SELECT overtime_rate FROM time_policy WHERE tenant_id = '11111111-1111-1111-1111-111111111111') <> 1
     OR (SELECT overtime_approval FROM time_policy WHERE tenant_id = '11111111-1111-1111-1111-111111111111') <> 'pm' THEN
    RAISE EXCEPTION 'time_policy: overtime defaults';
  END IF;
  BEGIN
    UPDATE time_entry SET overtime_hours = 5 WHERE id = '99999999-0024-0000-0000-000000000002';
    RAISE EXCEPTION 'time_entry: overtime above hours allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE time_entry SET overtime_hours = -1 WHERE id = '99999999-0024-0000-0000-000000000002';
    RAISE EXCEPTION 'time_entry: negative overtime allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE time_policy SET overtime_rate = 0.5;
    RAISE EXCEPTION 'time_policy: multiplier below 1 allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE time_policy SET overtime_approval = 'anyone';
    RAISE EXCEPTION 'time_policy: unknown approval allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE time_policy SET overtime_daily_hours = 0;
    RAISE EXCEPTION 'time_policy: zero-hour day allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

DELETE FROM time_entry WHERE work_item_id = '99999999-0024-0000-0000-000000000001';
DELETE FROM time_policy WHERE tenant_id = '11111111-1111-1111-1111-111111111111';
DELETE FROM work_item WHERE id = '99999999-0024-0000-0000-000000000001';

\echo 'sql tests 0024: all passed'
