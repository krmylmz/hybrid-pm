-- Assertions for migrations/0030_help_comments.sql: no blank comments,
-- tenant isolation, and comments go with their request.
\set ON_ERROR_STOP on

INSERT INTO app_user (id, tenant_id, email, display_name) VALUES
  ('99999999-0030-0000-0000-000000000009', '11111111-1111-1111-1111-111111111111', 'hc@acme.test', 'Hand');
INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '99999999-0030-0000-0000-000000000001', tenant_id, id, 'task', 9030, 'w9030', 'Stuck' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO help_request (id, tenant_id, project_id, work_item_id, requested_by, message)
SELECT '99999999-0030-0000-0000-000000000002', tenant_id, project_id, id, '99999999-0030-0000-0000-000000000009', 'Help' FROM work_item
WHERE id = '99999999-0030-0000-0000-000000000001';
INSERT INTO help_comment (tenant_id, help_request_id, author_id, body) VALUES
  ('11111111-1111-1111-1111-111111111111', '99999999-0030-0000-0000-000000000002', '99999999-0030-0000-0000-000000000009', 'Any news?');

DO $$ BEGIN
  INSERT INTO help_comment (tenant_id, help_request_id, author_id, body) VALUES
    ('11111111-1111-1111-1111-111111111111', '99999999-0030-0000-0000-000000000002', '99999999-0030-0000-0000-000000000009', '  ');
  RAISE EXCEPTION 'help_comment: blank body allowed';
EXCEPTION WHEN check_violation THEN NULL;
END $$;

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM help_comment) <> 0 THEN RAISE EXCEPTION 'RLS: beta sees acme help comments'; END IF;
END $$;
COMMIT;
RESET ROLE;

DELETE FROM help_request WHERE id = '99999999-0030-0000-0000-000000000002';
DO $$ BEGIN
  IF (SELECT count(*) FROM help_comment) <> 0 THEN RAISE EXCEPTION 'help_comment: left behind after its request'; END IF;
END $$;
DELETE FROM work_item WHERE id = '99999999-0030-0000-0000-000000000001';
DELETE FROM app_user WHERE id = '99999999-0030-0000-0000-000000000009';

\echo 'sql tests 0030: all passed'
