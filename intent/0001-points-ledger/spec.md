# Spec: Buddy Point ledger and first earn path (from intent.md 2026-11-19)
Status: written by the author after the code (zhang, 2026-11-23); not yet accepted — pending
product-owner and tech-lead sign-off (money change) through the merge of its PR. Skills applied:
ledger-money-rules.

> Process exception: the code was written before this spec. This spec describes what the code and
> `docs/events.md` implement, so the chain intent → spec → plan → code is complete. Recorded in
> `docs/lessons.md`.

## Requirements
1. **Append-only ledger.** `point_entries` rejects UPDATE, DELETE and TRUNCATE (trigger).
2. **Wallet cache.** `wallets.balance` changes only in the transaction that inserts the entry;
   `balance >= 0` is a CHECK constraint.
3. **Idempotent events.** Same `event_id` twice → one effect, the second response replays the first
   with `duplicate: true`. Same post under a different `event_id` → paid once (`rule_key`
   `post:{post_id}:earn:{user_id}:1` is unique).
4. **Post earn** (Business §3, Spec §1.2): phone verified, place tagged, ≥ [1] new media, caption
   ≥ [10] chars. Qualified posts 1–3 of the Lao day earn [+10], 4–5 earn [+5], later posts 0.
   Earn in counting categories (daily, create, visit; not play) capped at [150] per Lao day.
5. **Lao day.** `action_day` is the Asia/Vientiane (UTC+7) date of `occurred_at` (the user's
   action), so a late delivery still counts on the day the user posted; storage is UTC.
   `occurred_at` must be at most [5 min] ahead of and [7 days] behind the service clock (422
   otherwise, nothing stored), so a bad producer clock can't open a fresh daily cap.
6. **Locked points** (Spec B.1/B.2). Post earn has `spendable_after = write time + [7 × 24 h]`
   (write time = when this service inserts the entry, not `occurred_at`), so a delayed delivery
   cannot arrive already unlocked. Wallet: `locked = min(balance, sum of entries with
   spendable_after > now)`, `spendable = max(0, balance − locked)`, read in one snapshot.
7. **Activity.** An earn sets `wallets.last_activity_at` to the write time (B.2).
8. **Event auth.** HMAC-SHA256 over `<X-Timestamp>.<raw body>` with `EVENTS_SECRET`; timestamp
   within 300 s; `X-Event-Id` equals body `event_id`; body ≤ 64 KiB.
9. **User auth.** HS256 JWT from tripbuddy-backend with `JWT_SECRET`; claim `type = access`; user
   id from `sub`.
10. **Concurrency.** Concurrent posts of one user serialize on the wallet row lock; 20 concurrent
    qualified posts on one day pay exactly 3 × 10 + 2 × 5 = 40.

## Design
Endpoints (envelope as in tripbuddy-backend):

| Method, path | Auth | Success | Errors |
|---|---|---|---|
| `GET /healthz` | none | 200 `{"status":"ok"}` (not enveloped) | 503 `{"status":"unavailable"}` when the DB ping fails |
| `POST /internal/v1/events` | HMAC (req. 8) | 200 EventResult (`message` "Event processed" / "Event already processed") | 401 `INVALID_SIGNATURE`, 413 `PAYLOAD_TOO_LARGE`, 422 `VALIDATION_ERROR` (incl. "event_id reused with a different payload"), 422 `UNKNOWN_EVENT_TYPE`, 503 `SERVICE_BUSY` + `Retry-After: 1` (SQLSTATE 55P03, 57014, 40P01, 40001; retryable) |
| `GET /api/v1/buddy-points/wallet` | Bearer JWT (req. 9) | 200 `{balance, locked, spendable, last_activity_at}` | 401 `AUTHENTICATION_ERROR`, 401 `AUTH_INVALID_TOKEN_TYPE` |

Events consumed: `post.created` (contract and field rules in `docs/events.md`). None sent.

Tables: `db/migrations/00001_ledger.sql` — `point_entries`, `wallets`, `fraud_write_offs` (created
now, used by take-backs later), `inbound_events` (event dedupe + stored result);
`00002_post_decisions.sql` — `post_decisions` (one row per decided post, PK `(user_id, post_id)`,
`qualified` flag; feeds the per-day post count independently of `inbound_events` retention; a post
is decided once); `00003_entry_sign_payload_hash.sql` — amount sign CHECK by entry type (B.1) and
`inbound_events.payload_sha256` (rejects a reused `event_id` with a different body).

Write path for `post.created`, one transaction (`lock_timeout` 5 s, `statement_timeout` 10 s →
503 `SERVICE_BUSY`): insert `inbound_events` (conflict → same payload hash: replay stored result;
different hash: 422) → lock wallet `FOR UPDATE` (create if missing) → read the post's
`post_decisions` row (exists → `already_processed`) → count qualified `post_decisions` and counting
earn for the Lao day → decide (`internal/earn`, pure) → insert entry (`rule_key` conflict →
`already_processed`) → record the decision → update wallet → store the result on the event row.

Settings: `earn.Default` (draft 11 values, in code). Env: `DATABASE_URL` (runtime role
`points_app`, `db/roles.sql`), `MIGRATE_DATABASE_URL` (schema owner, for `cmd/migrate`),
`DB_MAX_CONNS`, `JWT_SECRET`, `EVENTS_SECRET` (each ≥ 32 chars, not the `change-me` placeholder,
different from each other), `PORT`, `LOG_LEVEL`, `SHUTDOWN_TIMEOUT`. No jobs.

## Money and security check
- Append-only: trigger; nothing in `db/queries` updates or deletes `point_entries`; the runtime role
  `points_app` has only SELECT/INSERT on it and owns nothing, so it cannot drop the trigger.
- Never below 0: this intent only credits; `balance >= 0` CHECK backs it up; amount sign CHECK by type.
- Unique `rule_key`: UNIQUE constraint; conflict is treated as "already applied", not an error.
- One transaction: `ledger.Repo.InTx` wraps the whole write path.
- Integers: all amounts are `int` / `integer`.
- Lao day: `earn.LaoDay`, fixed UTC+7 zone (no tzdata dependency).
- Who can trigger: only holders of `EVENTS_SECRET` (the Python relay) can write; users can only read
  their own wallet (`sub`). Each request logs one `request` line (request_id, method, path, status);
  each handled event logs one `event` line (request_id, event_id, type, outcome, amount, duplicate)
  or `event rejected` (request_id, event_id, type, error). Never tokens, signatures, phone numbers or
  raw bodies.

## Areas of concern
- `phone_verified` arrives in the event (Python is the source of truth) — trust in the sender;
  owner: tech lead.
- The per-day post count must not depend on how long `inbound_events` is kept — resolved by
  `post_decisions` (migration 00002); owner: tech lead.
- Caption length is counted by Python; both sides must count code points; owner: tech lead.

## Open questions carried from intent.md
- Phone verified: answered — sent in the event (`data.phone_verified`); `user.phone_verified` is
  planned for a local copy.
- Python outbox and relay owner: open (product owner to assign; contract in `docs/events.md`).
