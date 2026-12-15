-- Assertions for migrations/0011_sprints.sql: one active sprint per project,
-- state and timestamps agree.

\set ON_ERROR_STOP 1

INSERT INTO sprint (id, tenant_id, project_id, name, start_date, end_date, state, started_at)
SELECT '99999999-0011-0000-0000-000000000001', tenant_id, id, 'S1', '2027-01-04', '2027-01-15', 'active', now()
FROM project WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';

DO $$ BEGIN
  BEGIN
    INSERT INTO sprint (tenant_id, project_id, name, start_date, end_date, state, started_at)
    SELECT tenant_id, id, 'S2', '2027-01-18', '2027-01-29', 'active', now()
    FROM project WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
    RAISE EXCEPTION 'sprint: two active sprints allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO sprint (tenant_id, project_id, name, start_date, end_date, state)
    SELECT tenant_id, id, 'S3', '2027-01-18', '2027-01-29', 'closed'
    FROM project WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
    RAISE EXCEPTION 'sprint: closed without closed_at allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO sprint (tenant_id, project_id, name, start_date, end_date)
    SELECT tenant_id, id, ' ', '2027-01-18', '2027-01-29'
    FROM project WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
    RAISE EXCEPTION 'sprint: blank name allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

DELETE FROM sprint WHERE id = '99999999-0011-0000-0000-000000000001';

\echo 'sql tests 0011: all passed'
