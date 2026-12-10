# Plan: No-points test group (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Files that change
- `db/migrations/00058_deletion_test_group.sql` (with intent 0053), `db/roles.sql`,
  `db/queries/ledger.sql` (`TestGroupRun`, `TestGroupMember`, `TestGroupCounts`,
  `InsertTestGroupMember`, `InsertTestGroupChange`, `LastTestGroupStart`, `LockTestGroup`); `make sqlc`.
- `internal/earn/lifecycle.go`, `internal/earn/settings.go` (`TestGroup`), `internal/earn/campaign.go`.
- `internal/ledger/lifecycle.go` (`inTestGroup` in `EarnRefusal`), `internal/ledger/testgroup.go`
  (new: `TestGroups`, `TestGroupView`), `internal/ledger/pgrepo/lifecycle.go`.
- `internal/ledger/handler/staff_testgroup.go` (new), `internal/server/staff/router.go`,
  `cmd/admin/main.go`.
- Contracts: `contracts/http/admin.openapi.json` (`/api/v1/admin/test-group`, `TestGroup`,
  `TestGroupSplit`), `docs/openapi.json`, `web/src/lib/api/generated/admin.ts` (`bun run types`).
- Docs: `ops/test-group.md` (new), `docs/events.md`, `docs/must-test.md`, `README.md`,
  `ARCHITECTURE.md` (tables, departure).
- Tests: `internal/earn/lifecycle_test.go`, `internal/ledger/lifecycle_test.go`,
  `internal/ledger/deletion_test.go` (TestGroups service), `internal/server/staff/testgroup_test.go`,
  `internal/server/staff/contract_test.go`, `internal/ledger/pgrepo/e2e_lifecycle_test.go`,
  `db/vocabulary_test.go`.

## Order of work
1. Tables and queries. 2. Pure rules in `earn`. 3. Assignment and refusal in `EarnRefusal`.
4. Staff service, handler, routes, OpenAPI, web types. 5. Tests and docs.

## Risks
- A missing assignment path (a rule that does not call `EarnRefusal`) would pay test users: every
  earn rule on this branch calls it; new rules must too.
- No dashboard screen yet: staff use the API (the generated types are in `web/`).
- Departed from the spec: none.

## Proof
`make check`; web `bun run typecheck && bun run lint && bun test && bun run types-diff`. Named
tests: `docs/must-test.md` "Account lifecycle (intents 0052-0054)".

## What the code does differently (integration with reviews and the streak, 2026-12-09)
`EarnRefusal` now also refuses reviews (event and flagged approval) and streak opens; migration
00059 widens the review and streak outcome CHECKs. Details: `intent/0052-age-check/plan.md`.
A paused streak open assigns nobody (it asks `stateRefusal` with `Paused`), like a paused post:
only a first sight that could pay assigns (`TestStreakPausedAssignsNoTestGroup`).
