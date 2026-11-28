# Plan: Identity token checks, stale-if-error keys and staff MFA in the staff API (from spec.md 2026-11-26)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `internal/platform/authn/jwks.go` (issuer, leeway, `iat`, kid format, stale-if-error, `sid` /
  `amr` / `auth_time` claims), `jwks_test.go`.
- `internal/config/api.go` (`JWKS` settings and check), `admin.go` (`JWKS`, `STAFF_REQUIRE_TOTP`,
  `STEP_UP_MAX_AGE`), `api_test.go`, `admin_test.go`.
- `internal/adminapi/router.go` (`StaffAuth`, `Deps.Now`, `sid` and MFA in `requireStaff`,
  `freshAuth`, `stepUp`), `handlers.go` (`putKillSwitch` step-up on `off: false`), `router_test.go`.
- `cmd/api/main.go`, `cmd/admin/main.go` (wiring), `cmd/api/tokens_test.go`, `cmd/admin/main_test.go`.
- `contracts/http/admin.openapi.json`, `docs/openapi.json` (`make openapi`),
  `web/src/lib/api/generated/admin.ts` (`bun run types`).
- `web/src/lib/api/errors.ts` (+ `errors.test.ts`), `web/src/components/queryError.ts` (+ test),
  `QueryState.tsx`, `ReasonDialog.tsx`, `features/adjustments/components/{DecisionButtons,NewAdjustmentDialog}.tsx`,
  `features/reports/components/ReportTable.tsx`, `locales/{en,lo}.json`, `e2e/fixtures/login.ts`.
- `scripts/mint-jwt.sh`, `test-keys.sh`, `smoke.sh`, `scripts/README.md`; `docker/compose.yaml`;
  `k8s/{uat,prod}/manifests.yaml`, `k8s/README.md`.
- Docs: `README.md`, `AGENTS.md`, `.env.example`, `docs/must-test.md`, `ops/dashboard.md`,
  `ops/kill-switches.md`.

## Order of work
1. `authn`: claims, then issuer / leeway / `iat`, kid format before the cache, stale-if-error with an
   injected clock; tests for each (wrong `iss`, 20 s / 40 s, bad kid with zero fetches, 23 h / 25 h).
2. Config and wiring in both binaries; config tests.
3. Staff API: `sid`, MFA flag, step-up; router tests for flag on/off, old / missing / fresh
   `auth_time`, switch off always allowed; end-to-end approve with a stale token on Postgres.
4. Contract, `make openapi`, web types; dashboard text and tests.
5. Dev scripts, compose, manifests; docs and runbooks.

## Risks
- Every EdDSA token without `iss`, with a non-`YYYY-MM-<n>` kid or (staff) without `sid` is now
  refused: identity must issue exactly the draft 3 shape before stage 1. Dev keys named `dev-1`
  stop working; `scripts/test-keys.sh` now makes `2026-11-1`.
- `STAFF_REQUIRE_TOTP` on before identity issues `amr` locks every staff member out; the runbook
  orders the flip after identity's gate.
- Not taken: step-up on the immediate-apply path ≤ 1,000 ([optional] in ID13) and on the internal
  HMAC kill-switch route (no user token; the backend admin screen must step up itself).
- Departure from the spec: none.

## Proof
`go build ./...`, `go vet ./...`, `make lint`, `make sqlc-diff`, `make openapi-diff`,
`make k8s-check`, `go test` on `internal/platform/authn`, `internal/config`, `internal/adminapi`,
`cmd/api`, `cmd/admin`, `internal` (Postgres via testcontainers), `bun test`, `bun run lint`,
`bun run typecheck`, `bun run types-diff`, then `make check`. Named tests: `TestEdDSARejects`,
`TestExpiryLeeway`, `TestMalformedKidRefusedWithoutFetch`, `TestSessionClaimsParsedUnknownIgnored`,
`TestStaleIfErrorKeepsLastGoodKeys`, `TestJWKSNeedsIssuerAndStaleWindow`, `TestLoadAdminRejects`,
`TestMFARequiredOnlyWithFlag`, `TestStepUpRequired`, `TestStaffApproveFlowEndToEnd`.
