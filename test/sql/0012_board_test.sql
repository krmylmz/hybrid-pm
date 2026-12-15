-- Assertions for migrations/0012_board.sql: board columns are unique per
-- status and tenant-isolated.

\set ON_ERROR_STOP 1

INSERT INTO board_column (tenant_id, project_id, status, name, category, position, wip_limit)
SELECT tenant_id, id, 'doing', 'Doing', 'in_progress', 1, 3 FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';

DO $$ BEGIN
  BEGIN
    INSERT INTO board_column (tenant_id, project_id, status, name, category, position)
    SELECT tenant_id, id, 'doing', 'Again', 'todo', 2 FROM project
    WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
    RAISE EXCEPTION 'board_column: duplicate status allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO board_column (tenant_id, project_id, status, name, category, position)
    SELECT tenant_id, id, 'x', 'X', 'blocked', 2 FROM project
    WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
    RAISE EXCEPTION 'board_column: unknown category allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE board_column SET wip_limit = 0 WHERE status = 'doing';
    RAISE EXCEPTION 'board_column: zero WIP limit allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

-- RLS: another tenant sees no columns.
SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM board_column) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme board columns';
  END IF;
END $$;
COMMIT;
RESET ROLE;

DELETE FROM board_column WHERE status = 'doing';

\echo 'sql tests 0012: all passed'
