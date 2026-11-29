# Plan: JWKS tokens (from spec.md 2026-11-24)
Status: done. Accepted by: zhang, 2026-11-24.

## Files that change
`internal/platform/authn/{authn.go,authn_test.go,jwks.go,jwks_test.go}`, `internal/api/{router.go,wallet.go,api_test.go}`,
`internal/ledger/pgrepo/e2e_test.go`, `internal/config/{api.go,api_test.go}`, `cmd/api/{main.go,tokens_test.go}`,
`scripts/{mint-jwt.sh,test-keys.sh,README.md}`, `.env.example`, `.gitignore`, `README.md`, `docs/must-test.md`, `AGENTS.md`.

## Order of work
1. KeySet tests and code. 2. `VerifyAccess` replaced by `authn.HS256` (same tests). 3. Config. 4. `api.Deps.Tokens`. 5. Scripts (checked: a script-minted EdDSA token verifies in Go).

## Risks
Departed from the plan: `VerifyAccess` removed (not kept) — `authn.HS256` covers it with the same cases.

## Departures (2026-11-29, fix/jwks-fetch-outside-lock)
- `KeySet` downloaded the JWKS while holding its mutex (up to the 5 s fetch timeout), so every
  token verify on the pod waited while identity was slow, even with the key already held. The
  download now runs outside the lock (`TestSlowRefreshDoesNotBlockKnownKeys`). A request whose
  `kid` is unknown while a download runs waits for it instead of being refused
  (`TestColdStartWaitsForFetchInFlight`), and the download ignores the starting caller's
  cancellation, since the waiters share it (`TestCancelledStarterDoesNotFailWaiters`). Refetch
  limits (`KeySetMinRefetch`, `KeySetMaxAge`) and stale-if-error (ID6) are unchanged.

## Proof
`go test -short ./internal/platform/authn/ ./internal/config/ ./cmd/api/ ./internal/api/`, `make check`.
