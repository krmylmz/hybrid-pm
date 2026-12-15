-- 0017_api_tokens: personal API tokens and service accounts with scoped
-- access (FR-1002, ADR 0030).

-- Service accounts are users without a password who only act through
-- tokens; they never sign in, get invitations or notifications.
ALTER TABLE app_user ADD COLUMN kind text NOT NULL DEFAULT 'human'
  CHECK (kind IN ('human','service'));
ALTER TABLE app_user ADD CONSTRAINT app_user_service_check
  CHECK (kind = 'human' OR (password_hash IS NULL AND role <> 'admin'));

CREATE TABLE api_token (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  user_id      uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
  scope        text NOT NULL CHECK (scope IN ('read','write')),
  token_hash   bytea NOT NULL UNIQUE,
  prefix       text NOT NULL, -- first characters, shown to tell tokens apart
  created_by   uuid REFERENCES app_user(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  last_used_at timestamptz,
  revoked_at   timestamptz,
  CHECK (expires_at > created_at)
);
CREATE INDEX api_token_user_idx ON api_token (user_id);

ALTER TABLE api_token ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_token FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON api_token
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
