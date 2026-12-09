# Plan: own-wallet adjustments need a second person (from spec.md 2026-12-09)
Status: draft. Accepted by: <tech lead>, <date>.

## Files that change
- `internal/auth/jwks.go`: `Claims.AppUser` from claim `app_sub`.
- `internal/adjust/adjust.go`: `NewRequest.RequesterAppUser` forces `needs_approval`;
  `Approve(ctx, id, approver, approverAppUser)` refuses `SELF_ADJUSTMENT`.
- `internal/adjust/handler/staff.go`: pass `auth.Staff(ctx).AppUser`.
- `contracts/http/admin.openapi.json`, `docs/openapi.json`; `ops/dashboard.md`, `docs/must-test.md`.
- Tests: `TestOwnWalletNeedsASecondPerson`, `TestSessionClaimsParsedUnknownIgnored` (app_sub).

## Order of work
1. Claim, rule, handler, tests. 2. Contract and docs. 3. Identity PR for the claim (separate).

## Risks
Inactive until identity sends `app_sub`; nothing changes before that. A staff member with a second
app account (other phone) is not caught: linked accounts are out of scope.

## Proof
`make check`; `go test -run 'TestOwnWalletNeedsASecondPerson|TestSessionClaimsParsed' ./internal/adjust ./internal/auth`.
