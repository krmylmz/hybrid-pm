-- Team calendar screen (ADR 0051): a new screen permission. Roles that may
-- see the user list and the resources screen get it; guests (often
-- customers) do not. Roles stay editable in Settings.

-- FORCE would hide every row from a non-superuser owner without a tenant.
ALTER TABLE app_role NO FORCE ROW LEVEL SECURITY;
UPDATE app_role SET permissions = array_append(permissions, 'screen.calendar')
WHERE 'screen.resources' = ANY (permissions) AND 'users.view' = ANY (permissions)
  AND NOT 'screen.calendar' = ANY (permissions);
ALTER TABLE app_role FORCE ROW LEVEL SECURITY;
