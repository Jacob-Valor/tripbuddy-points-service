# Intent: Account deletion with a 30-day grace
Author: backend (Paper Plane). Origin: ticket (roadmap Step 1a "Account deletion (30-day grace)"). Record: none. Status: draft.

## Problem
Spec §3.2 and Appendix A: a user who deletes the account has [30] days to undo it; after that the
points are lost, open vouchers are cancelled, and a creator's earnings are paid if ≥ [20,000 LAK].
Points does not know when a user asks to delete: a user in the grace keeps earning and, after the
grace, keeps a balance nobody can use, which stays a liability in finance's reports.

## Proposed outcome
tripbuddy-backend sends `user.deletion_requested` and `user.deletion_cancelled` (versioned per
user, T37). While a request stands the user earns nothing (outcome `deletion_pending`) and the
voucher spend refuses. A daily job (`cmd/deletion`, dry run by default like `cmd/expire`) removes
the whole balance of each user whose request is older than the grace, in one entry, so the
liability ends and the funder accounts follow it.

## Affected users and systems
Users deleting their account; finance (forfeited points leave the liability as expired);
tripbuddy-backend (producer); this service (events, earn refusal, job, runbook); the voucher branch
(cancels open vouchers at the same cutoff).

## Constraints
Money rules: append-only, one entry per forfeit with a unique `rule_key`, one transaction per
user, wallet lock, balance never below 0, funder shadow and reconcile consistent. Use an entry type
already allowed by the `point_entries` CHECK. Dry run by default. Phase: 1a.

## Out of scope
Voucher cancellation (voucher branch). Creator earnings payout (creator cash, not built).
Anonymising rows (`user.deleted`, Spec §7). The backend producer.

## Open questions
- Is the user refused spend during the grace? Assumed yes. Owner: Product.
- Grace measured from the request instant (30 × 24 h) or by Lao dates? Assumed instant. Owner: Product.
