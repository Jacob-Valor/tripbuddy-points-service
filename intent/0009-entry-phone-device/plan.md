# Plan: Phone and device ids (from spec.md 2026-11-24)
Status: done. Accepted by: zhang, 2026-11-24.

## Files that change
`db/migrations/00010_entry_phone_device.sql`, `db/queries/ledger.sql` (+ `ledgerdb`), `internal/earn/earn.go`,
`internal/ledger/{service.go,repo.go,device_test.go}`, `internal/ledger/pgrepo/{repo.go,device_test.go}`,
`docs/events.md`, `docs/must-test.md`.

## Order of work
1. Service tests (stored, absent, too long). 2. Migration, query, adapter, integration test.

## Risks
None found; expand-only.

## Proof
`go test ./internal/ledger/...`, `make check`.
