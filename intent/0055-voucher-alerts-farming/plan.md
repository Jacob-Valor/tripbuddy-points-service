# Plan: Voucher fraud alerts and the weekly farming report (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Files that change
- `db/migrations/00060_voucher_monitor_views.sql` (views `v_voucher_issues`, `v_voucher_redemptions`;
  index `point_entries_phone_idx`), `db/roles.sql` (`SELECT` on both views for `points_app`).
- `db/queries/monitor.sql` (`MonitorVendorRedemptions`, `MonitorVendorRedemptionsFor`,
  `MonitorVoucherUserDays`; header names 00060), `db/queries/report.sql` (`FarmingPairs`,
  `FarmingLinkedAccounts`); `make sqlc` regenerates `monitordb`, `reportdb` and adds the two views'
  models to every sqlc package (shared schema).
- `internal/monitor/vouchers.go` (new: `VoucherSettings`, `DefaultVoucher`, `VoucherMetrics`,
  `VoucherUserDay`, windows, `evaluateVouchers`), `internal/monitor/rules.go` (three rule ids,
  embedded settings and metrics, `Rules` entries, `Evaluate` calls the voucher rules),
  `internal/monitor/pgrepo/repo.go` (`voucherMetrics`, `vendorCounts`).
- `internal/platform/config/monitor.go` (five `MONITOR_VENDOR_*` / `MONITOR_VOUCHER_USER_DAY_MAX`
  bands, validated at least 1, passed on by `Settings()`).
- `internal/report/farming.go` (new: `FarmingSettings`, `FarmingDefault`, `FarmingStore`, `Farming`,
  `FarmingRows`, `LatestMonday`), `internal/report/pgrepo/repo.go` (`FarmingPairs`, `LinkedAccounts`),
  `internal/report/handler/staff.go` (`Farming` port, `FarmingReport` handler),
  `internal/server/staff/router.go` (`Deps.Farming`, route `GET /reports/farming`, `bp.report`),
  `cmd/admin/main.go` (wiring).
- `contracts/http/admin.openapi.json` (`getFarmingReport`, schemas `FarmingReport`, `FarmingRow`,
  `FarmingLink`), `docs/openapi.json` (`make openapi`).
- `web/`: `src/features/farming/` (api, pure helpers + tests, table, own en/lo locales + test),
  `src/routes/_staff/farming.tsx` + `farming.lazy.tsx`, `src/components/shell/nav.ts` and
  `SidebarNavLink.tsx` (nav item under Points, `bp.report`, G then F), `src/locales/{en,lo}.json`
  (`nav.farming`), `src/lib/api/generated/admin.ts` (`bun run types`), `src/routeTree.gen.ts`
  (build), `e2e/farming.spec.ts`.
- Tests: `internal/monitor/vouchers_test.go`, `bands_test.go` (`TestRulesListsEveryRule` metrics,
  band wording), `internal/monitor/pgrepo/vouchers_test.go`, `internal/platform/config/monitor_test.go`
  (`TestMonitorVoucherBands`), `internal/report/farming_test.go`, `internal/report/pgrepo/farming_test.go`,
  `internal/server/staff/farming_test.go` and `router_test.go` (fake farming store).
- Docs: `ops/monitor.md` (views, rules, assumptions, playbook table, §4.7 queries, runbooks
  `vendor_day_high` and `voucher_user_day_high`, env), `ops/bands.yaml`, `ops/report.md` (weekly
  farming report), `ARCHITECTURE.md`, `README.md`, `.env.example`, `docs/must-test.md`.

## Order of work
1. Migration, grants, queries, `make sqlc`.
2. Monitor settings, metrics and the three rules; table tests on every boundary (4/5 floor, exactly
   5× / 3×, 5/6 vouchers, id withheld from the public summary); adapter and Postgres test seeding the
   00014 tables directly (half-open windows, Lao-day edges, cancelled vouchers).
3. Config bands and their test; `ops/bands.yaml` and `ops/monitor.md` (the T38 tests fail first).
4. Report service, adapter, handler, route, contract, `make openapi`; unit, route and Postgres tests
   (as `points_admin`).
5. Dashboard screen, types, locales; web lint, typecheck, tests, types-diff, budget.
6. `make check`, `make plan-sync`.

## Risks
- `CREATE INDEX point_entries_phone_idx` (not `CONCURRENTLY`; goose runs in a transaction) blocks
  ledger writes while it builds; the ledger is small before launch, as for 00018.
- The report reads `vouchers` and `vendor_staff` directly: they have no owning module yet. Listed in
  ARCHITECTURE.md "Joins across modules"; it moves to the voucher module's read port when it lands.
- The linked-accounts query joins `point_entries` on phone or device id; bounded by the listed users
  and both indexes, run only when a staff member opens the page.
- The monitor reads redemptions per vendor every interval over 7 and 30 days, served by the 00014
  partial index `vouchers_redeemed_idx (received_at)`. History is read only for vendors redeemed in
  the current window or today.
- Departures from the ticket: none in behaviour. Chosen and flagged in spec.md: the 7-day all-hours
  average, the [5] floor on `vendor_day_high`, wheel vouchers counted, bands as env values.
  `vendor_day_high`'s fingerprint carries the Lao date (the alert is about one day). The share is
  sent as an integer in ‰ (`share_permille`), not D.8's one-decimal number, to keep floats out of the
  contract. `TestQueriesUseViewsOnly` needed no change: it already allows every `v_*` view.
- The first-screen web budget is at 149.0 of 150 KB gzip after the new route's search check.

## Proof
- `go test ./internal/monitor/... ./internal/report/... ./internal/server/staff/ ./internal/platform/config/`
  including `TestEvaluateVoucherRules`, `TestVendorSpikeSummary`, `TestVendorDayHighSummary`,
  `TestVoucherWindows`,
  `TestVoucherMetrics`, `TestBandsMatchRules`, `TestEveryRuleHasPlaybook`, `TestRulesListsEveryRule`,
  `TestQueriesUseViewsOnly`, `TestMonitorVoucherBands`, `TestFarmingRows`, `TestLatestMonday`,
  `TestFarmingWeek`, `TestFarmingReportOnPostgres`, `TestFarmingReportRoute`, `TestRoutesMatchContract`.
- `make check` (vet, lint, sqlc-diff, openapi-diff, tidy-check, full tests with Docker);
  `make plan-sync BASE=develop` with `Intent: intent/0055-voucher-alerts-farming`.
- `web/`: `bun install --frozen-lockfile && bun run typecheck && bun run lint && bun test && bun run
  types-diff`, `bun run budget`. `e2e/farming.spec.ts` runs in CI against the compose stack (not run
  locally).

## What the code does differently (chain integration, 2026-12-09)
- The views migration is `00060_voucher_monitor_views.sql` (renumbered 2026-12-10 into merge
  order: account lifecycle, merged before this branch, ends at 00059, and goose applies versions in
  order only). Same SQL, renamed; references updated.

## What the code does differently (review fix, 2026-12-10)
- The `vendor_day_high` summary shows the daily average with two decimals (`average`, shared with
  `vendor_spike`'s hourly average): it divided in integers, so a vendor with fewer than 30
  redemptions in 30 days read "averaged 0 a day" (`TestVendorDayHighSummary`). The rule itself was
  already exact (`n × days > factor × history`).
