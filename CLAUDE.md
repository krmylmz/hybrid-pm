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
- Go modular monolith, stdlib `net/http` routing, `log/slog`. One binary.
- PostgreSQL 16 only: no Redis, Kafka, Elasticsearch or GraphQL until a measured need.
- React + TypeScript + Vite in `web/`, built into `web/dist` and embedded in the binary.
- Docker image is distroless, non-root. Compose for dev and single-server deploys.

## Layout
- `cmd/server` — entry point, graceful shutdown.
- `internal/config` — env config (`APP_ENV`, `HTTP_ADDR`, `DATABASE_URL`,
  `MIGRATION_DATABASE_URL` (defaults to `DATABASE_URL`), `MIGRATE_ON_START`).
- `internal/db` — pgx pool, `Migrate`, `Ready`, and `InTenant(ctx, pool, tenantID, fn)`:
  the ONLY way to touch tenant data (sets transaction-local `app.tenant_id`).
  Integration tests need `TEST_DATABASE_URL` (superuser URL; each test makes its own DB).
- `/healthz` = process up; `/readyz` = database answers (503 otherwise).
- `internal/httpapi` — router, middleware, JSON helpers. API under `/api/v1`.
  Unknown `/api/*` returns JSON 404, never the SPA shell.
- `internal/schedule` — CPM scheduling engine (pure, no I/O). Calendar in working
  days; FS/SS/FF/SF with lag; milestone = duration 0, dated at end of its day;
  FS into a milestone has no +1 day gap. Cycle detection via topo sort.
  Perf target: 5k tasks / 10k deps < 200 ms (currently ~11 ms; keep the benchmark).
- `internal/migrate` + `migrations/NNNN_name.sql` — tiny embedded migration runner
  (one tx per file, advisory lock, `schema_migrations`).
- `test/sql/*.sql` — SQL assertion tests (RLS, constraints), run by `make test-sql`.
- `web/` — SPA. Navigation mirrors the requirements' screen list.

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
- Go version: go.mod targets Go 1.24 and pgx v5.8.0 (newer pgx needs Go >= 1.25).
  Go 1.24 is past its support window; move to the current Go release and the latest
  pgx in a dedicated PR (the scaffold environment could not download newer toolchains).
- Prod roles: create a non-owner app role (DATABASE_URL) and an owner role for
  migrations (MIGRATION_DATABASE_URL). Compose currently uses one owner role (dev only).
- Next: auth (sessions + Argon2id), tenant middleware, projects + work items CRUD (FR-2xx, FR-3xx).
