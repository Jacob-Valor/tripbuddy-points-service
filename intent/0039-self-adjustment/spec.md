# Spec: own-wallet adjustments need a second person (from intent.md)

## Requirements
1. The staff pass may carry `app_sub` (string): the staff member's own app account id, the same id
   as a wallet's `user_id`. Points reads it like `sid` and `auth_time`; absent or empty = none.
2. `POST /api/v1/admin/adjustments`: when `user_id == app_sub` of the caller, the request is stored
   `pending` with `needs_approval = true` at any amount (threshold sums unchanged otherwise).
3. `POST /api/v1/admin/adjustments/{id}/approve`: refused with 403 `SELF_ADJUSTMENT` when the
   caller's `app_sub` equals the request's `user_id`, before anything moves; the request stays
   pending. `SAME_APPROVER` is checked first and is unchanged.
4. Reject and withdraw are unchanged (rejecting a correction of one's own wallet moves nothing).
5. The `adjustment.requested` and `adjustment.approved` audit rows add `actor_app_user` (the actor's
   `app_sub`, omitted when absent) to `after`; the other keys are unchanged.

## Contract
Admin OpenAPI: create and approve descriptions name the rule; approve 403 lists `SELF_ADJUSTMENT`.
