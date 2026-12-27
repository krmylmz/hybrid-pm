# 0044 — Overtime rules

Status: accepted (2026-12-16)

## Context
FR-508 asks for overtime marking and approval. `time_entry.overtime` existed
since migration 0001 but nothing set it; the sheet only painted days above 8
hours red.

## Decision
- **What counts.** Per person-day: hours above the *normal day* are overtime.
  Normal day = `time_policy.overtime_daily_hours`, else the resource's
  `daily_capacity_hours`, capped by a shorter exception day of its calendar.
  With `overtime_non_working` (default on) every hour on a non-working day of
  the resource's calendar (weekend, holiday) is overtime.
- **Stored on the entry.** `time_entry.overtime_hours` (0..hours) and the old
  `overtime` flag. After each create / update / delete, `splitOvertime`
  re-splits the day: submitted and approved entries keep their split and count
  first; open (draft / rejected) entries take the rest of the normal hours in
  the order they were logged.
- **Cost.** `cost_amount = rate x (hours + (multiplier - 1) x overtime_hours)`
  with `overtime_rate` (1-5, default 1 = no premium). The rate is still the
  snapshot on the entry; the premium flows into AC, budget actuals and EVM.
- **Approval.** `overtime_approval = pm` (default, same as other time) or
  `admin_pmo`: then only admins / PMO approve an entry with overtime; a project
  manager can still reject it.
- **Screens.** Settings → Zaman politikası gets "Fazla mesai kuralları"; the
  months table shows overtime hours. The timesheet has an overtime row per
  day; approvals show an "FM" badge and block approving locked overtime.

## Consequences
- Policy changes apply to entries written afterwards; existing entries are
  not re-split until their day is written again (no back-pricing).
- Leave days are not treated specially; weekly limits are not modelled.

> Update (ADR 0055): `overtime_approval` is gone; who approves overtime is an approval rule.
