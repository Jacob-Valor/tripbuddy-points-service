# Intent: Alerts on staff point changes (unapproved admin change, admin above 3,000 a day)
Author: backend (Paper Plane). Origin: ticket — build plan draft 16 Tue 1 Dec, Feature Inventory items "Alert: unapproved admin change" and "Alert: admin > 3,000 / day". Record: none. Status: draft.

## Problem
Spec §6 lists two transaction-monitor rules about staff changes that the monitor does not have
(Feature Inventory: "to build"; the build plan schedules them for Tue 1 Dec):
- **P1:** "any admin-initiated adjustment, write-off or refund above the second-approver threshold
  whose entry has no `approval_id` with status approved (system take-back shortfalls and automatic
  refunds are excluded)".
- **P2:** "one admin's manual adjustments or refunds above [3,000] points in a day" (App. A: above
  3,000 points).

The staff API enforces the second approver when a request is made (intent 0006), but nothing
watches the ledger afterwards. An entry written outside that flow (a script, a direct database
write, a bug, a stolen staff account working with a forged `approval_id`) moves points without
anyone being told. A staff member who moves a lot of points in one day, each request within the
rules, is not noticed either. `ops/monitor.md` lists "unapproved admin change" under "Later".

## Proposed outcome
On-call is paged (P1, Telegram, SMS if not acknowledged) within one monitor interval when an admin
entry above the second-approver threshold has no second person's approval, one alert per entry.
The P2 group hears, in working hours, when one admin's applied adjustments pass 3,000 points in a
Lao day, one alert per admin and day. Each alert has a runbook (T38). Nothing that identifies a
user or staff member leaves the service in the band-breach dispatch.

## Affected users and systems
On-call (Telegram P1 and P2 groups, SMS), staff who make and approve adjustments, finance (any
reversal), this service (`cmd/monitor`, a new read-only view, `ops/`). App users, the dashboard and
tripbuddy-backend see nothing.

## Constraints
The monitor reads the ledger only through `v_*` views and never imports the `adjust` module
(ARCHITECTURE.md). The threshold is the staff API's `ADJUST_APPROVAL_THRESHOLD`, not a second
number that can drift. The ledger is append-only, so an alert cannot be cleared by "fixing" the
entry. Days are Lao days. No new endpoint or event; no product doc is edited from here.

## Out of scope
Write-offs and manual refunds: they do not use `adjustment_requests` yet (Spec App. B
`approval_id` gap), and a refund entry today cannot be told apart from an automatic one. Payout
batches and other "always two approvers" items (Spec App. A). A kill switch for staff adjustments.

## Open questions
- Product owner: Playbooks sections for both rules (runbooks live in `ops/monitor.md` until then).
- Product owner / tech lead: should a run of self-applied adjustments that together pass the
  per-user 24 h or per-admin-day 1,000 limit (each request at or below it) page as
  `unapproved_admin_change` too? The staff API already sends such a request to a second approver;
  this intent flags single entries above the threshold only.
- Tech lead: how long an alert stays open, given the append-only ledger (proposal: today and the
  previous [7] Lao days).
