-- 0003_user_token: single-use e-mailed tokens for password reset (FR-101)
-- and user invitations (FR-105).
--
-- Same scheme as user_session: the e-mailed link carries
-- "<tenant_id>.<secret>"; only sha256(secret) is stored, so a database leak
-- does not leak usable links.

CREATE TABLE user_token (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenant(id),
  user_id    uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  purpose    text NOT NULL CHECK (purpose IN ('password_reset','invite')),
  token_hash bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
  created_by uuid REFERENCES app_user(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  used_at    timestamptz,
  CHECK (expires_at > created_at)
);
CREATE INDEX user_token_user_idx ON user_token (user_id, purpose);
CREATE INDEX user_token_expires_idx ON user_token (expires_at);

ALTER TABLE user_token ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_token FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON user_token
  USING (tenant_id = app.current_tenant())
  WITH CHECK (tenant_id = app.current_tenant());
