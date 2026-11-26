# Plan: Per-staff-user rate limit in the staff API (from spec.md 2026-11-26)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `internal/platform/ratelimit/ratelimit.go` (new) and its test.
- `internal/platform/httpx/errors.go` (`TooManyRequests`) and `errors_test.go`.
- `internal/adminapi/router.go` (`Limits`, `Deps.Limits`, `limit` middleware), `router_test.go`
  (routers get the default limits), `ratelimit_test.go` (new), `contract_test.go`.
- `internal/config/admin.go` (`STAFF_*`) and `admin_test.go`; `cmd/admin/main.go` (wiring) and
  `main_test.go`.
- `contracts/http/admin.openapi.json` (429 on every staff operation), `docs/openapi.json`
  (`make openapi`).
- Docs: `README.md`, `AGENTS.md`, `.env.example`, `docs/must-test.md`, `ops/dashboard.md`,
  `k8s/README.md`.

## Order of work
1. `ratelimit` with unit tests on an injected clock (burst, refill, refusal costs nothing, keys
   independent, eviction).
2. `httpx.TooManyRequests` in the backend's 429 shape.
3. Middleware after `requireStaff`, config, wiring; router tests and the end-to-end check.
4. Contract, `make openapi`, docs.

## Risks
- Per pod, not per cluster: documented; the ingress 5 rps cap bounds the total.
- No new dependency: `golang.org/x/time/rate` is not in `go.mod`, and a GCRA bucket is ~40 lines
  with an exact eviction rule (bucket full again = same as unknown).
- The sweep walks the whole map once per refill period (30 s for writes, 60 s for reads) under the
  lock; the map holds only subjects seen in the last two periods, so it stays small.
- Departed from the ticket: the code is `RATE_LIMIT_EXCEEDED` (tripbuddy-backend's code, one
  vocabulary for clients) rather than `RATE_LIMITED`. Read burst equals the read rate (the ticket
  gave no read burst).

## Proof
- `internal/platform/ratelimit`: `TestBurstThenRefill`, `TestRefusalCostsNothing`,
  `TestKeysAreIndependent`, `TestIdleKeysAreEvicted`, `TestNewRefusesEmptyRule`.
- `internal/platform/httpx`: `TestTooManyRequests`.
- `internal/adminapi`: `TestStaffWriteLimit`, `TestStaffReadLimit`, `TestUnauthenticatedIsNotLimited`,
  `TestStaffRoutesDocumentRateLimit`, existing router and contract tests.
- `internal/config`: `TestLoadAdminDefaults`, `TestLoadAdminRejects`.
- `cmd/admin`: `TestStaffApproveFlowEndToEnd` (Postgres, real EdDSA tokens; sixth write at once → 429).
- `go build ./...`, `go vet ./...`, `make lint`, `make sqlc-diff`, `make openapi-diff`, `make check`.
