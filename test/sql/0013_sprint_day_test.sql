-- Assertions for migrations/0013_sprint_day.sql: one row per sprint and day,
-- tenant-isolated.

\set ON_ERROR_STOP 1

INSERT INTO sprint (id, tenant_id, project_id, name, start_date, end_date)
SELECT '99999999-0013-0000-0000-000000000001', tenant_id, id, 'S', '2027-01-04', '2027-01-15'
FROM project WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO sprint_day (tenant_id, sprint_id, day, scope_points)
VALUES ('11111111-1111-1111-1111-111111111111', '99999999-0013-0000-0000-000000000001', '2027-01-04', 10);

DO $$ BEGIN
  BEGIN
    INSERT INTO sprint_day (tenant_id, sprint_id, day)
    VALUES ('11111111-1111-1111-1111-111111111111', '99999999-0013-0000-0000-000000000001', '2027-01-04');
    RAISE EXCEPTION 'sprint_day: two rows for one day allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
END $$;

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM sprint_day) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme sprint days';
  END IF;
END $$;
COMMIT;
RESET ROLE;

-- Deleting the sprint removes its days.
DELETE FROM sprint WHERE id = '99999999-0013-0000-0000-000000000001';
DO $$ BEGIN
  IF (SELECT count(*) FROM sprint_day) <> 0 THEN
    RAISE EXCEPTION 'sprint_day: not removed with its sprint';
  END IF;
END $$;

\echo 'sql tests 0013: all passed'
