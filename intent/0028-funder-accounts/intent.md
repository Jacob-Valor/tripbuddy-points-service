# Intent: Funder accounts (ledger option C, step 2)
Author: points service (Paper Plane), from the product owner's choice of option C. Origin: idea
(draft 16 scenario study: `tripbuddy-point/draft_16/Scenario-option.html`,
`option-c-design.md`, demo `option-c-demo.html`). Record: none. Status: draft.

## Problem
Spec Appendix D.9b says it plainly: "There are no batches, so spends and expiries can't be traced
to a funder. Closing points are therefore split in proportion to each funder's net credits … This
is an estimate, and the report says so." That is enough while TripBuddy funds every point. It is
not enough for a sponsor that pays **on redemption**: the contract bills the sponsor for exactly
the points of theirs that users spent, so we must know, per spend, which funder's points paid.
Today a user's balance is one number (`wallets.balance`); after a spend nobody can say whether
S_cola's 20 points or TripBuddy's were used. The owner chose option C (funder accounts) in the
draft 16 scenario study (212 / 214 scenarios) to fix this before the first pay-on-redemption
sponsor contract.

## Proposed outcome
Every point a user holds sits in one account per funder (`user:{id}:tripbuddy`,
`user:{id}:sponsor:{sid}`), split by Lao day so locked points (7 days, posts and reviews) stay
visible. A spend takes points in a fixed, stamped order (rule version 1: sponsor first; version 2:
oldest day first), so a sponsor statement can say exactly "redeemed 20". The app still shows one
total, which always equals the sum of the user's funder accounts.

Delivered in steps (design §9); this intent covers **step 2** only:
1. PR A: the pure rules (account keys, moves, spend rule v1/v2, slice picker) and these documents.
2. PR B: `point_accounts` and `funder_accounts`, written in **shadow** next to today's ledger
   (option A) behind a kill switch that is off by default, plus a nightly reconcile check that the
   funder accounts add up to the wallet. Reads stay on A until 14 clean shadow nights (design §9).

## Affected users and systems
This service (ledger module, migrations, `cmd/reconcile`, kill switches); Finance and BD (sponsor
statements later); on-call (new reconcile finding). App users, vendors and creators see nothing:
the wallet endpoint is unchanged. tripbuddy-backend: no contract change.

## Constraints
Money rules (AGENTS.md, skill `ledger-money-rules`) and design M1–M11: append-only, never below 0,
unique `rule_key`, one transaction per write, integers, Lao day, no user → user move. The shadow
must never change what A writes or returns while the switch is off, and must not fail A's write
for a mismatch it can avoid. Launch freeze 17 Dec: these PRs wait for review after launch. Money
code needs tech-lead review.

Related work:
- Intent 0026 "party accounts" (draft PR #38): a LAK vendor payable and a sponsor prepaid pool.
  C's `sponsor:{sid}` points account and 0026's LAK pool describe the same sponsor money in two
  units (1 point bought = [12] LAK); they must be linked, not kept as two balances that can drift.
- Intent 0027 "ledger picture views" (PR #39, option E step 1, migration 00020): read-only views.
  Step 2 adds migration 00021 after it.

## Out of scope
Step 3 of the design: budget and end slices tables, issue log, reserve, campaigns, reclass, earn
trail (`from_account`/`to_account`/`rule_version` on `point_entries`), month close, sponsor
statements, staff API and dashboard changes, any app API change. Switching reads to C.

## Open questions
- Product owner + Finance: settlement model per sponsor contract (pay on issue or pay on
  redemption); only the second needs exact spend.
- Product owner: spend-rule default (v1 sponsor first, or v2 oldest day first for some contracts).
- Finance: fraud take-backs of sponsor points: refunded to the sponsor or not.
- Finance + tech lead: how `sponsor:{sid}` relates to intent 0026's LAK sponsor pool (one ledger,
  two units, or 0026 derived from C).
- Tech lead: backend outbox ordering (R16) and database host (T13) before reads switch to C.

Acceptance: the product owner accepts intent, spec and plan together with the code in PR A (as
PR #39 did for 0027), not through a separate intent PR. Money changes need tech-lead review.
