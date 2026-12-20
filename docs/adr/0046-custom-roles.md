# 0046 — Custom roles and a permission matrix

Status: accepted (2026-12-20)

## Context
The owner (2026-12-20): roles must be customisable; new ones can be added and
unneeded ones deleted, and which screens and functions each role may use must
be configurable, with no fixed definition. Until now the six system roles
(admin, pmo, pm, member, viewer, guest) were a CHECK constraint and their
rights lived in code (`tenantWide`, `readOnly`, `creators`, `IsAdmin`).
FR-106 (roles) and FR-107 (custom permission matrix).

## Decision
- **Roles are tenant data**: `app_role (tenant_id, key, name, description,
  permissions text[])`, RLS like every tenant table. `app_user.role` is a
  foreign key `(tenant_id, role) → app_role` (ON UPDATE CASCADE); the CHECK
  is gone. The key is derived from the name and never changes; the name does.
- **Permissions are a catalogue in code** (`internal/perm`): five screens
  (`screen.*`: İşlerim, Portföy, Yardım havuzu, Kaynaklar, Raporlar), three
  money tabs (`tab.budget`, `tab.costs`, `tab.billing`) and functions
  (`data.write`, `project.create`, `project.all`, `users.*`, `roles.manage`,
  `tokens.all`, `resources.manage`, `calendars.manage`, `portfolios.manage`,
  `fx.manage`, `time.*`, `overtime.approve`, `period.close/reopen`,
  `billing.approve/templates`, `reports.all`). Code checks permissions,
  never role names: `Principal.Can`, `Actor.Can`, `need(perm, handler)` on
  routes, `app.role_has(role, perm)` and `app.project_visible(project, user)`
  in SQL. The web client hides what the role lacks (`can(me, key)`); the
  server refuses it anyway.
- **Presets**: existing organizations got their six roles copied with exactly
  the rights the code gave them. New organizations start with the same six
  (`perm.Presets`; the owner picked this over "only an admin role"). All are
  editable and deletable.
- **Project roles** (pm / member / viewer, ADR 0009) stay as they are: they
  say how much of one project a member may do; the system role's
  `project.all` and `data.write` combine with them as before.
- **Lock-out guard**: every role or user change is serialised (`lockRoles`)
  and fails with 409 `last_admin` unless an active person keeps a role with
  `users.manage` and `roles.manage`. Deleting a role still held needs
  `move_to`. A service account's role never holds `users.manage`,
  `roles.manage` or `tokens.all`.
- API: `GET /permissions`, `GET/POST /roles`, `PATCH/DELETE /roles/{key}`;
  `GET /auth/me` carries `permissions` and `role_name`. Web: Settings →
  "Roller ve yetkiler", a matrix (permissions × roles) of checkboxes that save
  at once.

## Consequences
- A new permission is a new key in `internal/perm` plus a migration that
  grants it to the roles that should have it (otherwise nobody has it).
- Rights change at the next request: permissions are loaded with the session.
- Dashboards and reports still show money figures inside the Özet tab to
  those who can see the project; the money tabs are what the tab permissions
  gate.
