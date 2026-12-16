-- Assertions for migrations/0020_help_requests.sql: one active request per
-- person and item, state checks and tenant isolation.

\set ON_ERROR_STOP 1

INSERT INTO app_user (id, tenant_id, email, display_name) VALUES
  ('99999999-0020-0000-0000-000000000009', '11111111-1111-1111-1111-111111111111', 'h@acme.test', 'Hand');
INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '99999999-0020-0000-0000-000000000001', tenant_id, id, 'task', 9020, 'w9020', 'Stuck' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO help_request (tenant_id, project_id, work_item_id, requested_by, message)
SELECT tenant_id, project_id, id, '99999999-0020-0000-0000-000000000009', 'Help' FROM work_item
WHERE id = '99999999-0020-0000-0000-000000000001';

DO $$ BEGIN
  BEGIN
    INSERT INTO help_request (tenant_id, project_id, work_item_id, requested_by, message)
    SELECT tenant_id, project_id, id, '99999999-0020-0000-0000-000000000009', 'Again' FROM work_item
    WHERE id = '99999999-0020-0000-0000-000000000001';
    RAISE EXCEPTION 'help_request: two active requests allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    UPDATE help_request SET status = 'in_progress' WHERE work_item_id = '99999999-0020-0000-0000-000000000001';
    RAISE EXCEPTION 'help_request: in progress without a helper allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE help_request SET status = 'resolved' WHERE work_item_id = '99999999-0020-0000-0000-000000000001';
    RAISE EXCEPTION 'help_request: closed without closed_at allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE help_request SET urgency = 'panic' WHERE work_item_id = '99999999-0020-0000-0000-000000000001';
    RAISE EXCEPTION 'help_request: unknown urgency allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM help_request) <> 0 THEN RAISE EXCEPTION 'RLS: beta sees acme help requests'; END IF;
END $$;
COMMIT;
RESET ROLE;

DELETE FROM help_request WHERE work_item_id = '99999999-0020-0000-0000-000000000001';
DELETE FROM work_item WHERE id = '99999999-0020-0000-0000-000000000001';
DELETE FROM app_user WHERE id = '99999999-0020-0000-0000-000000000009';

\echo 'sql tests 0020: all passed'
