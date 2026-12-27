# ADR 0054: Per diem table and trips on the team calendar

Status: accepted (2026-12-27)

## Context
Third step of business trips (ADR 0052). The per diem was typed by hand in
every plan, and the team calendar did not show who is travelling.

## Decision
- `per_diem_rate`: one daily amount and currency per country and tenant.
  Everyone reads it, `fx.manage` (who keeps the exchange rates) edits it.
  No validity periods: the amount that counts is the one on activation day.
- A per diem estimate has `from_table`. While the trip is a draft, pending or
  accepted, reads take the country's current rate. Activation writes the
  amount and currency into `trip_cost`; later table changes do not touch it,
  also when the active trip's other estimates are edited. Changed dates or
  destination reopen the plan (ADR 0052), which then follows the table again.
- Deleting a rate, or moving a plan to a country without one, keeps the last
  amount and turns the line into a hand-typed one. A hand-typed amount never
  follows the table.
- Team calendar: absence kind `trip` for active and completed trips, on
  weekends and holidays too. Leave wins over it. A trip keeps the project bars,
  and its working days are never free days. The city is shown to the traveller
  and to those with `tab.travel` who see the project; others see only
  "travelling".

## Consequences
- An accepted plan's estimate can change without asking the person again.
- Actual per diem payments are still entered by the project manager.
- Capacity is unchanged: a trip takes no hours by itself.
