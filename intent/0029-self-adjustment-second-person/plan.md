# Plan: own-wallet adjustments need a second person (from spec.md 2026-12-09)
Status: built (PR #68). Accepted by: Jacob-Valor (product owner and tech lead), by merging PR #68.

## Files that change
- `internal/auth/jwks.go`: `Claims.AppUser` from claim `app_sub`.
- `internal/adjust/adjust.go`: own wallet (`user_id` = `sub` or `app_sub`) forces `needs_approval`;
  `Approve(ctx, id, approver, approverAppUser)` refuses `SELF_ADJUSTMENT` (owner by `sub` or `app_sub`); request and approval
  audit rows carry `actor_app_user`.
- `internal/adjust/handler/staff.go`: pass `auth.Staff(ctx).AppUser`.
- `contracts/http/admin.openapi.json`, `docs/openapi.json`, web generated types; `ops/dashboard.md`,
  `docs/must-test.md`.
- Tests: `TestOwnWalletNeedsASecondPerson`, `TestSessionClaimsParsedUnknownIgnored` (app_sub).
- Dashboard text and hidden Approve: #69 (session code).

## Order of work
1. Claim, rule, audit key, handler, tests. 2. Contract and docs. 3. Identity adds `app_sub`
   (tripbuddy-auth#1, listed in #69's dependencies).

## Risks
Works once staff passes come from the ID26 exchange (pass `sub` = backend user id): that needs
identity to build the ID26 staff routes (#69 uses them since cf0c150, verified). Until then a
pass from tripbuddy-auth#1's own staff login carries a staff-realm `sub`, and the rule covers that
staff member's wallet only through `app_sub`, which identity does not send. A staff member's other
linked app accounts (same phone or install ID) are not caught (intent: out of scope). The owner can
still reject a pending correction of their own wallet; it moves nothing and can be filed again.

## One-off report (intent outcome 4)
Read-only as `points_admin` (the only role that reads `adjustment_requests`, `db/roles.sql`); past self-adjustments applied without a second person:

```sql
BEGIN READ ONLY; -- points_admin can write this table; the report must not
SELECT r.id, r.entry_id, r.user_id, r.amount, r.reason, r.requested_at
FROM adjustment_requests r
WHERE r.status = 'approved' AND r.decided_by = r.requested_by AND r.user_id = r.requested_by
ORDER BY r.requested_at;
ROLLBACK;
```
With ID26 passes `requested_by` is the backend user id, so the query finds those self-adjustments; rows made with dev or test passes (other ids) need a manual look.

## Proof
`make check`; `go test -run 'TestOwnWalletNeedsASecondPerson|TestSessionClaimsParsed' ./internal/adjust ./internal/auth`
(each new assertion fails with its rule removed).
