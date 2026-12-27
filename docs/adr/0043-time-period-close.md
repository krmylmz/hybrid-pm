# 0043 — Month-end close of time entry

Status: accepted (2026-12-16)

## Context
FR-506 asks for a period lock on time entry. Until now only an approved entry
was locked (ADR 0017); a person could still log, change or submit time in a
month that finance had already reported, and an approver could still approve
it, which moves actual cost (AC) of a reported month.

## Decision
- **Month = period.** `time_period (tenant, month)` row; `closed = true` locks
  the month. Reopening keeps the row (`closed = false`, `reopened_at/by`,
  `reopen_reason`), so history and the automatic close can see it.
- **Who.** Admin / PMO close a month that has ended (never the running one).
  Only an admin reopens, with a reason. Both go to `audit_log`.
- **Open entries.** Closing refuses (`409 period_has_open_time`) while entries
  of the month are draft, submitted or rejected; `force: true` closes anyway
  and locks them as they are (they stay out of AC).
- **What a close blocks.** Creating, changing, deleting, submitting, approving
  and rejecting entries of the month (`409 period_closed`). Submitting a week
  that crosses into a closed month sends only the open days. Service checks
  give the answer; trigger `time_entry_period_lock` (SQLSTATE `HP001`) is the
  safety net for any other writer.
- **Automatic close.** `time_policy.auto_close_day` (1-28): the hourly job
  closes the previous month (with force, `auto = true`, no user) on or after
  that day, only if the month has no `time_period` row yet. A month someone
  closed or reopened is never touched again by the job.
- **Screens.** Settings → Organizasyon → "Zaman politikası" (admin / PMO): the
  policy and a year of months with status and entry counts, close / reopen.
  The weekly timesheet gets `closed[]` per day and shows those days locked.

## Consequences
- Tenant-wide months, calendar months, UTC dates (like the timesheet). No
  per-project or per-person periods.
- `time_policy` is the home for the next time rules (overtime, ADR 0044).

> Update (ADR 0055): a project can also close a month of its own.
