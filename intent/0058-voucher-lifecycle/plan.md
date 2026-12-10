# Plan: Vouchers meet the account lifecycle (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

Branch `feature/voucher-lifecycle` sits on `feature/voucher-staff` in the Step 1a merge chain
(account-lifecycle is below it, so no merge of it any more). It merges after voucher-staff and is
rebased onto develop after each merge below it.

## Files that change
- `internal/ledger/voucher.go`: `IssueState.UserRefusal`, codes `DELETION_PENDING`, `UNDER_AGE`,
  `AGE_UNKNOWN`, `CancelUserDeleted`, reason text.
- `internal/ledger/voucher_service.go`: `issueState` calls `SpendRefusal`; `VoucherTx.OpenVouchersOfUser`.
- `internal/ledger/voucher_events.go`: `min_age` 13–18.
- `internal/ledger/deletion.go`: `cancelOpenVouchers`, `DeletionRun.VouchersCancelled`.
- `db/queries/ledger.sql` (+ `ledgerdb`): `DeletionsDue` includes open-voucher holders and the
  points in their open vouchers (`open_voucher_points`); `OpenVouchersOfUser`.
- `internal/ledger/pgrepo/voucher.go`; `cmd/deletion/main.go` (log field).
- Contracts: `reward.upserted` schema `min_age` max 18 + vector `invalid-age-over-18`; OpenAPI codes.
- Docs: `docs/events.md`, `ops/deletion.md`.
- Tests: `voucher_test.go` (refusal table), `voucher_service_test.go` (lifecycle refusals,
  deletion cancels vouchers, failure rollback), `deletion_test.go` (fake query), `contract_test.go`,
  `pgrepo/e2e_voucher_test.go` (HTTP refusals; deletion with shadow on).

## Proof
`make check`; `make cover-check`; the tests above on Postgres.

## What the code does differently from the spec
Nothing.

## What the code does differently (review fixes, 2026-12-10)
- A dry run's `due_points` counted wallet balances only; points in open vouchers, which an applied
  run refunds and then forfeits, were left out. `DeletionDue.OpenVoucherPoints` (the sum of the
  open vouchers' `cost_points`, read by `DeletionsDue`) is now added to `DuePoints`, an upper bound
  (a refund pays down an open write-off first). Comments on `DeletionDue`, `DeletionsDue` and
  `DeletionRun` and `ops/deletion.md` say so. Tests: the dry run in
  `TestDeletionCancelsOpenVouchers` (in memory) and the candidate read in
  `TestVoucherDeletionForfeit` (Postgres).
