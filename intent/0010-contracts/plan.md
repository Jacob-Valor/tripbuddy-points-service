# Plan: Contracts (from spec.md 2026-11-24)
Status: done. Accepted by: zhang, 2026-11-24.

## Files that change
`contracts/**`, `docs/openapi.json`, `scripts/openapi.sh`, `Makefile`, `.github/workflows/ci.yml`,
`internal/platform/contract/contract.go`, `internal/{api,adminapi,ledger}/contract_test.go`, `docs/events.md`, `AGENTS.md`.

## Order of work
1. Contract files. 2. Drift tests (each checked to fail on a deliberate drift). 3. Merge script, make targets, CI.

## Risks
Departed from the plan: `api.openapi.json` covers all of `cmd/api` (public + internal), not only
internal routes; upstream vectors live under `upstream/core/` (the producer is the backend).

## Proof
`go test ./internal/api/ ./internal/adminapi/ ./internal/ledger/ -run 'Contract|Vectors|Schema'`, `make openapi-diff`, `make check`.
