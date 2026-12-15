-- 0002_auth: passwords, system roles and server-side sessions (FR-101, FR-104, FR-106).
--
-- Sessions live in Postgres (no Redis, ADR 0001). The browser holds an opaque
-- token "<tenant_id>.<secret>"; only sha256(secret) is stored, so a database
-- leak does not leak usable sessions. The tenant id in the token lets the
-- server open an RLS-scoped transaction before it looks the session up.

-- Argon2id hash in PHC string format; NULL = no password yet (invited / SSO).
ALTER TABLE app_user ADD COLUMN password_hash text;
-- System-level role (FR-106). Project- and portfolio-level roles come later.
ALTER TABLE app_user ADD COLUMN role text NOT NULL DEFAULT 'member'
  CHECK (role IN ('admin','pmo','pm','member','viewer','guest'));
ALTER TABLE app_user ADD COLUMN last_login_at timestamptz;

CREATE TABLE user_session (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  user_id      uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  token_hash   bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
  created_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  user_agent   text,
  CHECK (expires_at > created_at)
);
CREATE INDEX user_session_user_idx ON user_session (user_id);
CREATE INDEX user_session_expires_idx ON user_session (expires_at);

ALTER TABLE user_session ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_session FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON user_session
  USING (tenant_id = app.current_tenant())
  WITH CHECK (tenant_id = app.current_tenant());

-- Sibling order inside a parent, used by the WBS code (FR-303) and the tree view.
CREATE INDEX work_item_children_idx ON work_item (project_id, parent_id, sort_order)
  WHERE deleted_at IS NULL;
