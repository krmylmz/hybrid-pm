# Demo data

`cmd/demoseed` fills a database with one consistent demo organization that shows
every feature. Use it for demos, pilot walkthroughs and screenshots.

```sh
make demo                                     # DATABASE_URL = an empty (or demo-free) database
./scripts/local.sh demo                       # Docker only: pull, rebuild, reset the local database, seed, start
go run ./cmd/demoseed -today 2026-12-20       # pin "today" (default: the current date)
go run ./cmd/demoseed -files ./demo-files     # also keep the generated MS Project XML / Jira CSV
go run ./cmd/demoseed -tenant demo2 -password 'Other.Pass1'
```

It migrates the database, then drives the real HTTP API in-process (same
validation, permission checks, hooks, notifications and audit log as the web
app). Only history that the API can only record for "today" is back-dated with
SQL afterwards: weekly percent-complete snapshots, burn-down days, sprint
start/close times and baseline dates. All dates are relative to `-today`, so a
fresh seed always looks current. A run takes about 15–20 seconds.

## Sign in

Organization `demo`, password `Demo.2026!` for every user.

| User | Role | Notes |
|---|---|---|
| ahmet.yilmaz@demo.local (username `admin`) | admin | |
| elif.sahin@demo.local | pmo | approves overtime, closes months |
| burak.demir@demo.local | pm | ERP, HRIS |
| ayse.kaya@demo.local | pm | SHOP, DATA, PORT |
| can.ozturk@demo.local | pm | DCM, LOJ, OFIS, INTRA |
| selin.aydin@demo.local | pm | MOB, CRM, AICC; manager of the Müşteri Deneyimi program (decides PORT's budget changes) |
| gizem, zeynep, mehmet, emre, murat, oguz, fatma, kerem, deniz (`<first>.<last>@demo.local`) | member | |
| kim.minjun@demo.local | member | English UI, Korean calendar, USD rate |
| tolga.eren@demo.local | member | blocked (left the company) |
| derya.acar@demo.local | pm | manager of the Dijital Ürünler portfolio, on no project team; approves SHOP's budget raises |
| hakan.tunc@demo.local | viewer | |
| serkan.ucar@demo.local | custom role "Finans" | FX, hakediş approvals, all reports |
| lale.gunes@demo.local | guest | |
| cem.arikan@demo.local | — | invited, never accepted |

## Projects

| Key | Source | Method | State |
|---|---|---|---|
| ERP | MS Project XML | waterfall | active, 2 baselines, slipping e-Invoice task, contract + hakediş |
| DCM | MS Project XML | waterfall | active, field calendar (Mon–Sat), over budget, linked to ERP |
| OFIS | MS Project XML | waterfall | closed, all hakediş approved |
| MES | MS Project XML | waterfall | planned, waits for ERP go-live (cross-project link) |
| SHOP | Jira CSV | Scrum | 6 closed sprints, active sprint, burn-down, unknown Jira assignee |
| MOB | Jira CSV | Scrum | 4 closed sprints, budget over warning |
| CRM | Jira CSV | Kanban | custom columns with WIP limits |
| DATA | Jira CSV | Scrum | 3 closed sprints |
| HRIS | API | hybrid | phases + sprints in one plan |
| LOJ | API | hybrid | EUR project, German customer, hakediş |
| PORT | API | hybrid | |
| AICC | API | hybrid | |
| INTRA | API | waterfall | closed and archived |

Also: 18 months of FX rates, rate cards with a mid-year raise, TR/KR/field
calendars with holidays, leave, portfolios, ~1,800 time entries (approved,
submitted, draft, one rejected, overtime), closed months (one reopened and
closed again; SHOP closed two on its own), approval rules (overtime to the PMO,
own rules on SHOP, PORT, ERP, LOJ), budget changes (one approved, one rejected,
three waiting), budgets, earned value, help requests, comments with mentions,
checklists, attachments, watchers, notifications, API tokens and a service
account, a per-project block, three hakediş templates, and business trips in every state
(ERP, DCM, LOJ) with a travel budget per heading and a travel day limit.

`TestSeed` (needs `TEST_DATABASE_URL`) runs the whole seed on a fresh database
as the non-owner app role. When a feature is added, give it demo data here.
