-- Assertions for migrations/0014_collaboration.sql: checks and RLS on
-- comments, attachments and checklists.

\set ON_ERROR_STOP 1

INSERT INTO app_user (id, tenant_id, email, display_name) VALUES
  ('99999999-0014-0000-0000-000000000009', '11111111-1111-1111-1111-111111111111', 'c@acme.test', 'Commenter');
INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '99999999-0014-0000-0000-000000000001', tenant_id, id, 'task', 9014, 'w9014', 'Collab' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO comment (tenant_id, work_item_id, author_id, body)
VALUES ('11111111-1111-1111-1111-111111111111', '99999999-0014-0000-0000-000000000001', '99999999-0014-0000-0000-000000000009', 'Hello');
INSERT INTO attachment (id, tenant_id, work_item_id, file_name, content_type, size_bytes, sha256)
VALUES ('99999999-0014-0000-0000-000000000002', '11111111-1111-1111-1111-111111111111', '99999999-0014-0000-0000-000000000001', 'a.txt', 'text/plain', 2, 'x');
INSERT INTO attachment_blob (attachment_id, tenant_id, data)
VALUES ('99999999-0014-0000-0000-000000000002', '11111111-1111-1111-1111-111111111111', '\x6869');
INSERT INTO checklist_item (tenant_id, work_item_id, kind, text)
VALUES ('11111111-1111-1111-1111-111111111111', '99999999-0014-0000-0000-000000000001', 'acceptance', 'Works');

DO $$ BEGIN
  BEGIN
    INSERT INTO comment (tenant_id, work_item_id, author_id, body)
    VALUES ('11111111-1111-1111-1111-111111111111', '99999999-0014-0000-0000-000000000001', '99999999-0014-0000-0000-000000000009', '   ');
    RAISE EXCEPTION 'comment: blank body allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO checklist_item (tenant_id, work_item_id, kind, text)
    VALUES ('11111111-1111-1111-1111-111111111111', '99999999-0014-0000-0000-000000000001', 'todo', 'x');
    RAISE EXCEPTION 'checklist_item: unknown kind allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM comment) + (SELECT count(*) FROM attachment) + (SELECT count(*) FROM attachment_blob)
     + (SELECT count(*) FROM checklist_item) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme collaboration rows';
  END IF;
END $$;
COMMIT;
RESET ROLE;

-- Hard-deleting the work item removes everything attached to it.
DELETE FROM work_item WHERE id = '99999999-0014-0000-0000-000000000001';
DO $$ BEGIN
  IF (SELECT count(*) FROM attachment_blob) <> 0 OR (SELECT count(*) FROM comment) <> 0 THEN
    RAISE EXCEPTION 'collaboration rows not removed with the work item';
  END IF;
END $$;
DELETE FROM app_user WHERE id = '99999999-0014-0000-0000-000000000009';

\echo 'sql tests 0014: all passed'
