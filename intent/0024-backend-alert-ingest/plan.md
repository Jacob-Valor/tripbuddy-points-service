# Plan: Alerts reported by tripbuddy-backend (from spec.md 2026-12-01)
Status: built. Accepted by: <name>, <date>.

## Files that change
- `internal/monitor/external.go` (new): `RuleDeadLetter`, `External`, `IsExternal`, `Report`,
  `Ingest`, `ReportStore`, validation; `rules.go` (`ExternalStaleAfter` [30 min] in `Settings`,
  `dead_letter` in `Rules`); `lifecycle.go` (`Sync` takes the stale cutoff, `Changes.Stale`,
  `ResolvedText` stale line); `monitor.go` (`Store.ResolveStaleAlert`, `Tick` resolves stale ones).
- `internal/monitor/handler/internal.go` (new, `Internal.Post`); `staff.go` package comment.
- `db/queries/monitor.sql` (three queries) → `make sqlc`; `internal/monitor/pgrepo/repo.go`
  (`FireExternal`, `ResolveExternal`, `ResolveStaleAlert`).
- `internal/server/public/router.go` (`Alerts` dep, one row in `signed`); `cmd/api/main.go`
  (wiring); `internal/arch_test.go` (public → monitor edge narrowed to public → `monitor/notify`).
- Tests: `internal/monitor/external_test.go` (new), `lifecycle_test.go`, `monitor_test.go`
  (memStore), `bands_test.go`; `internal/server/public/alerts_test.go` (new), `api_test.go`;
  `internal/monitor/pgrepo/external_test.go` (new, integration).
- Contract and docs: `contracts/http/api.openapi.json`, `docs/openapi.json` (`make openapi`),
  `contracts/README.md`, `docs/events.md` §9 (and §2 pointer), `ops/monitor.md` ("External alerts",
  rule and playbook rows), `ops/bands.yaml`, `docs/must-test.md`, `README.md`, `ARCHITECTURE.md`.

## Order of work
1. Queries and sqlc; store methods.
2. Domain: allowlist, `Report` validation, `Ingest`; `Sync` leaves external alerts to the reporter
   and staleness; `Tick` stale resolve guarded in SQL by the cutoff.
3. Handler, router row, `cmd/api` wiring, arch edge.
4. Tests (unit, router on fakes, Postgres integration incl. a signed call through the router and a
   real `Tick`).
5. Contract, `make openapi`, docs, bands, runbook.

## Risks
- Departure from the ticket: no migration (`monitor_alerts` fits), so the number 00019 is unused.
- `FireExternalMonitorAlert` tells insert from update with `xmax = 0`, a Postgres idiom sqlc accepts;
  covered by `TestExternalAlertRows`.
- Race between a report and the monitor's stale resolve: resolved only if `last_seen_at` is still
  before the cutoff (requirement 9), so a fresh report never loses to a stale snapshot. A report
  arriving just after a stale resolve opens a new alert (a second page), the intended result after
  30 min of silence.
- `ResolvedText` tells a stale close from a reported one by `resolved_at > last_seen_at` (the
  reported resolve moves `last_seen_at` to the same instant). No new column needed.
- Not taken: band-breach dispatch for reported alerts (needs a "dispatched" marker; not cheap),
  severity in the request (spec: points decides), `subject` free text (kept to an id charset so a
  fingerprint never carries prose or user data), per-rule stale periods (one value until a second
  rule needs another).
- `ExternalStaleAfter` is a `Settings` value, not env: changing it is a code change like the other
  rule values.

## Proof
- `internal/monitor`: `TestReportValidation`, `TestIngestFireTouchResolve`,
  `TestExternalAlertLifecycle` (re-sent P1 never resolved by a tick, one SMS after `AckTimeout`,
  stale resolve after exactly `ExternalStaleAfter` + 1 s with the stale text),
  `TestExternalAlertResolvedByReport`, `TestExternalRulesAreRules`, `TestSync`, `TestTexts`,
  `TestBandsMatchRules`, `TestRulesListsEveryRule`, `TestEveryRuleHasPlaybook`.
- `internal/server/public`: `TestPostAlertLifecycle`, `TestPostAlertRejects`,
  `TestInternalRoutesRequireSignature`, `TestRoutesMatchContract`.
- `internal/monitor/pgrepo` (Postgres): `TestExternalAlertRows`, `TestReportedAlertEndToEnd`,
  `TestQueriesUseViewsOnly`.
- `internal`: `TestForbiddenEdges`.
- `make sqlc`, `make openapi`, `go build ./...`, `go vet ./...`, `make lint`, scoped `go test`.
