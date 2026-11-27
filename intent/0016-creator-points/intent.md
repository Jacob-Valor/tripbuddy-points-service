# Intent: Creator Points API (cash-out of creator-earned points)
Author: backend (Paper Plane). Origin: ticket (design video of 2026-11-26, decision C1 in draft 16). Record: none. Status: draft.

## Problem
The app's Creator Points screens are finished against `CreatorPoints_API_Contract_draft_16` and show
an error state because no server answers `/api/v1/creator/points/*`. Creators cannot see what they
earned from views and clicks, what is still being checked, or cash anything out.

## Proposed outcome
A creator sees available, pending and activity points, their earnings by source and by day, their
posts, and can request a cash-out of at least [5,000] points at [10 LAK] a point to their verified
bank account. A double tap or a retry never debits twice, and two requests at once never spend
the same points.

## Affected users and systems
Creators (the app, behind `enableCreatorEarnings`, still off), finance (manual BCEL transfers, a later
staff path), this service (new tables, routes under `/api/v1/creator/points`), tripbuddy-backend
(will write the earn entries, post metadata and verified payout accounts later).

## Constraints
Money rules in AGENTS.md. Decision C1 is still **open**: Spec B.3 says points and cash never share a
table and no endpoint converts one into the other, and e-money and tax (decision #10, Business
§11.1) are unanswered. So creator points live in their own tables, the Buddy Point ledger, wallets
and reconcile are untouched, and the app flag stays off until C1 is decided.

## Out of scope
Writing earn entries (the nightly count job), post metadata, watch-time and source data, follower
counts, creating or verifying payout accounts, the staff path that moves a cash-out to `checking`,
`paid` or `rejected` and refunds a rejected one, the outbox row of contract rule 4, the
`CREATOR_NOT_APPROVED` 403.

## Open questions
- Decision C1 (Owner, Legal, Finance), as above.
- Who writes the earn entries and the payout accounts, and when.
