# Plan: Package per area (from intent.md 2026-11-23)
Status: built; merged to develop in #6 (2026-11-28); its layout was replaced by intent 0020. No
spec.md: no behaviour changes; this plan is the design. Written before the code (2026-11-23).

## Target tree
```
cmd/        api · migrate (up|down|status|roles) · monitor · reconcile     wiring only
internal/
  arch_test.go           table of forbidden import edges
  config/                api.go (Load), monitor.go (LoadMonitor + validation moved from cmd/monitor)
  earn/                  unchanged
  ledger/                posting, wallet, reconcile (Reconcile → Summary); port: Repo/Tx/Reader + Switches
    pgrepo/  pgrepo/ledgerdb/        (sqlc package for db/queries/ledger.sql)
  killswitch/            keys, validation, List/Set service, port
    pgrepo/  pgrepo/killswitchdb/    (sqlc for db/queries/kill_switches.sql)
  monitor/               unchanged rules/lifecycle
    pgstore/ pgstore/monitordb/      (sqlc for db/queries/monitor.sql — views + monitor_* tables only)
  api/                   events.go wallet.go admin_switches.go router.go (split by feature)
  platform/{authn,httpx,telegram,telbiz}   testpg/
db/migrations/00006_reporting_views.sql    views the monitor reads
```
`internal/store` is removed.

## Order of work
1. Kill switches out of `ledger` into `internal/killswitch` (+ `pgrepo`). `ledger` gets a narrow port
   `Switches { Off(ctx, keys ...string) ([]string, error) }`, checked **before** the event
   transaction; a switch applies to events received after its change commits (documented).
2. `ledger.Reconcile(ctx, Reader) (Summary, error)`; new `cmd/reconcile` (exit 1 on mismatch);
   `migrate reconcile` removed (clean cutover: smoke, runbook, Dockerfile, compose updated).
3. Migration 00006: views `v_earn_entries` (user_id, category, amount, action_day, created_at for
   type = earn), `v_inbound_events` (received_at), `v_wallet_ledger_mismatch` (same as
   ReconcileWallets); grants SELECT to `points_app` in `roles.sql`. `monitor.sql` selects only from
   `v_*` and `monitor_*`; a test fails if it names any other table.
4. sqlc: one `sql:` entry per area → `ledgerdb`, `killswitchdb`, `monitordb`; delete `internal/store`;
   update `.golangci.yml` exclusions, protect-paths hook, docs.
5. Monitor config → `internal/config/monitor.go`.
6. Arch test: forbidden edges — api ↛ pgrepo/pgstore/*db/store; ledger ↛ monitor/killswitch(impl);
   monitor ↛ ledger, killswitch; killswitch ↛ ledger, monitor; platform ↛ any domain package;
   only cmd/* imports adapters (pgrepo/pgstore); domain packages stay pure (existing rule).
7. `make check` = vet lint sqlc-diff tidy-check test; CI calls `make` where it can.
8. Docs: draft 11 → draft 12 through one place (`docs/spec-source.md`); AGENTS/README/runbooks/
   must-test/hook updated to the new paths and binary.

## Risks
Moving the switch check outside the transaction: an event racing a switch change may still earn —
acceptable (switch is for stopping damage, not exact cut-off) and documented. Large rename: run
`make check` and `make smoke` at the end.

## Proof
`make check` (all existing tests pass under new paths), new arch edges test, monitor-views test,
`make smoke` (switch off → paused, on → awarded, `/reconcile` exit 0), docs reconcile (no stale
paths, every test name mapped).
