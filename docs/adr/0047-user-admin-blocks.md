# 0047 — Admin-set passwords, usernames, user and project blocks

Status: accepted (2026-12-20)

## Context
The owner (2026-12-20): for invited users who never answered the e-mail an
admin must be able to create a username and password, reset it, and block a
user, also per project. FR-105.

## Decision
- `POST /users/{id}/password {password, username?, must_change=true}`
  (users.manage, signed in, not with a token): an invited user becomes active
  with that password and the invitation link stops working; an active user's
  sessions and pending links end. `must_change_password` makes the web client
  ask for a new password before anything else; it clears on any password
  change. Service accounts have no password.
- `app_user.username`: optional sign-in name (lowercase, 3-40 chars, unique
  per tenant). Sign-in accepts the e-mail or the username in the same field.
- Blocking a user = status `disabled` (as before) plus `blocked_reason`; it
  ends sessions and links; tokens stop working. Unblocking someone who never
  had a password puts them back to invited.
- **Project block** (`project_block`): the user loses all access to one
  project whatever their role or membership (`projectAccess` = none, lists
  skip it via `app.project_blocked`, notifications and mentions via
  `app.project_visible`). Membership is kept, so unblocking restores it.
  Project managers block; a user whose role sees every project can only be
  blocked by someone with users.manage; nobody blocks themselves; blocking
  the last active project manager is refused. Web: Ekip tab.

## Consequences
- The admin sees the generated password once (in the confirmation message)
  and passes it on out of band.
