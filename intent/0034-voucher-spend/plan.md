# Plan: Voucher spend (Phase 1a) (from spec.md 2026-12-09)
Status: draft. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Files that change
- `db/migrations/00050_voucher_spend.sql`: `voucher_issue_requests`, `write_off_recoveries`,
  `vouchers_user_vendor_idx`, append-only triggers. `db/roles.sql`: grants (`points_app`
  SELECT/INSERT on both; `points_admin` on recoveries).
- `db/migrations/00051_voucher_issue_switch.sql` (review of #82): kill switch `redeem.issue` in
  `kill_switches_key_check`, seeded on with its audit row; `internal/killswitch/killswitch.go`
  (`KeyPattern`), its grammar test and `db/vocabulary_test.go` follow.
- `db/queries/ledger.sql` (+ generated `ledgerdb`; every sqlc `models.go` gains the two tables):
  snapshot upserts, reward/voucher locks, counts, voucher insert/close/redeem, scans, write-off
  balance and recoveries, open and expired voucher lists.
- `internal/ledger/voucher.go` (rules: settings, codes, refusal order, scan result order),
  `voucher_service.go` (ports, `Vouchers`: Issue, Cancel, Redeem, UserVouchers, ExpireVouchers;
  `Service.refundVoucher`), `voucher_events.go` (`reward.upserted`, `vendor.staff_changed`,
  `vendor.closed` in the intake).
- `internal/ledger/pgrepo/voucher.go`: the adapter.
- `internal/ledger/handler/vouchers.go`; `internal/server/public/router.go` mounts it behind
  `RequireUser`; `cmd/api/main.go` wires `ledger.NewVouchers`.
- `cmd/expire-vouchers/main.go`; `internal/platform/config/migrate.go` (`LoadVoucherExpiry`);
  `pgutil` profile `ExpireVouchers`.
- Contracts: `contracts/http/api.openapi.json` (+ `docs/openapi.json`), three event schemas and
  ten vectors in `contracts/events/`.
- Deploy and docs: `Dockerfile`, `ci.yml` step name, `docker/compose.yaml`, `k8s/uat/manifests.yaml`
  and `k8s/prod/manifests.yaml` (CronJob `points-expire-vouchers`, review of #82), `k8s/README.md`,
  `ops/voucher-expiry.md`, `ops/kill-switches.md` (`redeem.*` live, `redeem.issue`),
  `docs/events.md`, `ARCHITECTURE.md`.
- Tests: `internal/ledger/voucher_test.go` (table tests), `voucher_service_test.go` +
  `memvoucher_test.go` (service on the in-memory repo: every branch, injected storage failures roll
  back; keeps the ledger coverage floor), `contract_test.go` (vectors),
  `internal/server/public/vouchers_test.go` (handlers), `internal/ledger/pgrepo/e2e_voucher_test.go`
  (Postgres, HTTP), `cmd/expire-vouchers/main_test.go` (Postgres as `points_app`).

## Order of work
1. Migration, grants, queries, `make sqlc`.
2. Pure rules and their table tests.
3. Service, events, adapter; handlers and router; OpenAPI and event contracts.
4. Postgres tests through HTTP; expiry command and its test; deploy files and runbooks.
5. `make check`, cover-check, plan-sync.

## Risks
- Lock order: every path locks the wallet before the voucher (cancel and expiry read the owner
  first). A wrong order would deadlock under load, not lose money (one side gets `SERVICE_BUSY`).
- Snapshot events have no producer yet: until tripbuddy-backend sends them there is nothing to
  issue. The contract is the hand-off.
- Money change: tech-lead review required.

## Proof
- `go test ./internal/ledger/... ./internal/server/public/ ./cmd/expire-vouchers/` (Postgres):
  core loop through HTTP (issue, replay, refusal of a second voucher, redeem, duplicate scan, scan
  id reused, staff check, lists), every refusal with the wallet unchanged, four concurrent issues
  give one voucher, cancel window and lock, write-off pay-down, expiry once, `vendor.closed`
  refund spendable at once, `redeem.vendor.<id>` off, `redeem.issue` off (409 `ISSUE_PAUSED`,
  replay still answered), stale snapshot versions, contract vectors, funder reconcile clean with
  the shadow on; a voucher whose expiry fails is skipped, the next one expires and the job exits 1.
- `make check`.

## What the code does differently from the spec
Nothing. Ledger own-package coverage 95.7 % (develop 95.5 %).

Review of #82 (Rv82) changed the spec with the code, each marked in `spec.md`:
- `redeem.issue` (migration 00051, seeded on) stops issue; 409 `ISSUE_PAUSED`; read before the
  transaction, checked after the stored-request replay. **[proposal]** for the product owner: name,
  seeded on, 409 and the replay rule.
- A scan answer carries the voucher, and `scan.voucher_id`, only when `redeemed` (and on its replay);
  any other result answers `voucher_id: null` (review round 2; the stored row keeps the match).
- `ExpireVouchers` records a failing voucher in `ExpireRun.Failed` and goes on; a stop (context
  cancelled) or a failed list still ends the run. `cmd/expire-vouchers` logs each failure and exits
  1 at the end. Production runs the hourly CronJob too.
