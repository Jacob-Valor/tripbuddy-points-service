# Intent: Monthly points-outstanding report
Author: zhang (Paper Plane). Origin: idea. Record: none. Status: accepted.

## Problem
Finance must sign off the points liability every month by the [5th] (Business §7.4); today there is
no report and the ledger lives in this service.

## Proposed outcome
A job stores the previous month's report once; finance downloads the same bytes from the dashboard.

## Affected users and systems
Finance, the points dashboard (staff API), this service (job, table, role).

## Constraints
Spec Appendix D.9 lines; Lao months; never changed once stored.

## Out of scope
Creator cash (backend), dashboard screen (web), alerts to finance by message (manual for now).

## Open questions
Tripbuddy share value after Phase 1a (owner: finance).
