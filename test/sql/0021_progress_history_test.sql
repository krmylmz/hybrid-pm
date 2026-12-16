-- Assertions for migrations/0021_progress_history.sql: the trigger keeps one
-- snapshot per item and day with the latest values; RLS.

\set ON_ERROR_STOP 1

INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '99999999-0021-0000-0000-000000000001', tenant_id, id, 'task', 9021, 'w9021', 'Progress' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
UPDATE work_item SET percent_complete = 30 WHERE id = '99999999-0021-0000-0000-000000000001';
UPDATE work_item SET percent_complete = 60, status = 'in_progress' WHERE id = '99999999-0021-0000-0000-000000000001';
UPDATE work_item SET title = 'Renamed' WHERE id = '99999999-0021-0000-0000-000000000001';

DO $$ BEGIN
  IF (SELECT count(*) FROM progress_snapshot WHERE work_item_id = '99999999-0021-0000-0000-000000000001') <> 1 THEN
    RAISE EXCEPTION 'progress_snapshot: want one row per day';
  END IF;
  IF (SELECT percent_complete FROM progress_snapshot WHERE work_item_id = '99999999-0021-0000-0000-000000000001') <> 60
     OR (SELECT status FROM progress_snapshot WHERE work_item_id = '99999999-0021-0000-0000-000000000001') <> 'in_progress' THEN
    RAISE EXCEPTION 'progress_snapshot: latest values not kept';
  END IF;
END $$;

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM progress_snapshot WHERE work_item_id = '99999999-0021-0000-0000-000000000001') <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme progress';
  END IF;
END $$;
COMMIT;
RESET ROLE;

DELETE FROM work_item WHERE id = '99999999-0021-0000-0000-000000000001';

\echo 'sql tests 0021: all passed'
