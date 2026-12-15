-- Assertions for migrations/0009_timesheet.sql: approved time is locked.

\set ON_ERROR_STOP 1

INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '99999999-0009-0000-0000-000000000001', tenant_id, id, 'task', 9009, 'w9009', 'Timesheet' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO time_entry (id, tenant_id, resource_id, work_item_id, entry_date, hours, status, approved_at)
VALUES ('99999999-0009-0000-0000-000000000002', '11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333',
        '99999999-0009-0000-0000-000000000001', '2027-01-05', 8, 'approved', now()),
       ('99999999-0009-0000-0000-000000000003', '11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333',
        '99999999-0009-0000-0000-000000000001', '2027-01-06', 4, 'draft', NULL);

DO $$ BEGIN
  BEGIN
    UPDATE time_entry SET hours = 1 WHERE id = '99999999-0009-0000-0000-000000000002';
    RAISE EXCEPTION 'approved entry was updated';
  EXCEPTION WHEN raise_exception THEN
    IF SQLERRM <> 'approved time entries are locked' THEN RAISE; END IF;
  END;
  BEGIN
    DELETE FROM time_entry WHERE id = '99999999-0009-0000-0000-000000000002';
    RAISE EXCEPTION 'approved entry was deleted';
  EXCEPTION WHEN raise_exception THEN
    IF SQLERRM <> 'approved time entries are locked' THEN RAISE; END IF;
  END;
  -- Drafts still change and go away.
  UPDATE time_entry SET hours = 5, updated_at = now() WHERE id = '99999999-0009-0000-0000-000000000003';
  DELETE FROM time_entry WHERE id = '99999999-0009-0000-0000-000000000003';
  IF (SELECT submitted_at FROM time_entry WHERE id = '99999999-0009-0000-0000-000000000002') IS NOT NULL THEN
    RAISE EXCEPTION 'submitted_at should default to NULL';
  END IF;
END $$;

\echo 'sql tests 0009: all passed'
