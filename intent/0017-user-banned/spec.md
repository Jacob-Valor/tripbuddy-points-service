# Spec: Consume user.banned / user.unbanned and freeze a banned user's earning (from intent.md 2026-11-26)
Status: draft. Skills applied: none.

## Requirements
1. `POST /internal/v1/events` accepts two new types, `user.banned` and `user.unbanned`, signed and
   enveloped like `post.created` (`docs/events.md` §3). Body
   `{"event_id","type","occurred_at","data":{"user_id","version"}}`: `user_id` non-empty, `version`
   an integer ≥ 1 (int64) that only goes up per user (T37). Anything else → 422
   `VALIDATION_ERROR`. `occurred_at` has the same [5 min] / [7 days] window as `post.created`.
2. Dedupe by `event_id` exactly like `post.created`: `inbound_events` row with the canonical-JSON
   SHA-256; the same id and body replays the stored result (`duplicate: true`); the same id with a
   different body → 422 "event_id reused with a different payload", nothing changed.
3. Version guard (T37): the status of a user changes only when the event's `version` is higher than
   the stored one. An equal or lower version is a 200 with outcome `stale_version` and changes
   nothing. A higher one is a 200 `applied`. A user with no row is not banned; `user.unbanned` for an
   unknown user stores `banned = false` at its version.
4. Freeze earn: while the author is banned, `post.created` answers outcome `user_banned`, amount 0,
   no ledger entry, and the post is decided (not qualified) in `post_decisions` with that outcome,
   so the monitor and the report can count it. It is **never paid later**, even after an unban, and
   uses no daily bracket slot: the same rule as `paused` ("a switch never moves points: it only
   stops new ones", `ops/kill-switches.md`; Spec §6 kill switches).
5. After an unban with a higher version, later posts earn under the normal rule.
6. No ledger entry and no wallet change from either event, so the pull feed (`docs/events.md` §8)
   shows no item for them.
7. Spend does not exist yet: the 1a voucher redeem must refuse a banned user from the same
   `user_status` (recorded in `plan.md` and `docs/events.md` §6).
8. Contract: JSON schemas `contracts/events/user.{banned,unbanned}.v1.schema.json`, vectors
   `contracts/events/vectors/user.*.json`, checked by a test against the real validation;
   `contracts/http/api.openapi.json` lists the three request schemas; `docs/events.md` lists both
   types as live.

Order of checks for a post (Tech stack draft 16 §3.10, updated; step 5 is new):

1. Event time ≤ 5 min ahead and ≤ 7 days old (`MaxFutureSkew`, `MaxEventAge`), else 422.
2. Lock the user's wallet row, so day counts can't race.
3. Post already decided → `already_processed`.
4. `earn.rule.post` or `earn.category.create` off → `paused` (decided, not qualified, never paid
   later).
5. **Author banned (`user_status.banned`) → `user_banned`** (decided, not qualified, never paid
   later, even after an unban).
6. Phone not verified → `phone_unverified`; no place tag → `no_place_tag`; no new media →
   `no_new_media`; caption < 10 → `caption_too_short`.
7. Qualified post number of the Lao day: 1–3 → 10, 4–5 → 5, 6+ → `daily_post_limit`.
8. Room under `DailyCap` 150 across `daily`, `create`, `visit` → award `min(points, room)`, else
   `daily_cap_reached`.
9. Ledger entry with `rule_key` `post:<post>:earn:<user>:1`, `spendable_after` = write time + 7 days,
   wallet updated; the decision row is stored for every outcome.

## Design
- Endpoint unchanged: `POST /internal/v1/events`, HMAC with `EVENTS_SECRET`. Response `EventResult`
  `{event_id, type, outcome, amount: 0, duplicate}`; outcomes `applied`, `stale_version`.
- Migration `00013_user_status.sql`: `user_status (user_id text PRIMARY KEY, banned boolean NOT
  NULL, version bigint NOT NULL CHECK (version > 0), event_id text NOT NULL, updated_at timestamptz
  NOT NULL)`. `db/roles.sql`: `points_app` SELECT, INSERT, UPDATE (no DELETE).
- Queries (`db/queries/ledger.sql`, sqlc `ledgerdb`): `UpsertUserStatus` (`INSERT … ON CONFLICT
  (user_id) DO UPDATE … WHERE user_status.version < EXCLUDED.version`, `:execrows`: 1 = applied,
  0 = stale) and `UserBanned` (`EXISTS … AND banned`).
- `internal/ledger`: `Service.HandleEvent` dispatches by type through a table (unknown type → 422
  `UNKNOWN_EVENT_TYPE` as before); `UserEvent` payload; `Tx.ApplyUserStatus`, `Tx.UserBanned`;
  `applyPost` reads `UserBanned` inside the event transaction after the wallet lock and after the
  kill-switch check. `internal/earn`: `OutcomeUserBanned = "user_banned"`.
- The ban event does not take the wallet lock; it is one primary-key upsert.
- No new setting: the event window values are the existing `earn.Default` ones.

## Money and security check
- Ledger append-only, balance ≥ 0, unique `rule_key`, one transaction per write: unchanged. The user
  events write no entry and no wallet; a refused post writes only its decision row and the inbound
  event, in the one event transaction.
- Retries and duplicates: `event_id` + hash dedupe; the version guard makes the status
  order-independent and replay-safe.
- Who can trigger it: only the holder of `EVENTS_SECRET` (the backend relay), signed with a
  single-use nonce (intent 0015). Logged: the existing event log line (event id, type, outcome).
  No PII: only the user id.

## Areas of concern
- A post in flight while a ban commits may still earn (the ban does not take the wallet lock), as a
  kill switch racing an event may. Owner: tech lead. The 1a redeem must read `user_status` after
  its wallet lock, so a redeem that starts after the ban commits is refused.
- Points earned before the ban stay in the wallet; a take-back is a staff adjustment. Owner:
  product owner.
- The producer (backend `events` module, T6) must bump one `version` counter per user for every
  user event in the same transaction as the change; otherwise the guard drops real changes. Owner:
  backend lead.

## Open questions carried from intent.md
None.
