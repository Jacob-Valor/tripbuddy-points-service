# Plan: Vouchers meet the account lifecycle (from spec.md 2026-12-09)
Status: draft. Accepted by: <tech lead>, <date>.

Branch `feature/voucher-lifecycle` = `feature/voucher-spend` + a merge of
`feature/account-lifecycle` + this change. After both are merged into develop, rebase it onto
develop (the merge commit disappears) and open the PR.

## Files that change
- `internal/ledger/voucher.go`: `IssueState.UserRefusal`, codes `DELETION_PENDING`, `UNDER_AGE`,
  `AGE_UNKNOWN`, `CancelUserDeleted`, reason text.
- `internal/ledger/voucher_service.go`: `issueState` calls `SpendRefusal`; `VoucherTx.OpenVouchersOfUser`.
- `internal/ledger/voucher_events.go`: `min_age` 13–18.
- `internal/ledger/deletion.go`: `cancelOpenVouchers`, `DeletionRun.VouchersCancelled`.
- `db/queries/ledger.sql` (+ `ledgerdb`): `DeletionsDue` includes open-voucher holders; `OpenVouchersOfUser`.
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
