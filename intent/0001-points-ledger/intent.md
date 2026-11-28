# Intent: Buddy Point ledger and first earn path
Author: zhang (TripBuddy). Origin: idea. Record: BuddyPoint draft 11 (tripbuddy-point/).
Status: draft (zhang, 2026-11-23); not yet accepted — pending product-owner and tech-lead sign-off
(money change) through the merge of its PR.

## Problem
Buddy Points need a ledger that can't lose or double-pay points before anyone earns (Phase 0a).
The old points code in tripbuddy-backend is parked and edits balances in place.

## Proposed outcome
- An append-only points ledger with a wallet cache: balance, locked, spendable.
- The first earn path: tripbuddy-backend sends `post.created`, this service pays the post points
  (+10 for posts 1–3 a day, +5 for posts 4–5, then 0; 150/day cap; locked 7 × 24 h; phone verified).
- The app reads its wallet: `GET /api/v1/buddy-points/wallet`.

## Affected users and systems
App users (wallet screen), tripbuddy-backend (outbox + relay), finance (monthly report later).

## Constraints
Money rules in AGENTS.md. Draft 11 Spec Appendix B (ledger) and §1.2 (posts). Phase 0a/1a.

## Out of scope
Spend, vouchers, expiry, monitor, second approver, reports (later intents).

## Open questions
- Does tripbuddy-backend send `phone_verified` in the event, or does this service keep its own copy?
- Who owns the Python outbox and relay work?
