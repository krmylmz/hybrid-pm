-- Assertions for migrations/0007_earned_value.sql.

\set ON_ERROR_STOP 1

DO $$ BEGIN
  UPDATE work_item SET percent_complete = 100 WHERE id = '88888888-8888-8888-8888-888888888888';
  UPDATE work_item SET percent_complete = NULL WHERE id = '88888888-8888-8888-8888-888888888888';
  BEGIN
    UPDATE work_item SET percent_complete = 101 WHERE id = '88888888-8888-8888-8888-888888888888';
    RAISE EXCEPTION 'work_item: percent_complete 101 allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

\echo 'sql tests 0007: all passed'
