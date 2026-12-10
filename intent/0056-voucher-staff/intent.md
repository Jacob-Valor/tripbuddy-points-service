# Intent: Voucher staff side (Phase 1a): manual refusal refund and dashboard lookups
Author: points service (Paper Plane), from roadmap Step 1a and the launch check "the refund action in
the dashboard must exist for launch" (SLA_SOP §3.5.2). Origin: idea. Record: none. Status: draft.

## Problem
Intent 0034 (stacked below, `feature/voucher-spend`) lets users spend points on vouchers and vendors
redeem them, but staff have no tools for them:
- **A vendor refuses a voucher** (Spec §4.3, 0a/1a): the user taps "Contact support" and an admin
  must refund by hand, as a `refund` entry with rule_key `voucher:{id}:refund:{user}:1`, setting the
  voucher to `refused` in the same transaction, approved by a second admin (Spec §6: "every manual
  voucher refund" needs one, whatever its size). Today support could only post a generic adjustment,
  which leaves the voucher open (its code still redeemable) and does not use the voucher's one refund
  key, so the points could come back twice (adjustment + a later expiry refund).
- **Support cannot see a voucher**: no lookup by backup code or id, no scans ("did the shop scan
  it? with which bill?"), no list of a user's vouchers, no list of the reward snapshots and vendor
  staff lists the backend sent (Spec §6 admin tools: "vendor staff list"; SLA_SOP §3.5.2 step 1
  "Find the voucher and confirm it was not redeemed").

## Proposed outcome
1. Support (`bp.adjust`) finds the voucher in the points dashboard and asks for its refusal refund
   with a reason (the ticket). A different admin (`bp.approve`, fresh sign-in) approves: the voucher
   becomes `refused` (its code no longer redeems) and its points come back once, through the same
   refund path as cancel/expiry/vendor-closed (open write-off paid down first, Spec §2.2). Reject,
   withdraw by the requester and 72 h expiry work as for adjustments; every step is audited.
2. Staff with `bp.read` look up a voucher by code or id with its scans, list a user's vouchers, list
   reward snapshots (per vendor) and a vendor's staff list, in Lao and English.

## Affected users and systems
- Support and admins (points dashboard, `web/`), app users whose voucher was refused (points back).
- This service: `adjust` module (request lifecycle), `ledger` (refusal + reads), staff API, contract.
- tripbuddy-backend: none (snapshots already arrive through intent 0034's events).

## Constraints
Money rules (AGENTS.md): one refund per voucher (rule key, voucher closes once), never below 0
(refund is a credit), one transaction for request decision + audit + voucher close + refund entry,
lock order wallet → voucher. Second person enforced in code and by a CHECK. Dates: launch Thu 17 Dec
(T39); the dashboard bundle budget 150 KB gzip (new screens lazy).

## Out of scope
- Phase 1b in-app refusal reports and vendor strikes (Spec §4.3 1b).
- Editing rewards or staff lists (the backend owns them, T9); removing a vendor (manual decision).
- A sidebar badge for pending refusal refunds (the queue tab shows the count).

## Open questions
- Spec §6/B.1 say "each request is an `adjustment_requests` row"; the built table has no `kind`
  (B.1 gap). Separate table or a `kind` on `adjustment_requests`? (tech lead)
- Is a refusal refund spendable at once or locked [24 h]? Spec §2.2 step 2 locks only cancelled and
  expired vouchers. (product owner)
