# Hybrid PM — notes for Claude

Hybrid project management platform: Jira-style agile breakdown (Epic → Feature →
Story → Task → Subtask) and MS Project-style waterfall (phases, Gantt,
dependencies, milestones) on ONE data model, with effort, cost vs budget and
multi-project capacity planning. Owner: RAYS. Talk to the owner in Turkish;
code, identifiers and code comments in English.

Source of truth for scope: `docs/requirements.md` (summary + link to the full
requirements doc with function IDs FR-xxx). Decisions: `docs/adr/`.
Reference function IDs (e.g. `FR-503`) in commits and PRs.

## Stack (see ADR 0001)
- Go 1.26 (go.mod pins the toolchain; Dockerfile uses golang:1.26-alpine; keep both in step).
  Stay on a supported Go release: upgrade when a new major is out (Feb/Aug).
- Go modular monolith, stdlib `net/http` routing, `log/slog`. One binary.
- PostgreSQL 16 only: no Redis, Kafka, Elasticsearch or GraphQL until a measured need.
- React + TypeScript + Vite in `web/`, built into `web/dist` and embedded in the binary.
- Docker image is distroless, non-root. Compose for dev and single-server deploys.

## Layout
- `cmd/server` — entry point, graceful shutdown.
- `internal/config` — env config (`APP_ENV`, `HTTP_ADDR`, `DATABASE_URL`,
  `MIGRATION_DATABASE_URL` (defaults to `DATABASE_URL`), `MIGRATE_ON_START`,
  `SECURE_COOKIES` (default on in prod), `ALLOW_SIGNUP` (default off in prod),
  `CLIENT_IP_HEADER` (trusted proxy IP header, default none),
  `SMTP_URL` + `MAIL_FROM` (e-mail; unset = dev logs, prod drops), `PUBLIC_URL`
  (base for e-mailed links; never taken from the Host header)).
- `internal/db` — pgx pool, `Migrate`, `Ready`, and `InTenant(ctx, pool, tenantID, fn)`:
  the ONLY way to touch tenant data (sets transaction-local `app.tenant_id`).
  Integration tests need `TEST_DATABASE_URL` (superuser URL; each test makes its own DB).
- `/healthz` = process up; `/readyz` = database answers (503 otherwise).
- `internal/httpapi` — router, middleware, JSON helpers. API under `/api/v1`.
  Unknown `/api/*` returns JSON 404, never the SPA shell. `api.go`: auth
  middleware (cookie `hpm_session` or Bearer → `auth.Principal` in context),
  role check (viewer/guest read-only), JSON-only writes (CSRF), error mapping.
- `api/openapi.yaml` — the API description (FR-1001), embedded (`api.OpenAPI`) and served at
  `GET /api/v1/openapi.yaml`. `TestOpenAPICoversRoutes` fails when a route is not documented (or a
  documented one is gone): add new routes there in the same change.
- `internal/auth` — Argon2id hashing, sessions (ADR 0007). Token =
  `<tenant_id>.<secret>`; only sha256(secret) is stored.
- `internal/project` — projects + work items. Handlers pass `project.Actor`
  (tenant + user + system role); every query runs in `db.InTenant`.
  `member.go`: project roles (ADR 0009) — admin/pmo manage all projects,
  others only see projects they are members of (pm/member/viewer);
  every service method checks access via `projectFor`/`requireFor`. FKs ignore RLS, so
  references (parent, portfolio, owner, sprint) are checked in code.
  Writes append to `audit_log`. PATCH = merge patch via `Opt[T]`.
- Project info ("Künye" tab, `ProjectInfo.tsx`, ADR 0034): project-wide settings. Currency and reporting currency
  can change: nothing is rewritten, amounts convert via FX; baseline costs with the rate of the day taken
  (`baselineFX`), else no cost variance + warning, EV 422.
- Managers + approval rules (ADR 0055, `approval.go`): `portfolio.owner_id` = portfolio / program manager: has pm
  rights in every project below (`app.project_overseen`, Go `effectiveRole`), without membership. `approval_rule` (tenant default, per project) = who decides a step
  (time, overtime, budget_define / increase / decrease, billing, period): levels pm / program / portfolio / pmo (= holders of
  the step's permission, who may always decide); any one is enough. ALWAYS ask SQL `app.can_decide` (`canDecide`,
  `requireDecide`) and `approversOf`, never roles. New step = constant + SQL `approval_levels` / `approval_permission` +
  web `approvalText.ts`. Budget writes go through `changeBudget`: not allowed to decide → `budget_change` + HTTP 202.
  `projectperiod.go` = month close of one project (`project_period`, SQL `app.time_closed`). Web `ApprovalRules.tsx`
  (Settings "Onay kuralları" + project tab "Onaylar" = `ProjectApprovals.tsx`), `Approvals.tsx` (İşlerim inbox: time, budget, billing).
- Users ↔ resources: `PATCH /resources/{id} {user_id}` links/unlinks (one resource per user); members carry
  `resource_id/name/role`, resources `user_name/email`.
- Web numbers: `num()` (grouped, up to 2 decimals), `fixed()` / `money()` (exactly 2), `parseNum()`; money and
  hour inputs use `NumberInput` (live thousands mask, locale decimal mark).
- `internal/auth/apitoken.go` — API tokens + service accounts (FR-1002, ADR 0030): `hpmt_<tenant>.<secret>`
  bearer, sha256 stored, acts as its user narrowed by scope (`read` = GET only, enforced in `authenticate`;
  `Principal.TokenID/Scope`). Tokens cannot manage tokens or passwords. `app_user.kind = 'service'`:
  no password, never admin, no sign-in / reset / notifications.
- Roles (ADR 0046): `app_role` per tenant (six editable presets, `perm.Presets`), permissions from `internal/perm`;
  check `Principal.Can` / `Actor.Can` / `need(perm, h)` / SQL `app.role_has`, never role names. Someone must keep
  users.manage + roles.manage (409 `last_admin`). Web `can(me, key)`, Settings "Roller ve yetkiler" (`Roles.tsx`).
  New permission = key in `internal/perm` + migration granting it. Project roles (pm/member/viewer) unchanged.
- User admin (ADR 0047): `POST /users/{id}/password` (admin-set password, optional `username`, `must_change_password`),
  block = status disabled + `blocked_reason`; `project_block` hides one project (`app.project_blocked`,
  `app.project_visible`; new multi-project queries must skip blocked projects). Themes: `app_user.theme`
  (light/dark/ocean/forest/sunset), `<html data-theme>`, palettes in `index.css`, picker in Settings > Profil.
- `internal/auth/reset.go` — `user_token` (single-use e-mailed links:
  password reset, invite), password reset/change; tokens go in the URL fragment.
  `users.go` — invite/accept, user admin (admin-only; last active admin kept).
- `internal/mail` — SMTP sender (STARTTLS required), dev `Log` sender, `Render`.
- `internal/ratelimit` — in-memory fixed-window counters (per instance) for
  sign-in / sign-up limits; `httpapi.RateLimits` holds the numbers.
- `internal/apperr` — error kinds → HTTP status (422/404/409/403).
- `internal/dbtest` — `FreshDB` + `AppRole` (non-owner role) for integration tests.
- `internal/schedule` — CPM scheduling engine (pure, no I/O). Calendar in working
  days; FS/SS/FF/SF with lag; milestone = duration 0, dated at end of its day;
  FS into a milestone has no +1 day gap. Cycle detection via topo sort.
  Perf target: 5k tasks / 10k deps < 200 ms (currently ~11 ms; keep the benchmark).
- `internal/project/dependency.go` + `schedule.go` — dependency CRUD and the
  scheduling API (ADR 0008): leaves are scheduled, summaries roll up, links
  to a summary apply to all its leaves; GET previews, POST stores dates.
  Cross-project links (ADR 0011): milestone → milestone only; the successor
  project uses the predecessor's SAVED finish as a zero-length synthetic task;
  cycle check across projects on write (`checkCrossAcyclic`).
  `BenchmarkComputeSchedule5k` covers the whole pure path (~30 ms).
- `internal/project/baseline.go` — baselines (ADR 0012): snapshot of the computed
  plan (`planOf`) into immutable `baseline_item`; compare in working days.
- `internal/project/resource.go` + `cost.go` — resources, rate cards (admin/pmo only),
  assignments and planned cost (ADR 0013): hours x rate valid on the item's planned
  start (own rate, else role rate), FX to project currency via `fx_rate`; missing
  rate/FX = no cost + warning + `complete: false`, never silently 0. Summaries roll up.
  Baselines freeze `planned_cost` (subtree) and `direct_cost` (own assignments).
- `internal/project/evm.go` — earned value (ADR 0014) against a costed baseline:
  PV spreads each item's `direct_cost` over its baselined working days, EV =
  direct_cost x `percent_complete` (else 100 % if status `done`), AC = approved
  `time_entry.cost_amount` (snapshot) via FX. EV(t) reads `progress_snapshot` (ADR 0041: trigger on work_item
  writes one row per item and UTC day) for days before today; `GET /projects/{key}/progress-history` = weekly % (Özet chart).
- `internal/project/timesheet.go` — timesheet (ADR 0017): own entries on the caller's
  resource (auto-created), cost snapshot on entry, <= 24 h/day, weekly submit, approval by
  project pm (admin/pmo all; only admin self-approves). Approved rows locked by trigger.
  Web `Timesheet.tsx` = "Zaman çizelgesi" tab of "İşlerim". ADR 0035: `GET /timesheet/items?q=` = searchable
  item picker (`ItemPicker.tsx`); `approvers` per project (by approval rule, ADR 0055) on the sheet and submit answer;
  notifications `time_submitted` / `time_approved`; approvals on their own "Onaylar" tab, pending badge on İşlerim.
  Month-end close (ADR 0043, `period.go`): `time_period` per month (admin/PMO close an ended month, force when entries
  are unapproved; admin reopens with a reason), `checkOpenDay` on every entry write + trigger `HP001` → 409
  `period_closed`; `time_policy.auto_close_day` closes the previous month in the hourly job. Web Settings "Zaman politikası".
  Overtime (ADR 0044, `overtime.go`): `splitOvertime` after every entry write re-splits the person-day (locked entries
  first) into `time_entry.overtime_hours`; normal day = policy hours else resource capacity; cost x `overtime_rate`;
  who approves overtime = approval rule (ADR 0055).
- `internal/project/billing.go` — progress billing / hakediş (ADR 0045): `project_contract`, `billing` plan (advance /
  progress / final, % of contract), `cost_entry` (other actual costs); pure `figuresAt` = billed vs earned, man-days and
  cost vs plan (linear over the contract period), avg cost per man-day vs target, margin, forecast; `GET /projects/{key}/billing`
  (managers). Approval (approval rule, in order) freezes `snapshot` and closes time + costs up to its date (`checkUnbilled`,
  trigger `HP002` → 409 `billing_closed`), never reopened. Web project tab "Hakediş" (`Billing.tsx`).
  Templates (ADR 0048): `billing_template` lines (kind, %, position in contract period, ± days), `billingtemplate.go`,
  apply = `POST /projects/{key}/billing-templates/{id}/apply {replace}`; web `BillingTemplates.tsx`.
- `internal/project/trip.go` + `travelreport.go` — business trips (ADR 0052): `trip` → `trip_traveller` (draft → pending →
  accepted → active → done / cancelled; decline = back to draft with a reason) → `trip_cost` estimates. Travel budget =
  `budget_line.travel_kind` (six `TravelKinds`), actuals = `cost_entry` with `travel_kind` + `trip_traveller_id`; pure
  `computeTravel` (actual, reserved = active, queued = pending/accepted, remaining) and `computeTravelDays`
  (`project.travel_days`). Moving dates or place of an answered plan asks the person again. Over budget only warns.
  Permission `tab.travel`; web `Travel.tsx` (project tab), `MyTrips.tsx` (İşlerim), `reports/TravelReport.tsx`, words in `travelText.ts`.
  Travel documents (ADR 0053, `traveldocs.go`): `user_citizenship` + `travel_document`, edited by the person
  (`/my-travel-documents`, no API tokens), read with `travel.documents`; managers get only `documents.status` per
  traveller (`checkDocuments`, added on reads via `addVerdicts`, never in audited write results). Contents never go to
  audit, notifications, e-mail or exports. Web `TravelDocuments.tsx`.
  Per diem (ADR 0054, `perdiem.go`): `per_diem_rate` per country (`fx.manage`), `trip_cost.from_table` follows it until
  activation fixes the amount; web Settings "Harcırah" (`PerDiem.tsx`). Team calendar absence kind `trip`.
- `internal/project/mywork.go` — my work (FR-502, FR-504, ADR 0023), `GET /my-work`: the caller's
  items (assignee or resource assignment) across projects, due buckets, planned/spent/remaining.
  Web `MyWork.tsx`: quick time entry reuses `POST /time-entries`; timer lives in localStorage.
- `internal/project/calendar.go` — working calendars and leave (FR-404, ADR 0024): admin/pmo
  define calendars (weekdays, hours/day, parent, exception days, built-in fixed TR/KR holidays);
  one `is_default` calendar per tenant is what `loadCalendar(nil)` uses. `resource_leave`: own
  leave via `resource: "me"`, anyone's for admin/pmo. Web `CalendarDefinitions.tsx` ("Takvim tanımları": year view, day / range editor, usage), `Leaves.tsx`.
- `internal/project/capacity.go` — capacity + load heatmap (FR-701, FR-702, ADR 0025), `GET /capacity`:
  pure `capacityRow` (calendar x daily hours, exception-day hours, leave) vs assignment hours spread
  evenly over the item's saved working days; admin/pmo all resources, others own row. Web `Capacity.tsx`.
- `internal/project/teamcalendar.go` — team calendar (ADR 0051), `GET /team-calendar?from=&to=`, `screen.calendar`: pure
  `teamRow` → `bars` (project per day runs) + `absences` (off / holiday / leave; new kinds go here); masks projects the
  caller cannot see and the kind of others' leave. Web `TeamCalendar.tsx` (day / week cells, month+ bars), `dates.ts`.
- `internal/project/dashboard.go` — project dashboard (FR-801, ADR 0026), `GET /projects/{key}/dashboard`:
  leaf progress by board category, effort, budget totals, milestones, late / at-risk / due-soon items,
  active sprint; computed per request. Web `Dashboard.tsx` = "Özet" tab (first tab).
- `internal/project/effortreport.go` — effort report (FR-804, ADR 0027), `GET /reports/effort`: hours by
  up to 3 of person/project/item/activity/week/month; scope all (admin/pmo), managed (pm), own.
  `internal/export` — dependency-free CSV (BOM, formula-safe) and minimal XLSX writer (FR-807);
  `?format=csv|xlsx` on the report and `GET /projects/{key}/work-items/export`. Web `Reports.tsx`.
- Reports (ADR 0038): `Reports.tsx` = tabs (`web/src/reports/`): Proje durumu (`GET /reports/projects`,
  `project/statusreport.go`, per-project dashboard figures), Efor, Kaynak kullanımı (capacity), Yardım talepleri.
  Charts in `web/src/charts.tsx` (SVG, no deps: `ColumnChart`, `BarList`, `Donut`, `Tiles`), palette on `.viz`.
- `internal/project/help.go` — raise your hand (ADR 0039): `help_request` open → in_progress → resolved/cancelled,
  pool `GET /help-requests` (everyone who sees the project), take / resolve / cancel, notifications
  `help_raised` / `help_taken` / `help_resolved`. Web `Help.tsx` (pool, nav badge), `RaiseHand.tsx` (item panel).
  Comments (ADR 0049): `helpcomment.go`, `help_comment`, `GET/POST /help-requests/{id}/comments`, kind `help_comment`;
  web `HelpComments.tsx`, shared @mention box `mentions.tsx`.
- Print + Excel (ADR 0050): reports wrap their body in `PrintReport` (`PrintDialog.tsx`), the Gantt draws pages in
  `gantt/GanttPrint.tsx` (shared geometry `gantt/draw.ts`); tabs export what they show with `ExportButton` + `sheet()`
  (`xlsx.ts`, in the browser). Whole-project files live only in the "İçe / dışa aktar" tab (`ExportFiles.tsx`).
- Settings (ADR 0040): `Settings.tsx` = left section menu ("Hesabım": profile, security, notifications, API;
  "Organizasyon": organization, users (admin), FX); new org settings become new sections. `PATCH /auth/me {display_name, locale}`.
- `internal/project/budget.go` — budget lines (FR-602) and budget vs planned vs actual (FR-604,
  ADR 0018): lines on the project or a work item add up through the tree; planned = planned
  labor cost (ADR 0013), actual = approved time cost snapshot; per-project warn/alert
  thresholds (`project.budget_warn_pct/alert_pct`). Managers edit; web tab "Bütçe".
- `internal/project/sprint.go` — backlog and sprints (FR-407, FR-408, ADR 0019): stories, tasks,
  bugs ordered by `work_item.backlog_rank`; `POST /backlog/move` plans + orders (members);
  planned → active (one per project) → closed, committed/completed points frozen; managers run
  sprints. "Done" = `doneStatuses()` = statuses of the project's `done` board columns.
  `work_item.assignee_id`.
- `internal/project/board.go` — board (FR-409, ADR 0020): `board_column` per project (status,
  category todo/in_progress/done, WIP limit; defaults in code), Scrum (active sprint) or Kanban
  view; moving a card = status PATCH; WIP limits warn only.
- `internal/project/sprintreport.go` — burn-down / burn-up / velocity (FR-803, ADR 0021):
  `snapshotActiveSprint` rewrites today's `sprint_day` row (UTC) after every write that can
  change the active sprint (call it from new such writes); ideal line over working days.
- `internal/project/collab.go` — work item detail (FR-309, FR-311, ADR 0022): comments
  (@mentions stored in `comment.mentions` for notifications), attachments in DB (`attachment_blob`,
  <= 10 MB, raw octet-stream upload = the only non-JSON write), checklist / acceptance criteria,
  activity read from `audit_log`. Web `WorkItemPanel.tsx`.
- `internal/project/notify.go` — notifications (FR-901..FR-903, ADR 0028): `notify(ctx, tx, actor, users, note)`
  writes one `notification` row per recipient in the same tx (skips the actor, inactive users and
  users who cannot see the project; applies `notification_pref`, else defaults; `email_state` pending
  when e-mail is on). Hooks: `onAssigned`, `onItemChanged`, `onComment`, `onTimeRejected`; call them
  from new writes that should notify. `watcher` = followers (assignee + commenters auto-added).
  Personal routes (`/notifications`, `/notification-prefs`, watch) skip the read-only role check.
  Web `Notifications.tsx` (bell), `NotificationPrefs.tsx` (Settings), watch toggle in the panel.
  `jobs.go`: `RunJobs` loop started by `cmd/server` (every minute): `SendEmails` (pending rows, SKIP LOCKED,
  5 tries, 72 h max age, locale tr/en), hourly `RunReminders` = deadline_soon (2 days), milestone_soon
  (7 days) with `dedupe_key`, and budget alerts via `project.budget_notified_level` (FR-902, FR-904).
  Wording (ADR 0042): system-made notes set `note.params`; `notetext.go` `renderNote` (mail, tr/en) and web
  `noteText.ts` word them per locale; title/body stay a Turkish fallback. New system note = params + both renderers.
- `internal/project/bulk.go` — bulk edit (FR-310, ADR 0029), `POST /projects/{key}/work-items/bulk`:
  `{ids, patch}` or `{ids, delete}`, <= 500, one tx; reuses `patchSets` + `updateItemTx` / `deleteItemTx`
  (the same path as single edits, so hooks and audit run). Web `ItemList.tsx` = virtualised "Liste" tab.
- `internal/msproject` — pure MSPDI (MS Project XML) reader/writer (FR-1004, ADR 0031). `project/msimport.go`:
  `POST /projects/{key}/import/msproject` `{xml, dry_run}` (managers, one tx via `createItemTx`, one cycle check,
  skipped links become warnings) and `GET /projects/{key}/export/msproject`. Work resources + assignments are read.
- `internal/jira` — pure Jira CSV export reader (FR-1005, ADR 0032). `project/jiraimport.go`:
  `POST /projects/{key}/import/jira` `{csv, dry_run}`, same flow as MS Project; parent = Parent id else Epic Link,
  status by board column name / status category, Blocks → FS links. Imports run with `quiet(ctx)` (no notifications).
- Import review (ADR 0037): "İçe / dışa aktar" project tab (`ImportWizard.tsx`, managers). `project/importpeople.go`:
  `people` choices (user/resource/create/skip, auto = e-mail, name, resource name), creating resources (+ MS Project
  StandardRate as rate card) is admin/PMO only; matched users join the team; Jira "Sprint" → planned sprints back to
  back (`sprint_start`, `sprint_days`). Notes are `internal/importlog` `{level, code, item, args, message}`; web
  `importText.ts` translates codes — add a sentence there for every new code.
- Constraints (ADR 0036): all eight MS Project types (asap, alap, must_start/finish_on, start/finish_no_earlier/later_than);
  engine has floors (forward pass), caps (late dates → negative float) and an ALAP second forward pass.
  Item panel edits the constraint and predecessors/successors (type + lag). List cells edit in place (double-click / F2);
  Gantt grid columns and the table/chart split resize (localStorage `hpm.gantt.layout`).
- `internal/project/multigantt.go` — multi-project Gantt (ADR 0015), `GET /gantt`:
  read-only, each project's preview under a `project` row; web `Portfolio.tsx`
  reuses `Gantt` with `projects` (no editing, no baselines). Max 50 projects / 20k rows.
- `internal/migrate` + `migrations/NNNN_name.sql` — tiny embedded migration runner
  (one tx per file, advisory lock, `schema_migrations`).
- `cmd/demoseed` — demo organization seeder (`make demo`, docs/demo-data.md): 13 projects (MS Project XML and Jira CSV
  generated from Go specs and imported, hybrid ones built via the API) driven through the real HTTP handler in-process;
  only history (progress_snapshot, sprint_day, sprint/baseline timestamps) is back-dated with SQL. Dates relative to
  `-today`. New features should get demo data here; `TestSeed` runs it on a fresh DB.
- `scripts/local.sh` — Docker-only local run for the owner's Mac (update = pull, build, restart, keeps data;
  `demo` = also drop + reseed the DB via the Dockerfile `demoseed` target; `--port N` = one app container per port;
  DB container `hpm-pg` on 5433, app reaches it via host.docker.internal). POSIX sh (macOS).
- `docs/kilavuz/` — Turkish user manual (one file per chapter, screenshots from demo data in `img/`):
  update it when a change alters what users see or may do.
- `test/sql/*.sql` — SQL assertion tests (RLS, constraints), run by `make test-sql`.
- `web/` — SPA. Navigation mirrors the requirements' screen list.
  `web/src/gantt/` — own virtualised SVG Gantt, no npm deps (ADR 0010); gestures
  become API writes (SNET constraint, duration, FS link), dates always from the server.
  Web style: no semicolons, single quotes, long lines; there is no prettier config.
  UI text goes through `t('Türkçe metin', { vars })` from `web/src/i18n` (ADR 0033); add the English to
  `i18n/en.ts` in the same change (`npm run i18n` checks, also in `make test`). Numbers `toLocaleString(locale)`,
  percentages `pct()`, dates `dmy()`. User language = `app_user.locale` (`PATCH /auth/me`).
  Every text ships in Turkish AND English (owner's standing rule). Server errors / warnings (ADR 0056) stay English in
  Go and are worded in `i18n/server.ts` + `server.json`: add the Turkish there with every new `apperr` / warning text or
  field (`go test ./internal/servertext` fails otherwise; `//servertext` marks texts built elsewhere). Tell errors apart
  by `code` / `field` / `raw`, never `message`. Built-in names via `builtin()`, server-made files via `httpapi/labels.go`.

## Rules that must not break
- Multi-tenancy: every tenant-owned table has `tenant_id` + RLS (ENABLE + FORCE).
  The app sets `SET LOCAL app.tenant_id` per transaction and connects as a
  non-owner role. New tables get added to the RLS loop in a migration + a test.
- Story points and hours are independent; never convert (ADR 0004).
- Cost on `time_entry` is snapshotted at entry time; rate changes never rewrite history.
- Rates have non-overlapping validity periods (exclusion constraints).
- One base currency + one reporting currency; FX rates entered manually for now (ADR 0005).
- `audit_log` is append-only (trigger).
- Migrations are append-only: never edit an applied migration, add a new one.

## Commands
- `make test` (Go vet + race tests, web lint + typecheck), `make test-sql` (needs an empty DB),
  `make web`, `make build`, `make run`, `make db-up`.
- Before finishing a change: `gofmt -l .` is empty, `make test` passes, and SQL changes pass `make test-sql`.

## Known gaps / next steps
- Prod roles: create a non-owner app role (DATABASE_URL) and an owner role for
  migrations (MIGRATION_DATABASE_URL). Compose currently uses one owner role (dev only).
- FX rates: `internal/project/fx.go`, `GET/PUT /fx-rates`, Settings screen (admin/pmo write).
- Portfolios/programs: `internal/project/portfolio.go` (ADR 0016), admin/pmo define; Portföy screen.
- Approval rules have no sequential chain (first pm, then portfolio) and no amount limits yet.
