# Plan: Vendor payable account (from spec.md 2026-12-09)
Status: built on `feature/vendor-payable` (vendor half only). Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Files that change
As built:
- `intent/0026-party-accounts/{spec,plan}.md`.
- `db/migrations/00061_vendor_payable.sql`: vendor kind and `vendor_lak` CHECK on `point_accounts`;
  `vendor_payment_requests` (CHECKs, guard and no-truncate triggers); `vendor_payable_entries`
  (shape CHECK, unique keys, append-only triggers). Down reverses it.
- `db/migrations/00062_vendor_disputes.sql`: `vendor_disputes`, one open dispute per voucher, guard.
- `db/queries/payable.sql` (new sqlc package `payabledb`, `sqlc.yaml`); `db/queries/report.sql`
  `ReportVendorPayables`; `db/roles.sql` grants (`points_app`, `points_admin`, `points_report`).
- `internal/payable/payable.go` (rules, ports, `Service`: `RequestPayment`, `Approve`, `Reject`,
  `Get`, `List`, `Vendors`, `OpenDispute`, `CloseDispute`, `Disputes`, `PostOwed`; expiry on reads
  and decisions), `statement.go` (`BuildStatement`, `Statement`, `CSV`, `Check`, `Reconcile`,
  `PostingWindow`).
- `internal/payable/pgrepo/repo.go`: adapter; per-vendor advisory lock; owed posting in batches of
  1000 inside a transaction, after adding missing vendor accounts; statement read in one
  repeatable-read snapshot; exported `PostOwedForVoucher(ctx, pgx.Tx, voucherID, now) (bool, error)`
  for the redeem.
- `internal/payable/handler/staff.go`; `internal/server/staff/router.go` (routes, `/me` settings);
  `cmd/admin/main.go` (wiring).
- `cmd/payables/main.go` (job); `internal/platform/config/migrate.go` (`LoadPayables`,
  `PAYABLES_BATCH`); `internal/platform/pgutil` (`Payables` pool profile).
- `cmd/reconcile/main.go` (`reconcileVendors`, `errVendorMismatch`).
- `internal/report/{report.go,pgrepo/repo.go}`: `VendorPayables`, CSV lines.
- `internal/arch_test.go`: payable module and adapter, edges payable → audit, earn.
- `contracts/http/admin.openapi.json`, `docs/openapi.json` (`make openapi`).
- `web/src/features/vendors/**`, `web/src/routes/_staff/vendors/**`, nav entry, en/lo strings in
  `web/src/features/funds/locales` and `nav.vendors` in `web/src/locales`, generated
  `web/src/lib/api/generated/admin.ts`, `web/src/routeTree.gen.ts`.
- `Dockerfile` (`/payables`), `k8s/{uat,prod}/manifests.yaml` (CronJob `points-payables`),
  `k8s/README.md`, `ops/vendor-payable.md` (new), `ops/reconcile.md`, `ops/report.md`,
  `ARCHITECTURE.md`.
- Tests: `internal/payable/payable_test.go` (in-memory repo), `internal/payable/pgrepo/repo_test.go`
  (Postgres; redeemed vouchers seeded directly), `internal/server/staff/vendors_test.go`,
  `contract_test.go` enums, `router_test.go` settings, `db/vocabulary_test.go`,
  `cmd/payables/main_test.go`, `cmd/reconcile/main_test.go` (`TestReconcileVendors`),
  `internal/report/report_test.go`, `internal/ledger/pgrepo/e2e_test.go` (grants list),
  `web/src/features/vendors/vendors.test.ts`, `web/src/components/shell/nav.test.ts`.

## Order of work
1. Migrations, queries, grants; `make sqlc`.
2. Module rules and unit tests; adapter and Postgres tests.
3. Job, reconcile, report.
4. Staff routes, contract, route tests.
5. Dashboard.
6. Ops, k8s, docs.

Departures while building:
- Every write posts the vendor's missing owed lines **before** taking the vendor lock, so a vendor
  whose first voucher the job has not posted yet is found (the first version locked first and
  answered 404).
- "The vendor exists" means it has an account or a redeemed voucher.
- The CSV handler sets `X-Content-Type-Options: nosniff` (gosec G705 on the vendor id in the body).
- Review of PR #88: the kill switch `payout.all` now stops payments (spec requirement 5,
  [proposal]): `payable.Switches` port (`Off`, as the ledger's), wired to `killswitch/pgrepo` in
  `cmd/admin` and `cmd/payables`; `RequestPayment` and `Approve` read it before the transaction and
  answer 409 `PAYOUT_PAUSED` for a payment (`TestPayoutSwitchStopsPayments`). Not seeded, so no row
  = on and behaviour is unchanged until someone turns it off; `points_admin` already reads
  `kill_switches`. Contract, dashboard text (`vendors.payoutPaused`), `ops/kill-switches.md` and
  `ops/vendor-payable.md` updated.
- Review of PR #88: `OpenDispute` caps `held_lak` at what may still be paid up to the line's month
  (`Payable.Available()`, never below 0), so a dispute on a line already paid holds 0 and never
  blocks other lines (spec requirement 7, [proposal]; `TestLateDisputeHoldsOnlyWhatIsUnpaid`). No
  schema change: `held_lak >= 0` already allowed it.
- `db/roles.sql`: the vendor grants moved next to their comments (they had split the end-slice and
  entry-move comment blocks); no grant changed.
- Dashboard: `useWalletI18n` is a thin wrapper over `useScopedI18n`, like `useFundsI18n`.

## Risks
- **Owed lines lag the redeem** until intent 0034 calls the hook: the job runs hourly and every
  payment posts first, reconcile pages after [2 h], the statement shows unposted vouchers.
- **Concurrency:** two approvals at once are serialised by the per-vendor advisory lock; tested.
- **`point_accounts` grants:** `points_app` (the API's role) can now INSERT into `point_accounts`, so
  a bug there could add a budget or sponsor row too. Such a row holds nothing: balances live in
  `account_slices`, where `points_app` has no INSERT, and the queries only ever insert `vendor:` ids
  with unit `lak`. Option not taken: a SECURITY DEFINER function for the one INSERT. Raised again
  in the PR #88 review (P3) and kept as an accepted risk; the grant's comment in `db/roles.sql`
  says so.
- **Riskiest step:** the approval transaction (lock, post, re-check, decide, line, audit).
- Options not taken: `FOR UPDATE` on the vendor's `point_accounts` row (needs UPDATE grant);
  a balance cache table (sums are small per vendor and indexed); a separate vendor table (T9).

## Proof
- `make check` (vet, lint, sqlc-diff, tidy-check, all tests with Postgres 19 in testcontainers).
- Named tests: `TestPaymentNeedsASecondPersonAndNeverExceedsWhatIsOwed`, `TestApprovalRechecksWhatIsOwed`,
  `TestRefundGivesBackOnlyWhatWasPaid`, `TestRejectWithdrawAndExpire`, `TestDisputeHoldsItsLine`,
  `TestPayoutSwitchStopsPayments`, `TestLateDisputeHoldsOnlyWhatIsUnpaid`,
  `TestPostOwedIsIdempotent`, `TestStatementAddsUp`, `TestPrepare`, `TestCalendar`;
  Postgres: `TestOwedLinesPostOncePerVoucher` (concurrent jobs, hook retry, Lao month boundary),
  `TestLinesAreAppendOnly`, `TestPaymentNeedsASecondPersonOnPostgres` (CHECK, concurrent approvals),
  `TestDisputeAndStatementOnPostgres`, `TestReconcileAndReportOnPostgres`; `TestReconcileVendors`,
  `TestPayables`, `TestVendorPayableRoutes`, `TestVendorStatementCSV`,
  `TestVendorPayableVocabularyMatchesTheMigrations`.
- Rules without a test after the first build, added (`internal/payable/payable_test.go` unless noted):
  `TestExpiredRequestCannotBeDecided` (approve, reject and withdraw at 72 h − 1 s, 72 h and later:
  stored expired by system at created_at + 72 h with its audit row, every later decision 409
  `VENDOR_PAYMENT_EXPIRED`, no line); `TestRefusalsWriteNothing` (no approver / actor / requester,
  short reasons, unknown request, vendor and dispute → 422 or 404, nothing written);
  `TestGetAndVendorsExpireStale`; `TestListFilters` (limit 50 default, 200 cap, month, vendor and
  status per list); `TestPostOwedStopsWhenCancelled`; `TestStatementRefusalsAndReadiness` (15 min
  grace, ready from the 3rd at Lao midnight); `TestStatementCSV` (voucher, dispute and payment rows,
  quoting); Postgres: `TestExpiryAndLookupsOnPostgres` (the SQL read expiry at exactly 72 h, decision
  expiry, unknown and non-UUID ids); routes: `TestVendorPayableErrorMappings` (status and
  `error.code` of every route's refusals, 500 without the storage text, 503 `SERVICE_BUSY`),
  `TestVendorPaymentWithdrawMessage`. Per-file coverage (full suite, `-coverpkg` over
  `internal/...` and `cmd/...`): see the PR body. The `return err` lines for storage failures stay
  uncovered: the in-memory repo has no failure injection.
- Web: `bun run typecheck && bun run lint && bun test && bun run types-diff`; `bun run build && bun run budget`:
  the vendor pages are lazy routes (`vendors/index.lazy.tsx`, `vendors/$vendorId.lazy.tsx`, own
  chunks); the first screen carries only their route entries, the nav item and its icon (+0.7 KB gzip
  against `develop` at 4b62b38: 148.5 → 149.2 KB of 150 KB).
- `make plan-sync BASE=develop` with the PR body naming this intent.

## What the code does differently (chain integration, 2026-12-09)
- Migrations are `00061_vendor_payable.sql` and `00062_vendor_disputes.sql`: account lifecycle
  (00057-00059) and the voucher views (00060) sit below this branch, and our unmerged Step 1a
  migrations start at 00050 since the team's creator cash work takes 00029-00031 (2026-12-09).
- The dashboard's "G then" letter for Vendor payables is `p`: `v` already opens Reviews (intent
  0050, earlier in the merge order). `goto.test.ts` checks every page has its own letter.
- `TestExpiryAndLookupsOnPostgres` starts with `testpg.DSN(t)` like the other tests of
  `internal/payable/pgrepo`, so `make test-short` skips it instead of panicking without Docker.
- First-screen budget: on top of reviews, user status and voucher alerts the first screen reached
  150.1 KB gzip, over 150. The wallet screens' 100 `wallet.*` texts moved from the main
  dictionaries to `web/src/features/wallets/locales` (`useWalletI18n` over `useScopedI18n`, loaded
  with the wallet route chunks, as user status does), bringing it to 147.5 KB and leaving room for the later branches.
