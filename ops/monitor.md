# Transaction monitor

`cmd/monitor` (`/monitor` in the image) checks the ledger every `MONITOR_INTERVAL` ([5m]) and
alerts on Telegram, escalating unacknowledged P1s by SMS (Telbiz). Design:
`intent/0002-kill-switches-monitor/spec.md`. What to do for each alert: [kill-switches.md](kill-switches.md).

Only one instance is active: it holds a Postgres advisory lock; a second instance waits for it
(safe to run two for failover). It runs as `points_app` and writes only `monitor_alerts` and
`monitor_state`.

It reads the ledger only through read-only views (migration 00006, `SELECT` granted in
`db/roles.sql`), so a ledger schema change only has to keep the views stable:

| View | Columns | Used by |
|---|---|---|
| `v_earn_entries` | `user_id`, `category`, `amount`, `action_day`, `created_at` (`type = 'earn'` only) | `points_spike`, `points_day_high`, `cap_streak` |
| `v_inbound_events` | `received_at` | `events_stalled` |
| `v_wallet_ledger_mismatch` | `user_id`, `wallet_balance`, `ledger_balance`, `wallet_last_activity_at`, `ledger_last_activity_at` | `wallet_ledger_mismatch` (also `/reconcile`, `ops/reconcile.md`) |

`db/queries/monitor.sql` may name only `v_*` views and `monitor_*` tables; a test in
`internal/monitor/pgstore` fails otherwise.

## Rules

Values in [brackets] are proposals in `monitor.Settings`; tune after 30 days of data. Days and hours
are Lao time (Asia/Vientiane, UTC+7).

| Rule | Severity | Breach | Subject |
|---|---|---|---|
| `points_spike` | P1 | earn points in the last 60 min > [3×] the average of the same hour-of-day over the previous 7 days **and** > [1,000] | — |
| `wallet_ledger_mismatch` | P1 | reconcile finds any mismatched wallet | — |
| `points_day_high` | P2 | earn points so far today > [150%] of the 7-day daily average **and** > [1,000] | — |
| `cap_streak` | P2 | a user reached the [150]/day counting cap (`earn.Default`) on [3] Lao days in a row | user id (one alert per user) |
| `events_stalled` | P2 | events arrived in the last 7 days but none in the last [2 h], checked 07:00–23:00 (an open stall stays open overnight) | — |

Later, when the data exists: vendor redemption spike, unapproved admin change, payout total
mismatch, dead-letter age (lives in tripbuddy-backend).

## Lifecycle and routing

- A breach opens one alert per `fingerprint` (rule + subject). While it stays breached only
  `last_seen_at` moves: no repeat message. When it clears, `resolved_at` is set and a "resolved"
  message goes to the same chat.
- **P1** → `TELEGRAM_ONCALL_CHAT_ID` at any hour, with an **Acknowledge** button and the runbook
  link (`RUNBOOK_URL`).
- **P2** → `TELEGRAM_P2_CHAT_ID` only 08:00–18:00, Mon–Fri. A P2 opened outside that window is
  sent when the window opens, if it is still open; a P2 "resolved" message waits for the window
  too. An alert that resolved before its opening message went out sends nothing.
- **Ack:** pressing Acknowledge sets `acked_at`/`acked_by` (`@username`, else first name, else
  `user <id>`) and edits the message
  to "Acknowledged by …". The monitor long-polls `getUpdates`; the offset is kept in
  `monitor_state`.
- **SMS escalation:** a P1 not acknowledged within `ACK_TIMEOUT` ([15m]) sends **one** SMS to each
  number in `ONCALL_PHONES`, then sets `escalated_at`. If every SMS fails, it is retried on the
  next run; if at least one went out, the alert counts as escalated and failed numbers are not
  retried (failures are logged by position, `phone_index`, never by number). No voice call yet.
- **Band breach → intent:** when an alert **opens** (not on repeats or resolves) and
  `GITHUB_DISPATCH_TOKEN` and `GITHUB_REPOSITORY` are set, the monitor sends a `band-breach`
  repository dispatch with `rule`, `severity`, `fingerprint`, `summary` and `opened_at`. Nothing
  identifying leaves the service: for per-user rules (`cap_streak`) the fingerprint is the rule plus
  a 12-hex hash of the full fingerprint and the summary omits the subject. A failed dispatch logs a
  warning (`breach dispatch failed`) and never delays the page. Unset (dev, log sink): no dispatch.
  `.github/workflows/band-breach.yml` then diagnoses it read-only (no database access from CI) with
  the `write-intent` skill and opens a draft PR (label `band-breach`, body with `Intent:` and
  `Fingerprint:` lines) adding an `intent.md` with `Origin: monitor`, unless an open `band-breach`
  PR has the same fingerprint. Which rules feed it: `ops/bands.yaml` (`live_in: cmd/monitor`).

```sql
SELECT rule, fingerprint, severity, summary, opened_at, acked_by, escalated_at, resolved_at
FROM monitor_alerts ORDER BY opened_at DESC LIMIT 20;
```

## Environment

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `DATABASE_URL` | yes | — | as `points_app` |
| `MONITOR_SINK` | no | `telegram` | `log` writes alerts to the log (dev, compose); `telegram` needs everything below |
| `MONITOR_INTERVAL` | no | `5m` | time between rule runs |
| `ACK_TIMEOUT` | no | `15m` | P1 unacknowledged → SMS |
| `TELEGRAM_BOT_TOKEN` | telegram sink | — | bot token (never logged) |
| `TELEGRAM_ONCALL_CHAT_ID` | telegram sink | — | P1 group |
| `TELEGRAM_P2_CHAT_ID` | telegram sink | — | P2 group |
| `ONCALL_PHONES` | telegram sink | — | comma-separated Lao mobiles (`+856 20…`, `020…` or `20…`; checked at start-up; never logged) |
| `TELBIZ_CLIENT_ID`, `TELBIZ_SECRET` | telegram sink | — | Telbiz OAuth credentials (secret never logged) |
| `RUNBOOK_URL` | telegram sink | — | link in P1 messages (this file or `kill-switches.md` on GitHub) |
| `TELEGRAM_API_URL`, `TELBIZ_API_URL` | no | `https://api.telegram.org`, `https://api.telbiz.la` | override base URL (tests) |
| `LOG_LEVEL` | no | `info` | `debug`, `info`, `warn`, `error` |
| `GITHUB_DISPATCH_TOKEN`, `GITHUB_REPOSITORY` | no (both or neither) | — | both set → `band-breach` dispatch when an alert opens; `GITHUB_REPOSITORY` is `owner/name`; the token (never logged) needs permission to create repository dispatches there |
| `GITHUB_API_URL` | no | `https://api.github.com` | override base URL (tests, GitHub Enterprise) |

## Setup

**Telegram bot and groups** (once, by the bot owner — open question in the intent):
1. In Telegram, talk to `@BotFather` → `/newbot`; store the token in the vault as
   `TELEGRAM_BOT_TOKEN`. Owner: [TBD], on a team account, not a personal one.
2. Create two groups, "Points P1 on-call" and "Points P2", and add the bot to both.
3. Make sure no webhook is set (`getUpdates` and webhooks exclude each other):
   `curl "https://api.telegram.org/bot$TELEGRAM_BOT_TOKEN/deleteWebhook"`.
4. Send any message in each group, then read the chat ids (negative numbers) from
   `curl "https://api.telegram.org/bot$TELEGRAM_BOT_TOKEN/getUpdates"` → `message.chat.id`. Stop the
   monitor while you do this, or it consumes the updates.

**Telbiz SMS:** the client id and secret come from the Telbiz portal (same account as
tripbuddy-backend's OTP SMS); store them in the vault. TLS is verified. Each P1 escalation costs one
SMS per on-call phone.

**Dev:** `MONITOR_SINK=log` (the compose stack uses it) needs only `DATABASE_URL`; alerts appear
as log lines. Run from source with `make run-monitor`.

## On-call rota

| Week | Primary (SMS) | Secondary |
|---|---|---|
| [TBD] | [TBD] | [TBD] |

Open question carried from the intent: rota and phone numbers, owned by the tech lead.
`ONCALL_PHONES` is updated when the rota changes (redeploy the monitor).

## When the monitor itself is down

No messages is not the same as no problems. At start-up the monitor logs `monitor lock acquired`
(or `another monitor holds the lock; waiting`); a process that exited logs `monitor stopped` or
`monitor did not start` with the reason. Keep it running under a restart policy; a second instance
waiting on the advisory lock takes over when the first dies.
