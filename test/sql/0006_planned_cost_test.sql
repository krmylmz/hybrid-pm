-- Assertions for migrations/0006_planned_cost.sql. Runs after the earlier files
-- (tenant acme, project HPM, work item 8888... from 0005).

\set ON_ERROR_STOP 1

INSERT INTO baseline (id, tenant_id, project_id, name, start_date, finish_date, currency)
SELECT '99999999-9999-9999-9999-999999999990', tenant_id, id, 'Costed', '2027-01-04', '2027-01-08', 'TRY' FROM project WHERE key = 'HPM';
INSERT INTO baseline_item (tenant_id, baseline_id, work_item_id, wbs, title, item_type, is_summary,
  start_date, finish_date, duration_days, planned_hours, planned_cost, direct_cost)
VALUES ('11111111-1111-1111-1111-111111111111', '99999999-9999-9999-9999-999999999990',
        '88888888-8888-8888-8888-888888888888', '1', 'Baselined', 'task', false, '2027-01-04', '2027-01-08', 5, 40, 4000, 4000);

DO $$ BEGIN
  BEGIN
    INSERT INTO baseline (id, tenant_id, project_id, name, start_date, finish_date, currency)
    SELECT '99999999-9999-9999-9999-999999999991', tenant_id, id, 'Negative', '2027-01-04', '2027-01-08', 'TRY' FROM project WHERE key = 'HPM';
    INSERT INTO baseline_item (tenant_id, baseline_id, work_item_id, wbs, title, item_type, is_summary,
      start_date, finish_date, duration_days, planned_cost)
    VALUES ('11111111-1111-1111-1111-111111111111', '99999999-9999-9999-9999-999999999991',
            '88888888-8888-8888-8888-888888888888', '1', 'x', 'task', false, '2027-01-04', '2027-01-04', 1, -1);
    RAISE EXCEPTION 'baseline_item: negative planned cost allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE baseline_item SET planned_cost = 1 WHERE baseline_id = '99999999-9999-9999-9999-999999999990';
    RAISE EXCEPTION 'baseline_item: cost update allowed';
  EXCEPTION WHEN raise_exception THEN
    IF SQLERRM <> 'baseline_item is immutable' THEN RAISE; END IF;
  END;
END $$;

DELETE FROM baseline WHERE id = '99999999-9999-9999-9999-999999999990';

\echo 'sql tests 0006: all passed'
