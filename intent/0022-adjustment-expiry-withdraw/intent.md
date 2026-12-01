# Intent: Adjustment requests expire after 72 h; a requester can withdraw their own
Author: backend (Paper Plane). Origin: ticket — build plan draft 16 Tue 1 Dec, Feature Inventory items
"approval request expiry" and "withdraw own adjustment" (T23 / Decisions #19). Record: none. Status: draft.

## Problem
1. Spec Appendix A sets "Approval request expiry 72 h" and marks it **Gap (draft 14): not built**.
   A request above the threshold stays `pending` forever: a second approver can apply a correction
   days or weeks after anyone remembers why it was asked, against a balance that has moved since.
   The sidebar badge and the Pending tab keep counting requests nobody will decide.
2. The dashboard shows the requester a **Withdraw** button on their own pending request. It calls
   the reject endpoint, which answers 403 `SAME_APPROVER` because the `adjustment_second_person`
   CHECK forbids any decision by the requester of a request that needs a second person (Spec §6
   "Built (draft 14)"; Decisions T23 = #19). A requester who made a typo cannot take the request back;
   only a second person can reject it.

## Proposed outcome
1. A request still pending 72 h after it was requested expires at that instant: it can no longer be
   approved or rejected, nothing reaches the ledger, and staff see it as **Expired** (decided by
   `system`). Approve or reject after that answers a clear code (`ADJUSTMENT_EXPIRED`).
2. A requester can withdraw their own pending request with a reason (Decisions #19 option (a)):
   staff see **Withdrawn**, nothing reaches the ledger. The requester still can never approve their
   own request above the threshold.
3. Expired and withdrawn requests, like rejected ones, no longer count toward the threshold sums.

## Affected users and systems
Staff using the points dashboard (requesters, approvers), finance (fewer stale corrections), this
service (`cmd/admin`, `adjustment_requests`, admin contract), the dashboard (`web/`). App users,
tripbuddy-backend and the events contract are not affected.

## Constraints
Money rules (AGENTS.md): the ledger stays append-only and is not touched by either change; one
transaction per write; every staff action audited in the same transaction. No new job or binary:
the expiry is applied when a read or a decision meets a stale request. Times stored UTC. Committed
migrations are not edited (new migration 00017).

## Out of scope
An `expires_at` column (Spec B.1 lists it as a gap; the instant is derived from `requested_at`).
Write-offs and refunds through `adjustment_requests` (Spec B.1 gap). A reminder before expiry.
Letting a requester with only `bp.adjust` withdraw (the route keeps `bp.approve`, as today).

## Open questions
- **T23 / Decisions #19 is still `open`** (owners: Product + Finance + Engineering lead, "decide
  before the dashboard deploy"). This change implements option (a), "let a requester withdraw their
  own request". Product, Finance and the Engineering lead must confirm option (a) before merge; if
  they choose (b), drop task 2 and remove Withdraw from the dashboard instead.
- Should a requester holding only `bp.adjust` be able to withdraw? Today Withdraw needs `bp.approve`
  (`ops/dashboard.md`). Owner: Product.
