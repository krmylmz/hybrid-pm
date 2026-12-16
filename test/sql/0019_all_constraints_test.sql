-- Assertions for migrations/0019_all_constraints.sql: the eight MS Project
-- constraint types; asap and alap carry no date, the others need one.

\set ON_ERROR_STOP 1

DO $$
DECLARE wi uuid;
BEGIN
  SELECT id INTO wi FROM work_item WHERE tenant_id = '11111111-1111-1111-1111-111111111111' LIMIT 1;
  IF wi IS NULL THEN RAISE EXCEPTION 'no work item to test with'; END IF;
  UPDATE work_item SET constraint_type = 'alap', constraint_date = NULL WHERE id = wi;
  UPDATE work_item SET constraint_type = 'must_finish_on', constraint_date = '2027-01-08' WHERE id = wi;
  UPDATE work_item SET constraint_type = 'start_no_later_than', constraint_date = '2027-01-08' WHERE id = wi;
  UPDATE work_item SET constraint_type = 'finish_no_earlier_than', constraint_date = '2027-01-08' WHERE id = wi;
  BEGIN
    UPDATE work_item SET constraint_type = 'alap', constraint_date = '2027-01-08' WHERE id = wi;
    RAISE EXCEPTION 'work_item: alap with a date allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE work_item SET constraint_type = 'must_finish_on', constraint_date = NULL WHERE id = wi;
    RAISE EXCEPTION 'work_item: must_finish_on without a date allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE work_item SET constraint_type = 'as_soon_as', constraint_date = NULL WHERE id = wi;
    RAISE EXCEPTION 'work_item: unknown constraint type allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  UPDATE work_item SET constraint_type = 'asap', constraint_date = NULL WHERE id = wi;
END $$;

\echo 'sql tests 0019: all passed'
