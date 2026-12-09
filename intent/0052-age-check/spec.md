# Spec: Age check for earning and spending (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules, write-intent (repo, as files).

## Requirements
1. `POST /internal/v1/events` accepts `user.age_changed`, signed and enveloped like `user.banned`.
   Data `{"user_id","turns_13_on","turns_18_on","version"}`: `user_id` non-empty; both date keys
   present; both `YYYY-MM-DD` with `turns_18_on` after `turns_13_on`, or both `null` (no birth
   date on file); `version` integer ≥ 1. Anything else → 422 `VALIDATION_ERROR`.
2. Dedupe by `event_id` as for every event; version guard (T37): applied only when `version` is
   higher than the stored one, else 200 `stale_version`.
3. Every earn (post, sponsor campaign action) on Lao day D: before `turns_13_on` → `under_age`;
   a sponsor campaign action before `turns_18_on` → `under_age` ([18]+ sponsor games). Decided,
   not qualified, no entry, never paid later, no daily slot.
4. No row, or null dates: `age_unknown` when `EARN_AGE_UNKNOWN=refuse` (Spec §3.3), allowed when
   `allow`. **[proposal]** The default is `allow` until the backend has sent `user.age_changed` for
   every user; `refuse` after the switch-over in `ops/age-check.md`.
5. Order: after `paused`, `user_banned`, `not_eligible`, `deletion_pending` (intent 0053); before
   `test_group` (intent 0054).
6. Reusable checks: `ledger.Service.AgeRefusal(ctx, tx, userID, minAge, day)` and
   `ledger.Service.SpendRefusal(ctx, tx, userID, minAge, day)` for the voucher spend (banned,
   not eligible, deletion pending, then age with `max(min_age, 13)`; no test group: test users
   have no points to spend). `min_age` above 18 is an error.
7. Contract: schema + vectors in `contracts/events/`, OpenAPI request schema and outcome enum.

## Design
- Migration `00054_user_ages.sql`: `user_ages(user_id PK, turns_13_on date, turns_18_on date,
  version > 0, event_id, updated_at)`; CHECK both-or-none, CHECK 18th after 13th. Replaces the
  `campaign_decisions` outcome CHECK to add `under_age`, `age_unknown`. Grants to `points_app`.
- `earn.Settings.DecideAge(Age, minAge, day)` (pure rule); `earn.Settings.RefuseUnknownAge` (false
  in `earn.Default`; `cmd/api` sets it from `EARN_AGE_UNKNOWN`, default `allow` until the switch-over).
- `ledger.Service.EarnRefusal(ctx, tx, EarnCheck)` is the one ordered refusal for every earn rule.

## Money and security check
No entry, no wallet move from the event. The check runs in the earn transaction after
`LockWallet`, so a decided refusal is final. Only the signed relay can send the event. No birth
date is stored: only the two threshold dates.

## Areas of concern
- **Unknown age allowed until the age backfill** — **[proposal]**, to confirm (Product + Legal).
  Spec §3.3 says users without a DOB are asked once before their first earn; refusing earns until
  the answer arrives is the closest server rule (`refuse`). But nobody has built the producer of
  `user.age_changed` yet, and with `refuse` every user without a row gets `age_unknown` (decided,
  never paid later; streak days refused). So config, compose, UAT and production run `allow`
  until the backend has sent the event for every user; the switch-over is `ops/age-check.md`.
- **The event name and producer** (`user.age_changed` from tripbuddy-backend, later identity) —
  assumed, to confirm (backend lead).
- **min_age 14..17 maps to the 18th birthday** (the safe side; only 13 and 18 thresholds are
  stored) — assumed, to confirm (Product).
- **Spend refused while age is unknown** follows the same setting — assumed, to confirm (Product).

## Open questions carried from intent.md
- Unknown birth date default (above).
