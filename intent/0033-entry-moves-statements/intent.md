# Intent: Entry moves and sponsor statements (ledger option C)
Author: points service (Paper Plane), next step of intent 0028 (`tripbuddy-point/draft_16/
option-c-design.md` §5 `point_entries` trail, §6 flows, §7 statement API, §11 "Next"). Origin: idea.
Record: none. Status: draft.

## Problem
Intent 0028 keeps a user's points per funder (`funder_accounts`, in shadow), but those rows are
balances: they say what a user holds from S_cola now, not what happened to S_cola's points. A
pay-on-redemption sponsor contract bills the points of theirs users spent in a month, so Finance
needs, per sponsor and Lao month, how many points were given, redeemed, expired and taken back, and
how many users still hold at month end. Spec D.9b today splits closing points by funder "as an
estimate" because nothing records which funder paid a spend; the step-1 view
`v_sponsor_statement_monthly` (intent 0027) can show what was given and reversed, never what was
redeemed.

## Proposed outcome
1. Every funder-account change the shadow makes is also stored as a zero-sum move (from account,
   to account, funder, amount; spends stamped with their spend rule version), in the same
   transaction as the ledger entry (design M3, M11). `cmd/reconcile` checks each user funder account
   against its moves, so the moves can be trusted as the account's history.
2. Finance and BD can read a sponsor statement for any finished Lao month from the points dashboard
   API: opening held, given, returned, redeemed, expired, taken back, closing held, all integers,
   adding up.

Delivered as two stacked PRs: PR-a moves + reconcile (`feature/c-entry-moves`), PR-b the statement
(`feature/c-sponsor-statements`). Both stay shadow-only: nothing pays or bills from them until reads
move to C (design §9 gate).

## Affected users and systems
This service (ledger module, migration 00023, `cmd/reconcile`, report module, staff API, contract
and dashboard web types); Finance and BD (statements); on-call (one more reconcile finding). App
users, vendors and creators see nothing. tripbuddy-backend: no contract change.

## Constraints
Money rules (AGENTS.md, skill `ledger-money-rules`) and design M1–M11: moves are append-only (trigger),
never user → user, from ≠ to, amount > 0, integers, written in the entry's transaction; Lao month
(Asia/Vientiane) bounds stored as UTC. With `ledger.funder_shadow` off nothing is written and A is
unchanged; the moves must never refuse or change A's write. No new kill-switch key (the key CHECK is
redefined per migration). Statements need `bp.report`. Launch freeze 17 Dec: review after launch.
Money changes need tech-lead review.

## Out of scope
Columns on `point_entries` (the design's earn trail; moves sit in their own table instead), budget and
end slices, issue log, reserve, campaigns, sponsor refunds in LAK, month close hashes, a dashboard
screen, CSV export, statements of pay-on-issue sponsors (same numbers, no billing use yet), switching
reads to C.

## Open questions
- Product owner + Finance: settlement model per sponsor contract (pay on issue or on redemption).
- Product owner: spend-rule default; until decided every spend is stamped v1 sponsor first.
- Finance: fraud take-backs of sponsor points are not refunded to the sponsor (default here); the
  statement shows them as taken back.
- Finance: empty budget is a hard stop (no automatic reserve overflow; top-up via an approved issue).
  Not used by these PRs (no budget accounts yet) but recorded with the other C defaults.
- Finance + tech lead: points held before the shadow opened a user's accounts come from
  `budget:opening` (TripBuddy). Statements of a sponsor are exact only from the day the switch went
  on; a restart of the shadow (runbook) clears the moves and restarts the statements.
- Product owner + Finance: staff credits and the old-wallet import (category admin) are moved from
  `budget:system`; the earn categories from the named budgets of intent 0030 (daily → habit, create
  → content, visit → visits, play → games), mapping confirmed with 0030.
- Finance + tech lead: relation of `sponsor:{sid}` points to intent 0026's LAK sponsor pool.

Acceptance: the product owner accepts intent, spec and plan together with the code in PR-a (as
intent 0028 did), not through a separate intent PR. Money changes need tech-lead review.
