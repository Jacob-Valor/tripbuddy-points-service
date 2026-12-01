# Plan: Kill switches and transaction monitor (from spec.md 2026-11-23)
Status: built; merged to develop in #6 (2026-11-28). Written before the code (2026-11-23). Accepted by: pending tech lead (money change).

## Files that change
Updated after 0003 (paths only).
- Kill switches: `db/migrations/00004_kill_switches.sql`, `db/queries/kill_switches.sql`,
  `db/roles.sql`, `internal/killswitch` (keys, validation, List/Set service, port),
  `internal/killswitch/pgrepo` (+ sqlc `killswitchdb`), `internal/ledger` (`Switches` port, checked
  before the event transaction), `internal/api/admin_switches.go` (admin routes),
  `internal/platform/authn` (signature helper reuse), `internal/config/api.go` (`ADMIN_SECRET`),
  `scripts/kill-switch.sh`.
- Monitor: `db/migrations/00005_monitor.sql`, `db/queries/monitor.sql`, `internal/monitor`,
  `internal/monitor/pgstore` (+ sqlc `monitordb`; reads the 0003 views), `internal/config/monitor.go`,
  `internal/platform/telegram`, `internal/platform/telbiz`, `cmd/monitor`, `internal/arch_test.go`.
- Tooling and docs: `Dockerfile` (`/monitor`), `docker/compose.yaml` (`monitor`, log sink),
  `.env.example`, `docker/.env.example`, `.github/workflows/ci.yml` smoke, `Makefile`,
  `README.md`, `AGENTS.md`, `docs/events.md` (`paused`), `docs/must-test.md`,
  `ops/kill-switches.md`, `ops/monitor.md`, `ops/bands.yaml`.

## Order of work
1. Migration 00004 + queries + grants; Tx port method; service check; admin API; config.
2. Migration 00005 + queries + grants; pure rules; store; Telegram and Telbiz clients; `cmd/monitor`.
3. Image, compose, env examples, smoke (switch off → `paused` → switch on → `awarded`).
4. Docs and runbooks; must-test mapping.

## Risks
- Two agents touch `db/roles.sql` and `Makefile`: one owner each (kill-switch side).
- Telegram `getUpdates` and webhooks exclude each other: the bot must not have a webhook set.
- Riskiest step: alert lifecycle (dedupe, resolve, escalate once). Covered by tests with a fake
  clock and fake Telegram/Telbiz servers.

## Proof
`make check`; tests: switch off/on through the signed API and through an event (paused, no entry,
post decided), audit row append-only, bad key 422, bad signature 401; monitor: each rule's breach
and non-breach, open → repeat → resolve, P1 ack via callback, no ack → one SMS after 15 min, P2
held outside working hours, advisory lock (second instance idle); `make smoke` with the switch toggle.
