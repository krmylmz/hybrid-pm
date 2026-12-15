-- Assertions for migrations/0016_notifications.sql: kinds, dedupe and
-- tenant isolation of notifications, preferences and watchers.

\set ON_ERROR_STOP 1

INSERT INTO app_user (id, tenant_id, email, display_name) VALUES
  ('99999999-0016-0000-0000-000000000001', '11111111-1111-1111-1111-111111111111', 'n@acme.test', 'Notified');
INSERT INTO notification (tenant_id, user_id, kind, title, dedupe_key) VALUES
  ('11111111-1111-1111-1111-111111111111', '99999999-0016-0000-0000-000000000001', 'deadline_soon', 'Yaklaşıyor', 'deadline:x:2027-01-01');
INSERT INTO notification_pref (tenant_id, user_id, kind, in_app, email) VALUES
  ('11111111-1111-1111-1111-111111111111', '99999999-0016-0000-0000-000000000001', 'comment', true, false);

DO $$ BEGIN
  BEGIN
    INSERT INTO notification (tenant_id, user_id, kind, title, dedupe_key)
    VALUES ('11111111-1111-1111-1111-111111111111', '99999999-0016-0000-0000-000000000001', 'deadline_soon', 'Again', 'deadline:x:2027-01-01');
    RAISE EXCEPTION 'notification: duplicate dedupe key allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO notification (tenant_id, user_id, kind, title)
    VALUES ('11111111-1111-1111-1111-111111111111', '99999999-0016-0000-0000-000000000001', 'party', 'x');
    RAISE EXCEPTION 'notification: unknown kind allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

-- RLS: another tenant sees none.
SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM notification) <> 0 OR (SELECT count(*) FROM watcher) <> 0 OR (SELECT count(*) FROM notification_pref) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme notifications';
  END IF;
END $$;
COMMIT;
RESET ROLE;

DO $$ BEGIN
  IF (SELECT count(*) FROM notification) <> 1 THEN RAISE EXCEPTION 'notification: fixture missing'; END IF;
END $$;
DELETE FROM notification;
DELETE FROM notification_pref;
DELETE FROM app_user WHERE id = '99999999-0016-0000-0000-000000000001';

\echo 'sql tests 0016: all passed'
