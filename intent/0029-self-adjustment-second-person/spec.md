# Spec: own-wallet adjustments need a second person (from intent.md)

## Answer to open question 1 (2026-12-09)
Yes, under decision ID26 (decided 2026-11-26; the owner chose to keep it on 2026-12-09 when asked
about the dashboard sign-in): identity issues the staff pass by exchanging the backend token
(`POST /api/v1/auth/staff/session` after `/auth/me`, identity design draft 3 lines 229, 375), and
`account_id` is the backend `users.id` (lines 76, 230, 290, 308), so the pass `sub` is the same id
as the person's app wallet. The `sub` rule below is the one that covers staff.
tripbuddy-auth#1 as coded today departs from ID26 (separate staff-realm accounts with their own
password, `internal/auth/admin_staff.go`); its owner has been told. The optional claim `app_sub`
stays as a second key: it costs nothing and covers a pass whose `sub` is not the app account.

## Requirements
1. The staff pass may carry `app_sub` (string): the staff member's own app account id, the same id
   as a wallet's `user_id`. Points reads it like `sid` and `auth_time`; absent or empty = none.
2. `POST /api/v1/admin/adjustments`: a request whose `user_id` equals the caller's `sub` or the
   caller's `app_sub` is stored `pending` with `needs_approval = true` at any amount, credit or
   debit (intent outcome 1). Threshold sums are unchanged otherwise.
3. `POST /api/v1/admin/adjustments/{id}/approve`: `SAME_APPROVER` first (unchanged); then 403
   `SELF_ADJUSTMENT` when the caller's `sub` or `app_sub` equals the request's `user_id` (the owner,
   also when signed in on another staff account). Nothing moves; the request stays pending.
4. Reject and withdraw are unchanged (intent 0022); they move nothing.
5. The `adjustment.requested` and `adjustment.approved` audit rows add `actor_app_user` (the actor's
   `app_sub`, omitted when absent) to `after`; every other key is unchanged.
6. Dashboard (intent outcome 3): the owner sees no Approve on their own wallet and the pending row
   says adjustments to your own wallet need a second person. Built with the identity sign-in
   session (#69, intent 0040), which reads `app_sub`.
7. One-off report (intent outcome 4): the read-only SQL in plan.md, run by the tech lead.

## Contract
Admin OpenAPI: create and approve descriptions name the rule; approve 403 lists `SELF_ADJUSTMENT`.
