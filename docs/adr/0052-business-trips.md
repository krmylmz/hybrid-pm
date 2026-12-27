# 0052 — Business trips and the travel budget

Status: accepted (2026-12-27)

## Context
The owner: business trips matter for the projects. The budget needs a travel
line with sub-headings (tickets, accommodation, per diem, vehicle rental, visa
application fees), trips are planned per person with dates, the plan lands on
the member and becomes active once they agree, and the project shows how much
room is left. Agreed on a draft first; built in three steps: (1) trips, budget
and report, (2) personal documents, (3) per diem table and calendar.

## Decision
- **Budget**: six fixed headings (`ticket`, `accommodation`, `per_diem`,
  `vehicle`, `visa`, `other`) as `budget_line.travel_kind` on expense lines, so
  travel stays part of the one project budget (ADR 0018). A project may also
  have a limit of travel days (`project.travel_days`).
- **Plan**: a `trip` (purpose, city, country, optional work item) has
  travellers from the project team, each with their own dates, estimates and
  state: draft → pending → accepted → active → done, or cancelled. The
  traveller accepts, or declines with a reason, which returns the plan to the
  draft. Changing the place or dates of an answered plan asks the person
  again. The project manager activates after acceptance.
- **Actual costs** are `cost_entry` rows (ADR 0045) with a heading and the
  traveller, entered by the project manager. They count in the budget and in
  hakediş, and lock with it.
- **What is left**, per heading, in the project currency:
  remaining = budget − actual − reserved. Reserved = the unspent estimate of
  active trips; plans awaiting an answer or activation are shown as queued and
  do not reduce it. Days: used up to today, reserved for the rest of active
  trips. Levels use the project's budget thresholds.
- **Warnings, not blocks**: leave or another trip on the same dates, and a
  heading that would go over budget, are shown before activation.
- **Access**: permission `tab.travel` (granted to roles that had
  `tab.budget`). Drafts are visible to managers only. Everyone sees and
  answers their own trips in İşlerim > Seyahatlerim.
- **Report**: Raporlar > Seyahat, all projects the caller sees, in the
  reporting currency and in each project's own, with Excel / CSV.

## Consequences
- The budget's actual now includes expenses, not only labour; before, other
  cost entries were counted in hakediş only.
- Older `travel` cost entries without a heading count under "other".
- A missing exchange rate leaves the amount out with a warning (as ADR 0013).
