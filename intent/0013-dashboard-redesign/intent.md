# Intent: Points dashboard redesign
Author: zhang (Paper Plane). Origin: design review of the 0012 dashboard. Record: `draft.html` (clickable
draft, reviewed screen by screen). Status: draft.

## Problem
The 0012 dashboard works but reads as a bare admin page: one flat nav list, no hierarchy on the
overview, tables without status at a glance, a plain sign-in box. Staff use it under pressure
(alerts, kill switches, money adjustments), so what needs attention must stand out and every
risky action must say what will happen.

## Proposed outcome
The same routes and API calls, rebuilt to the look and behaviour of `draft.html`: warm-grey
theme with one yellow accent, grouped sidebar with live counts, top bar with search and an
account menu, an overview that leads with "is anything wrong?", status pills, a side sheet for
new adjustments, a wallet page with balance/spendable/locked, a profile page, and a sign-in page
with the TripBuddy buddies.

## Affected users and systems
Staff (support, finance, tech). `web/` only: no endpoint, table or job changes.

## Constraints
bun only; Lao first (every new string in `lo.json`); first-screen budget 150 KB gzip
(`bun run budget`); WCAG AA contrast in light and dark; Reduce Motion respected; no optimistic
money updates (unchanged from 0012).

## Out of scope
Payments screens from the draft (refunds queue, refund detail): they belong to
tripbuddy-payments-service, whose staff API this app does not call. Anything the draft shows that
the staff API cannot do yet: acknowledging an alert, searching users by name, "recent actions" on
the profile, a balance-after column (an Entry has no running balance).

## Open questions
None blocking. Acknowledge-from-dashboard needs a new endpoint (owner: points tech lead), later intent.
