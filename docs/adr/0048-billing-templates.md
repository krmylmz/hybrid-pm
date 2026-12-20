# 0048 — Hakediş templates

Status: accepted (2026-12-20)

## Context
The owner (2026-12-20): on the Hakediş tab, templates must be applicable and
new templates can be added and managed manually. ADR 0045 had one fixed
button (Advance 10 % / Progress 70 % / Final 20 %).

## Decision
- `billing_template (name, description, lines jsonb)`: each line is a billing
  name, kind, share of the contract, position in the contract period
  (0 = start, 100 = end) and ± calendar days. 1-24 lines, shares ≤ 100 %, at
  most one final. Every organization gets the former fixed button as an
  editable template.
- Roles with `billing.templates` manage templates (Settings → "Hakediş
  şablonları", or "Şablonları yönet" on the tab); anyone who sees the tab can
  list them.
- `POST /projects/{key}/billing-templates/{id}/apply {replace}` (project
  managers): one transaction plans a billing per line, dated
  start + position % of the contract period + days (contract dates, else
  today). The 100 % and "after the last approved billing" rules of ADR 0045
  apply; `replace` first deletes the planned (never the approved) billings.
- Billings keep no link to their template: editing or deleting a template
  never changes a plan.
