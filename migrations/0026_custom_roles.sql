-- 0026_custom_roles: roles are tenant data with a permission list
-- (FR-106, FR-107, ADR 0046); users can be blocked per project (ADR 0047).
--
-- Until now the six system roles (admin, pmo, pm, member, viewer, guest)
-- were fixed and their rights lived in code. Each organization now keeps
-- its own roles: it adds, renames and deletes them and picks which screens
-- and functions each may use (permission keys from internal/perm). The
-- six roles of existing organizations are copied here with exactly the
-- rights they had, and stay editable and deletable like any other. New
-- organizations start with the same six (perm.Presets in Go).

CREATE TABLE app_role (
  tenant_id   uuid NOT NULL REFERENCES tenant(id),
  key         text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_-]{0,39}$'),
  name        text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
  description text CHECK (description IS NULL OR length(description) <= 500),
  permissions text[] NOT NULL DEFAULT '{}',
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, key)
);
CREATE UNIQUE INDEX app_role_name_idx ON app_role (tenant_id, lower(name));

ALTER TABLE app_role ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_role FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app_role
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

-- Existing organizations keep their six roles, with the rights the code gave them.
INSERT INTO app_role (tenant_id, key, name, permissions)
SELECT t.id, r.key, r.name, r.perms
FROM tenant t CROSS JOIN (VALUES
  ('admin', 'Yönetici', ARRAY[
    'screen.my_work','screen.portfolio','screen.help','screen.resources','screen.reports',
    'data.write','project.create','project.all','tab.budget','tab.costs','tab.billing',
    'users.view','users.manage','roles.manage','tokens.all',
    'resources.manage','calendars.manage','portfolios.manage','fx.manage',
    'time.log','time.approve_all','time.self_approve','overtime.approve','period.close','period.reopen',
    'billing.approve','billing.templates','reports.all']),
  ('pmo', 'PMO', ARRAY[
    'screen.my_work','screen.portfolio','screen.help','screen.resources','screen.reports',
    'data.write','project.create','project.all','tab.budget','tab.costs','tab.billing',
    'users.view','resources.manage','calendars.manage','portfolios.manage','fx.manage',
    'time.log','time.approve_all','overtime.approve','period.close',
    'billing.approve','billing.templates','reports.all']),
  ('pm', 'Proje yöneticisi', ARRAY[
    'screen.my_work','screen.portfolio','screen.help','screen.resources','screen.reports',
    'data.write','project.create','tab.budget','tab.costs','tab.billing','users.view','time.log']),
  ('member', 'Üye', ARRAY[
    'screen.my_work','screen.portfolio','screen.help','screen.resources','screen.reports',
    'data.write','tab.budget','tab.costs','tab.billing','users.view','time.log']),
  ('viewer', 'İzleyici', ARRAY[
    'screen.my_work','screen.portfolio','screen.help','screen.resources','screen.reports',
    'tab.budget','tab.costs','tab.billing','users.view']),
  ('guest', 'Misafir', ARRAY[
    'screen.my_work','screen.portfolio','screen.help','screen.resources','screen.reports',
    'tab.budget','tab.costs','tab.billing'])
) AS r(key, name, perms);

-- app_user.role now names one of the tenant's roles; no fixed list.
DO $$
DECLARE c text;
BEGIN
  FOR c IN SELECT conname FROM pg_constraint
           WHERE conrelid = 'app_user'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%role%'
  LOOP
    EXECUTE format('ALTER TABLE app_user DROP CONSTRAINT %I', c);
  END LOOP;
END $$;
ALTER TABLE app_user ADD CONSTRAINT app_user_service_check CHECK (kind = 'human' OR password_hash IS NULL);
ALTER TABLE app_user ADD CONSTRAINT app_user_role_fk
  FOREIGN KEY (tenant_id, role) REFERENCES app_role (tenant_id, key) ON UPDATE CASCADE;
CREATE INDEX app_user_role_idx ON app_user (tenant_id, role);

-- Blocking a user in one project (ADR 0047): they lose all access to it,
-- whatever their role or membership, until unblocked.
CREATE TABLE project_block (
  tenant_id  uuid NOT NULL REFERENCES tenant(id),
  project_id uuid NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  user_id    uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  reason     text CHECK (reason IS NULL OR length(reason) <= 500),
  created_by uuid REFERENCES app_user(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (project_id, user_id)
);
CREATE INDEX project_block_user_idx ON project_block (user_id);
ALTER TABLE project_block ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_block FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON project_block
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

-- A user's own block reason, shown in user administration.
ALTER TABLE app_user ADD COLUMN blocked_reason text CHECK (blocked_reason IS NULL OR length(blocked_reason) <= 500);
-- Optional sign-in name for people without a usable e-mail (unique per tenant).
ALTER TABLE app_user ADD COLUMN username text CHECK (username IS NULL OR username ~ '^[a-z0-9][a-z0-9._-]{2,39}$');
CREATE UNIQUE INDEX app_user_username_idx ON app_user (tenant_id, username) WHERE username IS NOT NULL;
-- Set when an admin chose the password: the user is asked to change it.
ALTER TABLE app_user ADD COLUMN must_change_password boolean NOT NULL DEFAULT false;

-- Whether a user may see a project: never when blocked in it; otherwise
-- when their role sees every project or they are a member.
CREATE FUNCTION app.project_visible(p uuid, u uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT NOT EXISTS (SELECT 1 FROM project_block b WHERE b.project_id = p AND b.user_id = u)
     AND (EXISTS (SELECT 1 FROM app_user x JOIN app_role r ON r.tenant_id = x.tenant_id AND r.key = x.role
                  WHERE x.id = u AND 'project.all' = ANY (r.permissions))
          OR EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = p AND m.user_id = u))
$$;

CREATE FUNCTION app.project_blocked(p uuid, u uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT EXISTS (SELECT 1 FROM project_block b WHERE b.project_id = p AND b.user_id = u)
$$;

-- Colour theme of the web client (per user).
ALTER TABLE app_user ADD COLUMN theme text NOT NULL DEFAULT 'light'
  CHECK (theme IN ('light', 'dark', 'ocean', 'forest', 'sunset'));

-- Whether a role (of the current tenant) grants a permission.
CREATE FUNCTION app.role_has(role_key text, k text) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT coalesce((SELECT k = ANY (r.permissions) FROM app_role r WHERE r.key = role_key), false)
$$;
