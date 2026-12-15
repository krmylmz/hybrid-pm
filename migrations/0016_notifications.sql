-- 0016_notifications: in-app notification center, watchers and per-user
-- preferences (FR-901..FR-904, ADR 0028). E-mail delivery reads
-- email_state = 'pending'.

CREATE TABLE notification (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  user_id      uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  kind         text NOT NULL CHECK (kind IN ('mention','assigned','comment','status','time_rejected',
                 'deadline_soon','milestone_soon','budget_threshold')),
  title        text NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
  body         text CHECK (body IS NULL OR length(body) <= 2000),
  project_id   uuid REFERENCES project(id) ON DELETE CASCADE,
  work_item_id uuid REFERENCES work_item(id) ON DELETE CASCADE,
  actor_id     uuid REFERENCES app_user(id),
  in_app       boolean NOT NULL DEFAULT true,
  email_state  text NOT NULL DEFAULT 'none' CHECK (email_state IN ('none','pending','sent','failed')),
  email_tries  smallint NOT NULL DEFAULT 0,
  emailed_at   timestamptz,
  dedupe_key   text,
  created_at   timestamptz NOT NULL DEFAULT now(),
  read_at      timestamptz
);
CREATE INDEX notification_user_idx ON notification (user_id, created_at DESC) WHERE in_app;
CREATE INDEX notification_unread_idx ON notification (user_id) WHERE in_app AND read_at IS NULL;
CREATE INDEX notification_email_idx ON notification (created_at) WHERE email_state = 'pending';
CREATE UNIQUE INDEX notification_dedupe_uq ON notification (user_id, dedupe_key) WHERE dedupe_key IS NOT NULL;

-- Per-user, per-kind channels; no row = the kind's default.
CREATE TABLE notification_pref (
  tenant_id uuid NOT NULL REFERENCES tenant(id),
  user_id   uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  kind      text NOT NULL,
  in_app    boolean NOT NULL,
  email     boolean NOT NULL,
  PRIMARY KEY (user_id, kind)
);

CREATE TABLE watcher (
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  work_item_id uuid NOT NULL REFERENCES work_item(id) ON DELETE CASCADE,
  user_id      uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (work_item_id, user_id)
);
CREATE INDEX watcher_user_idx ON watcher (user_id);

-- Budget alerts fire when the level rises past the last notified one.
ALTER TABLE project ADD COLUMN budget_notified_level text NOT NULL DEFAULT 'none'
  CHECK (budget_notified_level IN ('none','green','amber','red'));

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['notification','notification_pref','watcher'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())',
      t);
  END LOOP;
END $$;
