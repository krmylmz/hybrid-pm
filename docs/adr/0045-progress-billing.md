# 0045 — Progress billing (hakediş)

Status: accepted (2026-12-16)

## Context
The owner: a contract is agreed for a price (e.g. 10,000,000 USD for 20,000
man-days, a 400 USD target cost per man-day plus licences and other costs).
Payment terms are usually Advance / Mid (70 %) / Last (usage check and
finalise). At every billing period the spent and planned figures say where
the project stands financially; this check should be routine. A billing acts
like a milestone: once passed, earlier operations are not reopened. No FR id
covers it exactly (closest FR-608 revenue / profitability).

## Decision
- **Contract** (`project_contract`, one per project): value, currency, planned
  man-days, target cost per man-day, other planned costs, hours per man-day
  (default 8), contract period. Derived: planned labour, planned cost, planned
  margin.
- **Billing plan** (`billing`): name, kind (advance / progress / final), share
  of the contract (%), date, optional milestone. Shares add up to at most
  100 %. A UI template adds Advance 10 % / Progress 70 % / Final 20 %.
- **Figures at a cutoff** (`figuresAt`, pure): billed (cumulative share) vs
  earned (contract x percent complete on that date, from progress snapshots,
  ADR 0041); actual man-days (approved hours / hours per day) vs planned
  (linear over the contract period); actual cost (approved time cost snapshot
  + other cost entries, FX to the contract currency) vs planned cost to date;
  average cost per man-day vs target; margin to date (billed - cost);
  forecast cost (cost / percent complete) and margin. Computed for each
  billing date and for today (the routine check).
- **Approval** (admin / PMO only, earliest first, on or after its date):
  freezes the figures in `billing.snapshot` and closes the project's time
  entries and other costs on or before the date: service checks
  (`checkUnbilled`, 409 `billing_closed`) and triggers (SQLSTATE `HP002`).
  Approved billings never change or go away; there is no reopen. Unapproved
  time on or before the date blocks approval unless `force`.
- **Other actual costs** (`cost_entry`): licence, hardware, travel,
  subcontract, other; per project, any currency.
- **Access**: project managers (pm, admin, PMO) see the tab and plan; others
  do not see contract figures. Web: project tab "Hakediş" (`Billing.tsx`).

## Consequences
- Planned man-days to date are linear over the contract period, not taken
  from the schedule; a later version can use the baseline's PV curve.
- Progress for past dates is only as good as the snapshots (ADR 0041).
- The contract currency is fixed once a billing is approved.

> Update (ADR 0055): who approves a billing is an approval rule per project.
