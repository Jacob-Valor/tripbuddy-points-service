# Spec: Alerts reported by tripbuddy-backend (from intent.md 2026-12-01)
Status: draft. Skills applied: none (no ledger write).

## Requirements
1. `POST /internal/v1/alerts` on `cmd/api`, mounted through the `signed` table, verified with
   `ADMIN_SECRET` (caller `admin`). Unsigned, bad signature, or signed with `EVENTS_SECRET` → 401
   `INVALID_SIGNATURE`, nothing stored.
2. Body `{rule, state, subject?, summary}`, unknown fields refused (422 `VALIDATION_ERROR`; a caller
   cannot send `severity`).
3. `rule` must be in the allowlist `monitor.External`; today `dead_letter` (Spec §6 P1, Appendix A
   [1 h]). Any other rule, built-in monitor rules included → 422 `UNKNOWN_ALERT_RULE`.
4. Points sets severity and playbook: `dead_letter` → P1, `§4.6 dead_letter` (Playbooks §4.6).
5. `state` is `firing` or `resolved`; `subject` optional, 1–[128] characters of `A-Z a-z 0-9 . _ : -`;
   `summary` required when firing, at most [500] characters, valid UTF-8, no control characters.
   Callers must not send user ids, phone numbers or `rule_key`s (documented; not detectable).
6. Fingerprint = `rule` or `rule:subject`. `firing` with none open → one new open alert
   (`outcome: opened`); with one open → `last_seen_at` and summary move, no new row and no new page
   (`updated`). `resolved` → closes it (`resolved`); nothing open → 200 `not_open`, nothing changes.
7. `cmd/monitor` delivers reported alerts like its own: opening message on the next tick, P1 SMS
   after `ACK_TIMEOUT` [15 min] unacknowledged, "resolved" message after the close.
8. `monitor.Sync` never resolves an open external alert because Evaluate did not raise it. It
   resolves one only when not re-sent for `ExternalStaleAfter` [30 min] (3 × the backend's [10 min]
   re-send interval); that "resolved" message says it was not re-sent and names the reporter.
9. A report that touches an alert while the monitor is resolving it as stale wins: the stale
   resolve only applies if `last_seen_at` is still before the cutoff.
10. `dead_letter` is in `monitor.Rules` with its playbook, in `ops/monitor.md`'s playbook table, and
    `ops/bands.yaml` `outbox_dead_letter_items` is `live_in: cmd/monitor`, `rule: dead_letter`.

## Design
- Endpoint: `POST /internal/v1/alerts`, HMAC with `ADMIN_SECRET` (`docs/events.md` §3 recipe).
  200 `data`: `alert_id` (absent for `not_open`), `rule`, `fingerprint`, `severity`, `playbook`,
  `outcome` ∈ {`opened`, `updated`, `resolved`, `not_open`}. Errors: 401 `INVALID_SIGNATURE`, 413
  `PAYLOAD_TOO_LARGE`, 422 `VALIDATION_ERROR`, 422 `UNKNOWN_ALERT_RULE`, 503 `SERVICE_BUSY`.
  Contract in `contracts/http/api.openapi.json`, prose in `docs/events.md` §9.
- Module `monitor`: `External` allowlist (rule, severity, source), `Report`, `Ingest.Report`
  (validation, fingerprint, store calls), `ReportStore` port; `Sync(result, active, staleBefore)`
  with `Changes.Stale`; `Store.ResolveStaleAlert`; `Settings.ExternalStaleAfter`.
- Route: `monitor/handler.Internal.Post` (reads `auth.SignedBody`), mounted by
  `internal/server/public`; `cmd/api` wires `monitor.Ingest` on `monitor/pgrepo`.
- Tables: `monitor_alerts` as is (partial unique index on open fingerprint gives the dedupe). No
  migration; `points_app` already has `SELECT, INSERT, UPDATE` on it and sequence usage
  (`db/roles.sql`). Queries: `FireExternalMonitorAlert` (insert … on conflict on the open
  fingerprint do update, `last_seen_at` never moves back), `ResolveExternalMonitorAlert` (by rule
  and fingerprint, sets `last_seen_at` too), `ResolveStaleMonitorAlert` (by id, only if
  `last_seen_at < cutoff`).
- No event, no new job, no env.

## Money and security check
No ledger, wallet or points path is touched; all money rules hold trivially. Security: the route is
in the `signed` table (`TestInternalRoutesRequireSignature`), single-use nonces per caller, 64 KiB
body cap. Only allowlisted rules: a leaked `ADMIN_SECRET` can raise or close `dead_letter` only,
never resolve or suppress a built-in alert (resolve matches rule and fingerprint). The summary is
caller text shown in Telegram: length and control characters checked, not logged by the route.

## Areas of concern
- T15 open (tech lead): the route ships behind the proposal.
- Stale resolve sends a "resolved" message even though the dead letters may still be there; the
  text says "Not re-sent since …: check that tripbuddy-backend still reports it" (on-call, tech lead).
- No band-breach dispatch for reported alerts (it fires only for alerts `Tick` opens); a backend
  dead letter rarely needs an intent PR in this repo (service owner).

## Open questions carried from intent.md
- T15 (tech lead). Meaning of "older than [1 h]" (product owner). Backend detector and re-send
  interval (backend lane).
