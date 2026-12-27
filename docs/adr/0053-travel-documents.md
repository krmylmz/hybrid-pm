# 0053 — Travel documents

Status: accepted (2026-12-27)

## Context
The owner: team members' citizenship, visas and driving licence levels matter
for planning trips. This is step 2 of business trips (ADR 0052). It is
personal data, and the approved draft limits who sees it.

## Decision
- **What is kept**, per user: citizenships, passport (issuing country, validity),
  visas and residence permits (country or Schengen area, type, validity,
  entries), driving licences (classes, issuing country, validity,
  international). No document numbers and no scans.
- **Who sees it**: the person edits their own in İşlerim > Seyahatlerim. Roles
  with `travel.documents` read it in Kaynaklar; only the admin role starts with
  it. Project managers get one status per traveller. Other team members see
  neither that nor whether a visa is needed. API tokens cannot reach it.
- **Status** (`checkDocuments`, pure): not needed, ok, expiring, missing. The worst
  check counts, and only the traveller sees which one it was.
  - Passport, unless the person is a citizen of the destination, or of a
    Schengen country and travels inside Schengen. Valid to the last day;
    "expiring" if it ends within six months after the trip.
  - Visa, only when the planner ticked "visa needed" for this traveller. A visa or
    residence permit for the destination must cover all days. The system
    knows no visa rules, only which countries a Schengen visa is valid in.
  - Driving licence, when the estimate has a vehicle: class B or above.
- **No leaks**: the audit log records who saved and when, without contents. The
  status is only added on reads, so trip write results, which are audited, do
  not carry it. Notifications, e-mails and exports do not mention it.
- It informs and never blocks sending or activating.

## Consequences
- Until people enter their documents, trips abroad show "missing".
- Travel with only an ID card (some neighbouring countries) also shows
  "missing" without a passport.
- The Schengen list is in code and needs an update when a member joins.
- Before production use, the owner needs legal advice on the privacy notice
  and on how long to keep the data. Documents go away with the user row; a
  blocked user's documents stay.
