# Spec: Kill switches and transaction monitor (from intent.md 2026-11-23)
Status: draft, written before the code; pending product-owner and tech-lead sign-off (money change). Code written after spec (2026-11-23).
Skills applied: ledger-money-rules.

## Requirements

### Kill switches
1. **Keys** (`kill_switches.key`, checked by a DB CHECK and in code):
   `earn.rule.<rule>` (now: `earn.rule.post`), `earn.category.<daily|create|visit|play>`,
   `redeem.all`, `redeem.vendor.<id>`, `payout.all`, `game.wheel`, `game.sponsor.<id>`.
   Only the earn keys have an effect today; the others are accepted and stored for the features
   that will read them. A key with no row is **on**.
2. **Earn check.** Inside the event transaction, before the decision, the service reads whether
   `earn.rule.post` or `earn.category.create` is off. If either is off: outcome `paused`, amount 0,
   no ledger entry, and the post is recorded as decided (`post_decisions`, not qualified), so the
   points are never paid later and the post does not use a daily bracket slot.
3. **Admin API** (signed internal calls from tripbuddy-backend, which checks the admin role):
   - `GET /internal/v1/kill-switches` → all rows `{key, off, reason, changed_by, changed_at}`.
   - `PUT /internal/v1/kill-switches/{key}` body `{off: bool, reason: string ≥ [5] chars,
     actor_id: string}` → upserts the row and appends a `kill_switch_changes` row in one
     transaction; returns the row. Bad key → 422 `VALIDATION_ERROR`.
   - Auth: same HMAC scheme as events (`X-Timestamp`, `X-Signature: sha256=` over
     `<ts>.<body>`; GET signs the empty body) with a separate `ADMIN_SECRET` (≥ 32 chars,
     different from `JWT_SECRET` and `EVENTS_SECRET`). Bad signature → 401 `INVALID_SIGNATURE`.
4. **Audit.** `kill_switch_changes` is append-only (trigger, like the ledger). Every change logs one
   line: key, off, actor_id, reason.

### Monitor
5. **Process.** New binary `cmd/monitor` (`/monitor` in the image). One active instance: it holds a
   Postgres advisory lock; a second instance waits. Every `MONITOR_INTERVAL` ([5m]) it evaluates
   the rules with the injected clock.
6. **Rules now** (data that exists today; values in `monitor.Settings`):
   | Rule | Severity | Breach |
   |---|---|---|
   | `points_spike` | P1 | earn points in the last 60 min > [3×] the average of the same hour-of-day over the previous 7 days **and** > [1,000] |
   | `wallet_ledger_mismatch` | P1 | reconcile finds any mismatched wallet |
   | `points_day_high` | P2 | earn points so far today (Lao day) > [150%] of the 7-day daily average **and** > [1,000] |
   | `cap_streak` | P2 | a user reached the [150]/day counting cap on [3] Lao days in a row (one alert per user) |
   | `events_stalled` | P2 | events arrived in the last 7 days but none in the last [2 h], between 07:00 and 23:00 Lao |
   Later (when the data exists): vendor redemption spike, unapproved admin change, payout total
   mismatch, dead-letter age (lives in tripbuddy-backend).
7. **Alert lifecycle** (`monitor_alerts`): a breach opens an alert keyed by `fingerprint`
   (rule + subject); while it stays breached only `last_seen_at` moves (no repeat message); when it
   clears, `resolved_at` is set and a "resolved" message is sent. At most one open alert per
   fingerprint (partial unique index).
8. **Telegram.** P1 → `TELEGRAM_ONCALL_CHAT_ID` at any time, with an inline **Acknowledge** button
   and the runbook link (`RUNBOOK_URL`). P2 → `TELEGRAM_P2_CHAT_ID` only 08:00–18:00 Lao, Mon–Fri;
   a P2 opened outside that window is sent when it opens (if still open). The monitor long-polls
   `getUpdates`; a press on Acknowledge sets `acked_at`/`acked_by` (Telegram username) and edits
   the message to "Acknowledged by …". The Telegram update offset is stored in the database.
9. **SMS escalation.** A P1 not acknowledged within `ACK_TIMEOUT` ([15m]) sends one SMS through
   Telbiz (OAuth token, `newtransaction`, header `Info`) to each number in `ONCALL_PHONES`, then
   sets `escalated_at`. TLS is verified (the Python client turns verification off; we don't).
10. **Dev mode.** `MONITOR_SINK=log` writes alerts to the log instead of Telegram/SMS; default
    `telegram`, which requires the Telegram and Telbiz settings at start-up.

## Design
- Migration `00004_kill_switches.sql`: `kill_switches`, `kill_switch_changes` (+ append-only trigger).
- Migration `00005_monitor.sql`: `monitor_alerts`, `monitor_state(key PK, value)`.
- `db/roles.sql`: `points_app` gets SELECT/INSERT/UPDATE on `kill_switches`, SELECT/INSERT on
  `kill_switch_changes`, SELECT/INSERT/UPDATE on `monitor_alerts` and `monitor_state`.
- Packages: `internal/ledger` (switch check via the `Tx` port), `internal/api` (admin routes),
  `internal/monitor` (pure rules and lifecycle decisions), `internal/monitor/pgstore` (queries),
  `internal/platform/telegram`, `internal/platform/telbiz` (HTTP clients with configurable base
  URL), `cmd/monitor` (composition). Arch test: `internal/monitor` is pure like `internal/ledger`.
- Env: `ADMIN_SECRET` (API); monitor: `DATABASE_URL`, `MONITOR_SINK`, `MONITOR_INTERVAL`,
  `ACK_TIMEOUT`, `TELEGRAM_BOT_TOKEN`, `TELEGRAM_ONCALL_CHAT_ID`, `TELEGRAM_P2_CHAT_ID`,
  `ONCALL_PHONES`, `TELBIZ_CLIENT_ID`, `TELBIZ_SECRET`, `RUNBOOK_URL`, optional
  `TELEGRAM_API_URL`, `TELBIZ_API_URL` (tests).

## Money and security check
- A switch only removes earning; it never moves points. Paused posts are recorded, so they can't
  be paid twice or later.
- Admin calls are signed with their own secret; the caller's role is checked in tripbuddy-backend.
  `actor_id` is the backend's admin user id and lands in the append-only audit table.
- The monitor reads the ledger and writes only its own tables. The bot token and Telbiz secret are
  never logged; phone numbers are never logged.

## Areas of concern
- Paused posts never earn later. Product owner to confirm (draft 11 off-switch note said the same).
- `wallet_ledger_mismatch` runs the full reconcile every 5 min: fine at launch size; move to hourly
  if it gets slow (tech lead).
- No voice call yet (decision #17); SMS is the only escalation.

## Open questions carried from intent.md
On-call rota and phones; Telegram bot owner.
