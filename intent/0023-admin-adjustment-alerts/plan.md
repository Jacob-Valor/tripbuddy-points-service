# Plan: Alerts on staff point changes (from spec.md 2026-12-01)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `db/migrations/00018_admin_adjustment_views.sql` (view `v_admin_entries`, two partial indexes),
  `db/roles.sql` (`SELECT` on the view for `points_app`).
- `db/queries/monitor.sql` (`MonitorAdminEntriesSince`); `make sqlc` regenerates
  `internal/monitor/pgrepo/monitordb` and adds the view's model to every sqlc package (shared schema).
- `internal/monitor/rules.go` (rules, `Settings` fields and defaults, `AdminSince`,
  `Metrics.AdminEntries`, `AdminEntry`, `Evaluate`, `Rules`), `internal/monitor/pgrepo/repo.go`
  (`Metrics` loads the entries).
- `internal/platform/config/monitor.go` (`ADJUST_APPROVAL_THRESHOLD`).
- Tests: `internal/monitor/rules_test.go` (`TestEvaluateAdminRules`, `TestAdminSince`),
  `bands_test.go` (`TestRulesListsEveryRule`, band wording), `pgrepo/admin_test.go`
  (`TestAdminEntryMetrics`), `internal/platform/config/monitor_test.go`
  (`TestMonitorApprovalThresholdMatchesAdmin`).
- Docs: `ops/monitor.md` (views, rules, playbook table, runbooks `unapproved_admin_change` and
  `admin_adjust_day_high`, env), `ops/bands.yaml`, `ops/kill-switches.md`, `docs/must-test.md`,
  `ARCHITECTURE.md`, `README.md`, `.env.example`.

## Order of work
1. View and grant; query; `make sqlc`.
2. Settings, metrics and both rules in `Evaluate`; table tests on the boundaries (1000/1001 both
   directions, 3000/3001, 17:00 UTC, no ids in public summaries).
3. Adapter; integration test with real two-person adjustments from the `adjust` service next to
   hand-written entries (forged and mismatched `approval_id`, a request applied alone above the
   threshold, an entry before the window).
4. Config; `ops/bands.yaml`, runbooks and the other docs.

## Risks
- The view joins two modules' tables; it is the published read model the monitor may use
  (ARCHITECTURE.md "Joins across modules"), and `TestQueriesUseViewsOnly` still holds.
- `CREATE INDEX` on `point_entries` (not `CONCURRENTLY`, goose runs it in a transaction) blocks
  ledger writes while it builds; the ledger is small before launch. Without it the monitor would
  scan the whole ledger every interval.
- Threshold drift between `cmd/admin` and `cmd/monitor`: same env name, default and check, a test
  comparing both loaders, and a line in `.env.example` and `ops/monitor.md`. The k8s manifests set
  neither, so both use 1000.
- Departures from the ticket: none in behaviour. The approval check also requires the request's
  user and amount to match the entry and is done in the view (`approval_problem`), so the on-call
  message says why. Rule 2 counts every entry a request applied, by the requester, whether or not
  a second person approved it. Not taken: a separate cumulative-limit check (intent open question),
  an env for the 3,000 limit (no other band is env-driven).

## Proof
- `go test ./internal/monitor/... ./internal/platform/config/ ./internal/ ./db/ ./cmd/monitor/
  ./internal/adjust/...` (Postgres via testcontainers), including `TestEvaluateAdminRules`,
  `TestAdminSince`, `TestAdminEntryMetrics`, `TestQueriesUseViewsOnly`, `TestBandsMatchRules`,
  `TestEveryRuleHasPlaybook`, `TestRulesListsEveryRule`, `TestMonitorApprovalThresholdMatchesAdmin`,
  `TestForbiddenEdges`.
- `make sqlc`, `go build ./...`, `go vet ./...`, `make lint`; `make check` at the join.
