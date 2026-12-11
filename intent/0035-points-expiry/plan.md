# Plan: Points expiry after 12 months without activity (from spec.md 2026-12-08)
Status: built (PR #60). Accepted by: Jacob-Valor (product owner and tech lead), by merging PR #60.

## Files that change
- `db/queries/ledger.sql` (+ generated `ledgerdb`): `ExpiryCandidates`, `CountUserExpiries`.
- `internal/ledger/expiry.go`: cutoff, rule_key, ports, `Expirer` (dry run, refusal, cap, one
  transaction per user through `Service.PostEntry`).
- `internal/ledger/pgrepo/expiry.go`: the adapter.
- `internal/platform/config/migrate.go`: `Expiry`, `LoadExpiry`; `internal/platform/pgutil`: profile
  `Expire`.
- `cmd/expire/main.go`: wiring and the summary log line.
- Tests: `internal/ledger/expiry_test.go`, `internal/platform/config/expiry_test.go`,
  `cmd/expire/main_test.go` (Postgres), `pgutil_test.go` (profile bounded).
- Deploy and docs: `Dockerfile`, `ci.yml` step name, `docker/compose.yaml` (`expire` tool),
  `k8s/uat/manifests.yaml` (CronJob, dry run), `k8s/README.md`, `ops/expiry.md`.

## Order of work
1. Queries and sqlc.
2. Rules and ports with in-memory unit tests.
3. Adapter, config, profile, `cmd/expire` with the Postgres test.
4. Image, compose, UAT CronJob, runbook.

## Risks
- Riskiest step: the applied run in a real database. Mitigated by the dry-run default, the reconcile
  refusal, the cap and the per-user re-check under the lock.
- Departures from the assignment wording: rule_key follows Spec B.1 (`wallet:…:{seq}`) instead of a
  date in the key; idempotency comes from the zero balance and the unique key. No kill switch is
  checked: the Spec ties none to expiry and no new key may be added; the reconcile refusal is the
  incident guard instead.
- Not chosen: listing candidates under one long transaction (would lock wallets for the whole run).

## Proof
- `go test -count=1 ./internal/ledger ./internal/platform/config ./internal/platform/pgutil ./cmd/expire`
  (unit: Lao boundary, month ends clamped (29 Feb, 31 Mar), inactive vs active, zero balance, idempotent rerun and seq 2, dry run, cap,
  re-check under lock, refusal on mismatch, shadow emptied; Postgres: dry run, applied twice,
  wallets 0, funder accounts 0, reconcile and funder reconcile clean).
- `make check`; cover-check floors for `./internal/earn ./internal/ledger`; `make plan-sync`.
