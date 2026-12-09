# Intent: A staff adjustment to the requester's own wallet always needs a second person
Author: backend (Paper Plane). Origin: incident — found in a code review of `internal/adjust` on
`develop` (19f8333), 2026-12-07, and reproduced with a test against `adjust.Service`. Record: none.
Status: draft.

## Problem
A staff member can move points in or out of **their own** wallet with no second person.

1. Staff sign in through the same identity as app users: the staff token's `sub` is the person's
   user id (TechStack, Permissions: "actor = the verified user"; a ban suspends the user's grants,
   ID18). So a staff member with `bp.adjust` can file an adjustment whose `user_id` is their own.
2. Spec §6 (Admin tools) needs a **different** approver only above [1,000] points (per request, per
   user per rolling 24 h, per requesting admin per Lao day). At or below it "applies at once".
   Today such a request is approved by the requester themselves in the same call: reproduced with
   `user_id = requested_by = staff-1`, +1,000 → `status approved`, `decided_by staff-1`, balance
   1,000, no other person involved.
3. Nothing alerts. `unapproved_admin_change` (Spec §6 P1; `internal/monitor/rules.go`) fires only
   above the threshold, and `admin_adjust_day_high` (P2) only above [3,000] a day. Only the audit
   log and the ledger entry record it.
4. The spec forbids the same thing elsewhere: "no self-grant" for staff permissions (TechStack,
   Permissions, ID16), and vendor staff "can't earn or redeem at their own venue" (Business §5). It
   has no rule for adjustments to one's own wallet.

Size: up to [1,000] points (≈ 10,000 LAK at 10 LAK a point) per staff member per rolling 24 h, as
often as they like, unseen. Small per day, but it is the exact case the second-person rule exists to
stop: one person deciding money for themselves.

## Proposed outcome
1. An adjustment request whose `user_id` equals its `requested_by` **always** needs a second person,
   whatever its amount, in **both directions** (credit and debit, as the threshold counts both).
   It stays pending until a different staff member with `bp.approve` approves it, and follows the
   existing rules: `403 SAME_APPROVER` if the requester tries to approve it, withdraw by the
   requester (intent 0022), expiry after [72 h], counted in the threshold sums while pending or
   approved.
2. Staff wallets can still be corrected: another staff member files it, or the person files it and a
   colleague approves it.
3. The dashboard tells the requester why their request is waiting ("adjustments to your own wallet
   need a second person"), not just that it is pending.
4. One-off report for the product owner: every adjustment already applied where `user_id =
   requested_by` and no second person decided it (entry id, user, amount, reason, date). No
   automatic reversal; the product owner decides case by case.

## Affected users and systems
Staff using the points dashboard (requesters and approvers), the product owner and finance (the
one-off report), this service (`internal/adjust`, `cmd/admin`, admin contract if a new reason field
or code is added), the dashboard (`web/`, pending-reason text). App users, vendors, creators,
tripbuddy-backend and the events contract are not affected. The monitor keeps its rules as they are.

## Constraints
Money rules (AGENTS.md): the ledger stays append-only; one transaction per write; every staff
action audited in the same transaction. The existing database CHECK `adjustment_second_person`
already refuses a decision by the requester when `needs_approval` is true, so marking these requests
`needs_approval` is enough for the database to hold the rule; a new migration, never an edit, if a
CHECK is added. Money change: tech lead review (AGENTS.md). Spec §6 wording changes with the product
owner's acceptance; `docs/spec-source.md` names the draft.

## Out of scope
- Detecting the same person behind two staff accounts, or a staff member adjusting a relative's or
  friend's wallet (identity and HR controls, not this service).
- Write-offs and refunds through `adjustment_requests` (Spec B.1 gap): they get the same rule when
  they are built on it.
- Reversing past self-adjustments automatically.
- A new monitor rule for self-adjustments (not needed once they cannot apply alone; revisit if the
  report finds abuse).

## Open questions
1. **Answered 2026-12-09 in spec.md: yes under ID26** (the staff pass comes from exchanging the
   backend token, so `sub` is the app user id); the rule also accepts an optional claim `app_sub`. Was: is a staff `sub` always the same id as that person's app user id? Assumed yes from TechStack
   (one identity, grants on the user). If staff can hold a separate app account, this rule does not
   cover it; say so in the spec.
2. Spec §6 wording for the product owner to accept, e.g. "A request for the requesting admin's own
   wallet needs a second approver regardless of size."
3. Who runs the one-off report and where it goes (a SQL query in the PR body for the tech lead to
   run read-only, or a dashboard filter)?
