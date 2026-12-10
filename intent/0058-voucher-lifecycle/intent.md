# Intent: Vouchers meet the account lifecycle (age, deletion)
Author: points service (Paper Plane). Origin: follow-up named by intents 0034 and 0052-0053.
Record: none. Status: draft.

## Problem
Two branches were built apart and each left a hole the other closes:
- Voucher spend (intent 0034) checks only the ban and earn eligibility at issue; it does not know
  about a pending deletion or the reward's `min_age` (Spec §2.1, §3.3). Its spec says "min_age is
  not checked here".
- Account deletion (intent 0053) forfeits the balance after the [30-day] grace but leaves open
  vouchers open: a deleted account could still redeem, and a user with all points in vouchers
  (balance 0) is never even a candidate.

## Proposed outcome
1. A voucher issue runs `ledger.Service.SpendRefusal` after the wallet lock: ban, eligibility,
   pending deletion, age on the Lao day (Spec §3.3), with clear error codes.
2. The deletion job cancels (`user_deleted`) and refunds every open voucher of the user in the
   forfeit's transaction, then forfeits the whole balance. Users with open vouchers are candidates
   even at balance 0.

## Affected users and systems
App users (new 403 codes on issue), deleted accounts' vouchers, the backend's reward snapshots
(`min_age` 13–18 only), `cmd/deletion`.

## Constraints
Money rules; lock order wallet → voucher; no new migration (00014 already allows `user_deleted`).

## Out of scope
Ban for cheating cancelling open vouchers (Spec §3.2): `user.banned` carries no reason yet.

## Open questions
See spec.md "assumed, to confirm".
