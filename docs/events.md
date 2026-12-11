# Events: tripbuddy-backend (Python) → points-service (Go)

The Python backend owns users, posts and reviews. When something that can move points happens, it
tells this service through a **transactional outbox** and a **relay**. This file explains the
contract; the machine-readable parts are in `contracts/` (`post.created` schema and test vectors in
`contracts/upstream/core/`; the `post.deleted` / `user.banned` / `user.unbanned` /
`user.earning_changed` / `user.age_changed` / `user.deletion_requested` / `user.deletion_cancelled` /
`creator.eligibility_changed` schemas and vectors and the feed item in `contracts/events/`). Both sides
change them in the same PR pair.

```
request handler ──(same DB transaction)──▶ posts row + points_outbox row
relay job ──POST /internal/v1/events (HMAC)──▶ points-service ──▶ ledger
```

## 1. Outbox (tripbuddy-backend)

Table `points_outbox`, written **in the same database transaction** as the business change (the
post insert). If the post commits, the event exists; if it rolls back, there is no event.

| Column | Type | Notes |
|---|---|---|
| `event_id` | text PK | UUID v4, generated at insert; never reused |
| `type` | text | e.g. `post.created` |
| `occurred_at` | timestamptz | UTC time of the business change |
| `body` | text | the full request body (§3), serialized once at insert; the relay sends these exact bytes on every attempt |
| `attempts` | integer, default 0 | delivery attempts so far |
| `next_attempt_at` | timestamptz | when the relay may try again |
| `last_error` | text null | last status code or network error (no body, no secrets) |
| `delivered_at` | timestamptz null | set on a 200 |
| `dead_at` | timestamptz null | set when moved to dead-letter |
| `created_at` | timestamptz | default `now()` |

## 2. Relay job (tripbuddy-backend)

- Polls rows with `delivered_at IS NULL AND dead_at IS NULL AND next_attempt_at <= now()` in batches
  of [50], ordered by `created_at`, claimed with `FOR UPDATE SKIP LOCKED` so several workers can run.
- Sends one HTTP request per event (below), timeout [5 s].
- **200** → set `delivered_at`.
- **Retryable** (network error, timeout, any 5xx, 429) → `attempts += 1`,
  `next_attempt_at = now() + min(2^attempts × 1 s, 15 min) × random(0.5, 1.5)` (exponential
  backoff with jitter).
- **Not retryable** (any 4xx except 429) → dead-letter at once; it is a bug on one side.
- The [12]th failed attempt → dead-letter. The waits between attempts double up to the 15-minute
  cap: 2 s + 4 s + … + 512 s + 900 s + 900 s ≈ 47 min (about 24 to 71 min with the jitter, plus up
  to a minute of cron delay per step). So a points outage longer than **about an hour**
  dead-letters every event sent in it.
- **Dead-letter** lives in the backend (`dead_at` set, row kept); this service keeps none. The
  backend reports dead items older than [1 h] to it as an alert (§9).
- **Re-queueing is the backend's job**; points cannot re-queue. A dead row is re-queued in the
  backend by clearing `dead_at`, resetting `attempts` and setting `next_attempt_at = now()`. The
  relay then sends the same `event_id` and body, so an event points already applied answers 200
  as a duplicate. Re-queue within [7 days] of `occurred_at`, or points refuses it as too old (§4).
  Backend #406 lists a re-queue route or runbook as not done; until one exists, the backend team
  re-queues by hand.

Ordering is not guaranteed; the service handles events in any order.

## 3. Request

```
POST /internal/v1/events
Content-Type: application/json
X-Event-Id: <event_id, must equal body.event_id>
X-Timestamp: <unix seconds when the request was signed>
X-Nonce: <fresh random string, 1-128 chars, never reused (e.g. 32 hex chars)>
X-Signature: sha256=<lowercase hex HMAC-SHA256(EVENTS_SECRET, canonical string)>
X-Request-Id: <optional, echoed in the response>
```

The canonical string is five lines joined by `\n` (no trailing newline), the same recipe as
tripbuddy-payments-service and the identity service, so the backend uses one signer for all three:

```
METHOD                    upper case, e.g. POST
PATH?QUERY                the request target exactly as sent, e.g. /internal/v1/feed?after=10&limit=50
X-Timestamp
X-Nonce
hex(SHA256(raw body))     lowercase; the empty body hashes to e3b0c442…b855
```

- The HMAC covers the exact bytes sent: sign the body after serializing it, never re-serialize.
- Method, path and query are signed, so a captured call cannot be sent to another route.
- The timestamp must be within **300 s** of the service clock. Each nonce is accepted **once** per
  secret: it is remembered for 10 minutes (twice the window; `cmd/retention` deletes expired ones
  daily), so a replayed call is refused. Re-sign each retry with a new timestamp and a new nonce.
- Body at most **64 KiB**.
- Test vector (`TestSignatureVectors`, `internal/auth`): secret
  `points-vector-secret-0123456789abcdef`, `PUT`, `/internal/v1/kill-switches/earn.rule.post`,
  timestamp `1800000000`, nonce `nonce-0001`, body
  `{"off":true,"reason":"abuse wave","actor_id":"admin-1"}` →
  `sha256=4f41745d3829e65d24c4706f0f8386a0f64ff6b07c7bd1152f78a16e75ac275b`.

Body:

```json
{
  "event_id": "7f6c1c1e-4a9b-4a63-9d55-0c2f4f3b8a10",
  "type": "post.created",
  "occurred_at": "2026-11-23T03:15:00Z",
  "data": { "...": "per type, below" }
}
```

## 4. Responses

Enveloped like tripbuddy-backend (`success`, `data` / `error.code`).

| Status | `error.code` | Meaning | Relay |
|---|---|---|---|
| 200 | — | Applied (`message: "Event processed"`), or a duplicate (`data.duplicate: true`, `message: "Event already processed"`) | delivered |
| 401 | `INVALID_SIGNATURE` | Missing/bad signature, timestamp outside 300 s, or nonce already used | dead-letter (check secret, clocks, and that every attempt gets a new nonce) |
| 413 | `PAYLOAD_TOO_LARGE` | Body over 64 KiB | dead-letter |
| 422 | `VALIDATION_ERROR` | Bad JSON, missing field, header/body `event_id` mismatch, an `event_id` already received with a different body, or `occurred_at` outside the window (more than [5 min] ahead of the service clock: "occurred_at is in the future"; more than [7 days] old: "occurred_at is too old") | dead-letter; nothing is stored, so after fixing the clock or body the same `event_id` can be re-sent |
| 422 | `UNKNOWN_EVENT_TYPE` | Type not handled by this version | dead-letter |
| 429 | — | Rate limited (if Caddy rate-limits the route) | retry |
| 503 | `SERVICE_BUSY` | Lock timeout, statement timeout, deadlock or serialization failure (SQLSTATE 55P03, 57014, 40P01, 40001); nothing written; `Retry-After: 1` | retry |
| other 5xx / network | — | Service or DB down | retry |

200 `data` (EventResult):

```json
{
  "event_id": "7f6c1c1e-4a9b-4a63-9d55-0c2f4f3b8a10",
  "type": "post.created",
  "outcome": "awarded",
  "amount": 10,
  "rule_key": "post:p_123:earn:u_42:1",
  "entry_id": 981,
  "action_day": "2026-11-23",
  "duplicate": false
}
```

`outcome` for `post.created` is one of `awarded`, `phone_unverified`, `no_place_tag`,
`no_new_media`, `caption_too_short`, `daily_post_limit`, `daily_cap_reached`, `already_processed`,
`paused`, `user_banned`, `not_eligible`, `deletion_pending`, `under_age`, `age_unknown`,
`test_group`. A post that earns 0 is still a 200: the event was handled.
For `post.deleted` it is `taken_back`, `not_earned`, `unlocked` or `already_processed` (§6), with a
signed `amount` (0 or negative) and, when part of the take-back was written off, `written_off`.
For the user events (`user.banned`, `user.unbanned`, `user.earning_changed`, `user.age_changed`,
`user.deletion_requested`, `user.deletion_cancelled`) and `creator.eligibility_changed` it is `applied` or `stale_version`
(§6), with amount 0 and no `rule_key`, `entry_id` or `action_day`. For
`campaign.activity_completed` it is `awarded`, `already_processed`, `paused`, `user_banned`,
`not_eligible`, `deletion_pending`, `under_age`, `age_unknown`, `test_group`, `campaign_ended`,
`outside_window`, `daily_quota_reached` or `sponsor_empty` (§6).
For `review.created` it is `awarded`, `held_for_review`, `already_processed`, `paused`,
`user_banned`, `not_eligible`, `deletion_pending`, `under_age`, `age_unknown`, `test_group`,
`phone_unverified`, `own_venue`, `place_review_limit`, `daily_review_limit` or `daily_cap_reached`; for `review.deleted` `taken_back`, `not_earned`,
`unlocked` or `already_processed` (§6).
For `app.opened` it is `awarded`, `daily_cap_reached`, `already_processed`, `stale_day`,
`not_counted`, `paused`, `user_banned`, `not_eligible`, `deletion_pending`, `under_age`,
`age_unknown`, `test_group` or `phone_unverified` (§6), with
`streak_day`, `freezes_used` and `day7` when the day counted.
For `creator.views_qualified` it is `already_processed`, `month_closed`, `revised`,
`stale_revision`, `paused`, `user_banned`, `not_eligible`, `outside_window` or `counted` (§6), with
`amount` 0 (no points move), no `rule_key`, `entry_id` or `action_day`, and `amount_lak`: the
creator cash `post_day` amount in LAK, 0 when no row was written. `amount_lak` is absent for every
other type.

`paused` means a kill switch was off when the event was processed (`earn.rule.post` or
`earn.category.create` for a post or reel; `earn.rule.review` or `earn.category.create` for a review; `earn.rule.sponsor_activity`, `earn.category.play` or
`game.sponsor.{sid}` for a campaign action; see `ops/kill-switches.md`): amount 0, no ledger entry,
and the post or action is recorded as decided (not qualified). It is **never paid later**, even
after the switch is turned back on, and it does not use a daily bracket slot. The relay must not
resend it.

`user_banned` means the author was banned (§6 `user.banned`) when the event was processed. It is
checked after `already_processed` and `paused`, before the earn rule, and is the same as `paused`:
amount 0, no ledger entry, the post decided (not qualified) with outcome `user_banned` in
`post_decisions`, **never paid later** even after an unban, no daily bracket slot used.

`not_eligible` means the author may not earn (§6 `user.earning_changed` with `can_earn: false`: a
staff account, or an active vendor or sponsor member) when the event was processed. It is checked
right after `user_banned` (a banned author gets `user_banned`) and is the same as `paused`: amount
0, no ledger entry, the post decided (not qualified) with outcome `not_eligible`, **never paid
later** even after the user can earn again, no daily bracket slot used.

Then, in this order, the account lifecycle (intents 0052-0054), each the same as `paused` (decided,
not qualified, **never paid later**, no daily bracket slot):

- `deletion_pending`: the user asked to delete the account (§6 `user.deletion_requested`) and has
  not cancelled.
- `under_age`: the event's Lao day is before the user's 13th birthday (18th for a sponsor campaign
  action), from §6 `user.age_changed` (Spec §3.3).
- `age_unknown`: no birth date is known (no `user.age_changed`, or one with null dates) and the
  service runs with `EARN_AGE_UNKNOWN=refuse` (Spec §3.3 "asked once before their first earn"; the
  default is `allow` until the switch-over in `ops/age-check.md`).
- `test_group`: the user is in the no-points test group of the running test (`ops/test-group.md`).
  A new user seen for the first time during a run is assigned here, once.

## 5. Idempotency

Two layers, both inside the one write transaction:

1. **`event_id`** — stored in `inbound_events` with a SHA-256 of the body in canonical JSON form
   (key order and whitespace do not matter). A second delivery of the same id and the same content
   returns the stored result with `duplicate: true` and writes nothing. The same id with different
   content is a 422 `VALIDATION_ERROR` ("event_id reused with a different payload"). The outbox
   should still store and resend the exact body bytes: the HMAC is over the raw bytes.
2. **`rule_key`** — unique on `point_entries`
   (`{source_type}:{source_id}:{type}:{user_id}:{seq}`, e.g. `post:p_123:earn:u_42:1`), plus
   `post_decisions` (PK `user_id, post_id`): a post is decided once. A later `post.created` for the
   same `post_id` under a new event id (e.g. after an edit) earns nothing, whether the first
   decision qualified or not; it gets `already_processed`. A post is taken back once
   (`post:p_123:take_back:u_42:1`): a later `post.deleted` for it gets `already_processed`.
   A user's Lao day is decided once by `app.opened` (`streak_days`, one row per user and day;
   `streak:2026-12-01:earn:u_42:1` and, on Day 7, `…:2`): every later open that day gets
   `already_processed`.

User events (`user.banned`, `user.unbanned`, `user.earning_changed`, `user.age_changed`,
`user.deletion_requested`, `user.deletion_cancelled`, `creator.eligibility_changed`) have no
`rule_key`; instead the per-user **`version`** (T37) orders them: `user_status`, `earn_eligibility`,
`user_ages`, `account_deletions` and `creators` each keep the highest version applied, and an event
with an equal or lower version is answered `stale_version` and changes nothing (a lower
`creator.eligibility_changed` is still kept as history, §6).

The relay may therefore retry freely, and deliver in any order.

## 6. Event catalogue

### `post.created` — live

Sent when a post is published (not on draft save or edit).

```json
{
  "event_id": "7f6c1c1e-4a9b-4a63-9d55-0c2f4f3b8a10",
  "type": "post.created",
  "occurred_at": "2026-11-23T03:15:00Z",
  "data": {
    "post_id": "p_123",
    "user_id": "u_42",
    "place_tagged": true,
    "new_media_count": 2,
    "caption_length": 48,
    "phone_verified": true
  }
}
```

| Field | Rule |
|---|---|
| `post_id` | required, non-empty; the Python `posts.id` |
| `user_id` | required, non-empty; the Python `users.id` (same value as the JWT `sub`) |
| `place_tagged` | post has a place tag |
| `new_media_count` | ≥ 0; photos/videos uploaded for this post (not reused) |
| `caption_length` | ≥ 0; caption length in characters (Unicode code points) |
| `phone_verified` | the author's phone is verified at `occurred_at` |
| `kind` | optional (intent 0050): `post` (also when absent) or `reel`; anything else is 422. A reel is decided by exactly the post rules below, in the same `post_id` namespace and `rule_key`, and taken back by `post.deleted`; only the entry's `reason` differs (`Reel`, shown in History) |
| `phone_id` | optional, 1–128 bytes; the author's verified phone record id (Spec B.1 "who"); stored on the entry, no rule reads it yet |
| `device_id` | optional, 1–128 bytes; the app install id from `expo-secure-store` (Spec §3.0); stored on the entry for the 1a anti-fraud checks |
| `occurred_at` | RFC 3339 with offset; the Lao day (UTC+7) of this time sets the daily limits. Must be within [5 min] ahead of and [7 days] behind the service clock, otherwise 422 (stops a bad producer clock from opening a fresh daily cap on another day) |

Earn rule (Business §3, Spec §1.2; current draft in `docs/spec-source.md`): phone verified, place
tagged, ≥ 1 new media, caption ≥ [10] chars → posts 1–3 of the Lao day earn [+10], posts 4–5 earn
[+5], then 0; counting categories capped at [150]/day; points locked [7 × 24 h] from when this
service writes the entry (not `occurred_at`, so a late delivery is not already unlocked).

### `user.banned` — live

Sent when the backend bans a user (in the same transaction as the ban, like every outbox row).
Schema: `contracts/events/user.banned.v1.schema.json`.

```json
{
  "event_id": "0b8e2f4a-6c1d-4e9a-8f3b-2d7c5a1e9b40",
  "type": "user.banned",
  "occurred_at": "2026-11-23T03:15:00Z",
  "data": {
    "user_id": "u_42",
    "version": 7,
    "kind": "timed",
    "until": "2027-01-15T17:00:00Z"
  }
}
```

`kind` and `until` are optional (intent 0043 proposal 7, the names of
`contracts/http/backend-ban.proposal.md`); points accepts them before the backend sends them.

| Field | Rule |
|---|---|
| `kind` | optional: `cheating` or `timed`, may be `null`. Not a closed list (spec req. 15, the safe side; owner 2026-12-10): absent, `null` or any other value is 200 and bans the user like any ban, and a creator's cash is held as `ban_unknown`, like `cheating` |
| `until` | RFC 3339 with offset (or `null`): required when `kind` is `timed`, and then after `occurred_at` (otherwise 422, the ban is not applied). With any other kind it is ignored and the kind kept. Points stores it on a timed ban's hold; the backend still ends the ban with `user.unbanned` |

### `user.unbanned` — live

Sent when the backend lifts a ban. Same shape, `"type": "user.unbanned"`. Schema:
`contracts/events/user.unbanned.v1.schema.json`.

| Field | Rule |
|---|---|
| `user_id` | required, non-empty; the Python `users.id` (same value as the JWT `sub`) |
| `version` | required, integer ≥ 1. One counter per user in the backend `events` module, shared by every user event (`user.banned`, `user.unbanned`, later `user.deleted`), bumped in the same transaction as the change; it only goes up (T37) |
| `occurred_at` | RFC 3339 with offset; same [5 min] / [7 days] window as `post.created`, otherwise 422 |

Effect (T4, before 1a):

- The service keeps one row per user in `user_status` (`banned`, `version`, `event_id`). An event
  applies only when its `version` is higher than the stored one (`applied`); an equal or lower one
  is a 200 `stale_version` and changes nothing, so a late `user.unbanned` cannot undo a newer
  `user.banned`. A user with no row is not banned; an unban for an unknown user stores
  `banned = false` at its version, so an older ban arriving later is stale too.
- While banned, every `post.created` of the user gets `user_banned` (§4): no points, never paid
  later. After an unban, later posts earn again.
- No points move and no ledger entry is written, so the pull feed (§8) shows nothing for these
  events.
- **1a spending (intent 0034, built):** a voucher **issue** (`POST /api/v1/buddy-points/vouchers`)
  reads `user_status` in its write transaction after the wallet lock and refuses a banned user with
  403 `USER_BANNED`: no voucher, no points move (Spec §2.1). A redeem does not read the ban: a
  voucher issued before the ban stays usable (Spec §3.2 timed ban; open question in the spec).
- A ban racing a post (both in flight) may still let that post earn, as with a kill switch: the ban
  applies to events processed after it commits.
- **Creator payout holds (intent 0043, built):** an applied `user.banned` of a user with a
  `creators` row or creator cash opens a hold in `creator_payout_holds` in the same transaction
  (`ban_cheating`, `ban_timed` with `ends_at` = `until`, or `ban_unknown` for no kind, a `null` or
  an unknown kind; cheating and unknown get `review_due_at` = `occurred_at` +
  `CREATOR_BAN_HOLD_DAYS` [90]), with the event's
  `event_id`. A newer ban while that hold is open moves it to the new kind, end, review date and
  `event_id`; an applied `user.unbanned` releases it (`released_by` = `system`). A
  `stale_version` event never touches a hold, so a late, older ban cannot reopen one after a newer
  unban. No line, batch or audit row is written here: the hold row is the record
  (`ops/payout.md` §5).

### `user.earning_changed` — live

Sent by identity when whether a user may earn Buddy Points changes (owner rule 2026-11-27: only
users and creators earn; staff accounts never earn, and an active member — owner, admin or staff —
of a vendor or sponsor earns nothing while the membership is active). Delivered like
`user.banned` (signed, same envelope). Schema: `contracts/events/user.earning_changed.v1.schema.json`.

```json
{
  "event_id": "7c3a1f9e-4b2d-4e8a-9f1c-3d5b7a9e2c40",
  "type": "user.earning_changed",
  "occurred_at": "2026-11-23T03:15:00Z",
  "data": {
    "user_id": "u_42",
    "can_earn": false,
    "reason": "vendor_member",
    "version": 9
  }
}
```

| Field | Rule |
|---|---|
| `user_id` | required, non-empty; same value as the JWT `sub` |
| `can_earn` | required, boolean |
| `reason` | required, one of `vendor_member`, `sponsor_member`, `staff_account`, `none` |
| `version` | required, integer ≥ 1: identity's `accounts.status_version`, so it only goes up per user (T37); not shared with `user.banned`, whose sender keeps its own counter (points orders each in its own table: `earn_eligibility`, `user_status`) |
| `occurred_at` | RFC 3339 with offset; same [5 min] / [7 days] window as `post.created`, otherwise 422 |

Effect (intent 0018):

- One row per user in `earn_eligibility` (`can_earn`, `reason`, `version`, `event_id`) under the
  same version guard as `user_status`: higher version → `applied`, equal or lower → 200
  `stale_version`, nothing changes. A user with no row can earn (a normal user).
- While `can_earn` is false, every `post.created` of the user gets `not_eligible` (§4): no points,
  never paid later. After a newer `can_earn: true`, later posts earn again.
- No points move and no ledger entry is written, so the pull feed (§8) shows nothing.
- **1a spending (intent 0034, built):** a voucher issue refuses a user whose `earn_eligibility`
  row has `can_earn = false` with 403 `NOT_ELIGIBLE`, read after the wallet lock; `USER_BANNED`
  wins when both apply. Since intent 0058 the issue runs the whole `SpendRefusal` order: ban,
  eligibility, pending deletion, age.
- Points earned before the change stay in the wallet.

### `creator.eligibility_changed` — live (points side; the identity producer is still to build)

A user's **whole** creator state at `version` (intent 0041): whether the creator may be paid out,
the Founding Creator window and the latest month-close target result. Sent by identity through its
outbox and signed HTTP relay (same envelope and secret as `user.banned`) in the same transaction as
every change that can change it, with `accounts.status_version` bumped. Schema:
`contracts/events/creator.eligibility_changed.v1.schema.json`; vectors `creator.eligibility_changed.*`.

```json
{
  "event_id": "5d2f7a10-3c4b-4e8f-9a61-2b7c9d0e4f18",
  "type": "creator.eligibility_changed",
  "occurred_at": "2026-12-31T17:20:00Z",
  "data": {
    "user_id": "u_42",
    "version": 15,
    "payout_ready": true,
    "founding_from": null,
    "founding_until": null,
    "target": {
      "month": "2026-12",
      "met": true,
      "followers": 240,
      "followers_target": 100,
      "views_30d": 3150,
      "views_target": 1500
    }
  }
}
```

| Field | Rule |
|---|---|
| `user_id` | required, 1–128 bytes; same value as the JWT `sub` |
| `version` | required, integer ≥ 1: identity's `accounts.status_version`, so it only goes up per user (T37) |
| `payout_ready` | required, boolean: 18+, KYC level `creator_payout` verified and not wiped, consent `creator_terms` accepted and not withdrawn. Does **not** gate earning (Business #22) |
| `founding_from`, `founding_until` | both null, or both `YYYY-MM-DD` Lao dates, `founding_until` ≥ `founding_from`, `founding_from` not before `CREATOR_LAUNCH_DAY`; the Founding window, both days included |
| `target` | null (never checked) or `month` (`YYYY-MM`), `met`, `followers`, `views_30d` (≥ 0), `followers_target` (≥ [100]), `views_target` (≥ [1,500]); `met` must equal `followers ≥ followers_target AND views_30d ≥ views_target` |
| `occurred_at` | RFC 3339 with offset; same [5 min] / [7 days] window as `post.created`, otherwise 422. Its Lao day (`effective_on`) is the first day the snapshot applies |

Anything else (a missing field, only one founding date, a target below its floor, `met` that
disagrees with its numbers, a Founding window before `CREATOR_LAUNCH_DAY`) is 422
`VALIDATION_ERROR` and nothing is stored; the relay dead-letters it (§2).

Effect (intent 0041):

- Every new `(user_id, version)` is appended to `creator_eligibility` (append-only, with
  `effective_on`, `event_id`, `received_at`). The `creators` row (one per user, locked `FOR UPDATE`
  after the `inbound_events` row) takes the version and its `payout_ready` when the version is
  higher → `applied`. An already stored version, or a lower one (a late delivery, still kept as
  history), is `stale_version`; the current state never goes back.
- `payout_ready_first_at` is the earliest `occurred_at` of any payout-ready snapshot: a late one
  can move it earlier, nothing moves it later or clears it.
- No points or creator cash move, nothing in the pull feed (§8). Who earns creator cash on a day is
  `creator.EligibleOn` over the snapshot in force that day (intent 0042 reads it per post).

### `user.age_changed` — live (points side; the producer is still to build)

Sent by tripbuddy-backend (identity once it owns profiles) when a user's birth date is set, changed
or removed (intent 0052, Spec §3.3). It carries **only the Lao dates the user turns 13 and 18**,
never the birth date. Schema: `contracts/events/user.age_changed.v1.schema.json`.

```json
{
  "event_id": "3f6b1c2d-8e4a-4b7f-9a1c-5d2e7f8a9b01",
  "type": "user.age_changed",
  "occurred_at": "2026-11-23T03:15:00Z",
  "data": {
    "user_id": "u_42",
    "turns_13_on": "2015-04-02",
    "turns_18_on": "2020-04-02",
    "version": 3
  }
}
```

| Field | Rule |
|---|---|
| `user_id` | required, non-empty |
| `turns_13_on`, `turns_18_on` | both required; both `YYYY-MM-DD` with the 18th after the 13th, or both `null` (no birth date on file) |
| `version` | required, integer ≥ 1, per-user monotonic (T37) |

Effect: one row per user in `user_ages` under the version guard (`applied` / `stale_version`). Every
earn compares the event's Lao day with the dates: before the 13th birthday → `under_age`; a sponsor
campaign action before the 18th → `under_age`; no row or null dates → `age_unknown` while
`EARN_AGE_UNKNOWN=refuse`, else allowed (cmd/api default `allow`). A voucher issue calls
`ledger.Service.SpendRefusal` with the reward's `min_age` (intent 0058): 403 `UNDER_AGE` or
`AGE_UNKNOWN`; `reward.upserted` accepts `min_age` 13–18 only. **Before switching to `refuse`, the
producer must send the event for every existing user** (`ops/age-check.md`), or nobody earns.

### `user.deletion_requested` / `user.deletion_cancelled` — live (points side; the producer is still to build)

Sent by tripbuddy-backend when a user asks to delete the account and when the user undoes it within
the grace period (intent 0053, Spec §3.2). Same shape as `user.banned` (`user_id`, `version`).
Schemas: `contracts/events/user.deletion_requested.v1.schema.json`,
`contracts/events/user.deletion_cancelled.v1.schema.json`.

- `occurred_at` of `user.deletion_requested` is when the user asked: the [30-day] grace counts from
  it. One row per user in `account_deletions` under the version guard.
- While the request stands, every earn answers `deletion_pending` and a voucher issue answers 403
  `DELETION_PENDING` (`SpendRefusal`, intent 0058). After a newer `user.deletion_cancelled`,
  earning and spending resume.
- After the grace, `cmd/deletion` first cancels and refunds the user's open vouchers
  (`cancel_reason` `user_deleted`), then removes the whole balance (`ops/deletion.md`); the pull
  feed shows the refunds as `points.refunded` and the forfeit as `points.expired` with
  `source_type` `deletion`: a consumer must tell it from a real expiry by `source_type` (never word
  it "your points expired"). A cancel that arrives after it changes the state but gives nothing
  back.

### `creator.views_qualified` — live (points side; the tripbuddy-backend producer is still to build)

One post's count of qualified Reel views (a watch of 40 s or more in one viewing) or photo clicks
(10 s or more) on one Lao day (intent 0042). tripbuddy-backend sends one event per post per Lao day
after the day ends, through its outbox and signed relay (`EVENTS_SECRET`). During the check (until
the end of the 14th of the next month, Lao time) it may send the same post and day again with a
higher `revision`; a count is corrected that way, never by editing an outbox row. Schema:
`contracts/events/creator.views_qualified.v1.schema.json`; vectors `creator.views_qualified.*`.

```json
{
  "event_id": "9a4e2c71-5b3d-4f8e-a1c6-7d2b8e0f3a95",
  "type": "creator.views_qualified",
  "occurred_at": "2027-01-05T17:30:00Z",
  "data": {
    "post_id": "p_123",
    "user_id": "u_42",
    "metric": "reel_views_40s",
    "quantity": 412,
    "earn_day": "2027-01-05",
    "posted_at": "2026-12-28T04:10:00Z",
    "revision": 1
  }
}
```

| Field | Rule |
|---|---|
| `post_id` | required, 1–128 bytes: the backend's post or Reel id |
| `user_id` | required, non-empty: the post's creator (JWT `sub`) |
| `metric` | required: `reel_views_40s` (Reel) or `photo_clicks_10s` (photo post); fixed per post |
| `quantity` | required integer, 0 to [1,000,000]: this post's views or clicks that qualified on `earn_day` |
| `earn_day` | required `YYYY-MM-DD`: the Lao day the views qualified; before the Lao date points receives the event (the day is over) and not before the Lao day of `posted_at` |
| `posted_at` | required, RFC 3339 with offset; opens the 60-day window (day 1 = its Lao day); fixed per post |
| `revision` | required integer ≥ 1 per (`post_id`, `earn_day`): 1 for the first count, one higher per correction |
| `occurred_at` | when the backend computed the count; same [5 min] / [7 days] window as `post.created` |

422 `VALIDATION_ERROR`, nothing stored (the relay dead-letters it; fix and re-send): malformed data
or a field outside its rule; `user_id`, `metric` or `posted_at` different from the post's first
count; a stored (`post_id`, `earn_day`, `revision`) with a different `quantity`.

Effect (intent 0042), in the event transaction after the `inbound_events` row, `creator.earn` read
before it:

1. `already_processed`: this revision is stored with the same count. Nothing changes.
2. `month_closed`: the creator cash close of the Lao month of `earn_day` has run. Nothing is
   stored; a later fix is a dispute (intent 0045).
3. The day is already decided: the revision is stored, no money moves; `revised` when it is the
   highest so far, else `stale_revision`. The month close pays the highest revision.
4. Otherwise this count decides the day, first that applies: `paused` (`creator.earn` off),
   `user_banned`, `not_eligible` (the post's creator had no basis on the Lao posting day: decided
   once per post from intent 0041's snapshot in force that day), `outside_window` (after day 60),
   `counted`. A day decided other than `counted` is **never paid**, whatever comes later.
   `counted` with `quantity` > 0 writes one `creator_earnings` `post_day` row of
   floor(`quantity` × rate) LAK (key `post_day:<post_id>:<earn_day>`).

Creator cash is LAK, never points: nothing in the pull feed (§8). The month close
(`cmd/creatorclose`, `ops/creator-close.md`) turns the estimate into the final amount.

### `post.deleted` — live

Sent when a published post is deleted (in the same transaction as the delete). Schema:
`contracts/events/post.deleted.v1.schema.json` (intent 0032).

```json
{
  "event_id": "5d2a9c7e-1f3b-4e6a-8c0d-9b4e2f7a1c50",
  "type": "post.deleted",
  "occurred_at": "2026-11-23T03:15:00Z",
  "data": {
    "post_id": "p_123",
    "user_id": "u_42"
  }
}
```

| Field | Rule |
|---|---|
| `post_id` | required, non-empty; the Python `posts.id`, as sent in `post.created` |
| `user_id` | required, non-empty; the post's author, as sent in `post.created` |
| `occurred_at` | RFC 3339 with offset: when the post was deleted; same [5 min] / [7 days] window as `post.created`, otherwise 422 |

Effect (Spec §3.1, Business §3 take-backs; one transaction under the wallet lock):

- **`taken_back`**: the post earned an entry and was deleted (`occurred_at`) before the entry's
  points unlocked ([7 × 24 h] after it was written). A `take_back` entry of the same amount
  reverses it (`reverses_entry_id`, `rule_key` `post:{post_id}:take_back:{user_id}:1`). The
  balance never goes below 0: the part it no longer holds is recorded once in `fraud_write_offs`
  and answered as `written_off`; `amount` is what was taken (negative, 0 when nothing was left,
  then no entry and no `entry_id`). None of the post's points count as locked any more: neither
  the part taken back nor the part written off. With `ledger.funder_shadow` on, the funder account
  of the entry's own funder and Lao day is debited first. The pull feed shows a
  `points.taken_back` item when an entry was written.
- **`unlocked`**: deleted after the points unlocked: they stay, nothing is written.
- **`not_earned`**: the post has no earn entry (it did not qualify, was refused, or is unknown).
  When no `post.created` was processed for it yet (the relay does not keep order), the post is
  recorded as decided (`post_decisions` outcome `post_deleted`, not qualified), so its late
  `post.created` gets `already_processed` and is never paid.
- **`already_processed`**: the post's points were already taken back (an earlier `post.deleted`
  under another `event_id`); nothing moves again.
- A ban, `can_earn: false` or an earn kill switch does not stop a take-back: they refuse earning,
  and a take-back only removes what the post earned. Edits below the earned level (partial
  take-back) are not handled yet.

### `campaign.activity_completed` — live (points side; the tripbuddy-backend producer is still to build)

Sent through the outbox when a user completes one sponsor activity (game round, quest step, kiosk
check-in), in the same transaction as the completion row. The backend does not send it for a user
under 18. Schema: `contracts/events/campaign.activity_completed.v1.schema.json` (intent 0037).

```json
{
  "event_id": "3b0d6c1e-8a1f-4d2e-9c55-1e2f4f3b8a77",
  "type": "campaign.activity_completed",
  "occurred_at": "2026-12-20T09:41:00Z",
  "data": {
    "campaign_id": "6f1c2b7e-2d1a-4c55-8f0e-5b8f1d2a9c10",
    "activity": "kiosk_checkin",
    "activity_id": "chk_8812",
    "user_id": "u_42",
    "phone_id": "ph_9",
    "device_id": "inst_77"
  }
}
```

| Field | Rule |
|---|---|
| `campaign_id` | required uuid: the points service's campaign id (`GET /api/v1/admin/campaigns`) |
| `activity` | required; must equal the campaign's `activity` |
| `activity_id` | required, 1–128 bytes: the backend's id of this completion, unique per completed action |
| `user_id` | required, non-empty; same value as the JWT `sub` |
| `phone_id`, `device_id` | optional, 1–128 bytes; stored on the entry as for `post.created` |
| `occurred_at` | same [5 min] / [7 days] window as `post.created`; its Lao day is the quota day |

An unknown `campaign_id`, an `activity` other than the campaign's, or a campaign made without
`points_per_action` is 422 `VALIDATION_ERROR`: a configuration bug, nothing stored (fix and re-send
the same `event_id`).

Checks, in order (one transaction under the wallet lock); every outcome but the first is stored in
`campaign_decisions` for (user, `activity_id`), so the action is **never paid later**, even under a
new `event_id`, after a top-up or with the switch on again:

1. **`already_processed`**: the action was decided by an earlier event.
2. **`paused`**: `earn.rule.sponsor_activity` (seeded **off**), `earn.category.play` or
   `game.sponsor.{sid}` was off when the event was received.
3. **`user_banned`**, then **`not_eligible`**, **`deletion_pending`**, **`under_age`** (sponsor
   games are [18]+) / **`age_unknown`**, **`test_group`**: as for posts (§4).
4. **`campaign_ended`**: the campaign was ended (`POST /api/v1/admin/campaigns/{id}/end`).
5. **`outside_window`**: `occurred_at` is before `starts_at` or at/after `ends_at`.
6. **`daily_quota_reached`**: the user already received `quota_per_user_day` from the campaign on
   that Lao day.
7. **`sponsor_empty`**: the sponsor account holds less than the amount (no partial pay).
8. **`awarded`**: `amount` = min(`points_per_action`, what is left of the day's quota), taken from
   the sponsor's slices (always, whatever `ledger.funder_shadow` says) and booked as an `earn`
   entry: category `play` (not in the [150]/day cap), `funded_by` `sponsor:{sid}`, spendable right
   away, `rule_key` `campaign:{activity_id}:earn:{user_id}:1`. With the shadow on, the user's
   `user:{u}:sponsor:{sid}` account is credited from `sponsor:{sid}`.

### `reward.upserted` — live (points side; the tripbuddy-backend producer is still to build)

The backend owns rewards (T9); points keeps a snapshot per `reward_id` and copies it into each
voucher at issue (intent 0034, migration 00014). Schema:
`contracts/events/reward.upserted.v1.schema.json`, vectors `contracts/events/vectors/reward.upserted.*`.

| Field | Rule |
|---|---|
| `reward_id` | required, 1–128 bytes |
| `vendor_id` | required, `[A-Za-z0-9_-]{1,64}` (it names the switch `redeem.vendor.<id>`) |
| `cost_points` | required, 1–1,000,000 |
| `face_value_lak` | required, 1–1,000,000,000 |
| `tripbuddy_share_lak` | required, 0–`face_value_lak`; equal to it when `funded_by` = `tripbuddy` |
| `funded_by` | required, `tripbuddy`, `vendor_split` or `sponsor:<id>` |
| `min_bill_lak` | required, 0–1,000,000,000 ([3×] the face value, Spec Appendix A) |
| `min_age` | required, 13–18 (points knows only the 13th and 18th birthdays, intent 0052; 14–18 is checked against the 18th) |
| `stock_limit` | integer ≥ 0 or null (no limit): most issued + redeemed vouchers at one time |
| `hidden_from` | RFC 3339 or null: no new vouchers from this instant (withdrawn, vendor notice day, Spec §5.2) |
| `version` | required, ≥ 1, only goes up per reward (T37) |

Effect: higher version → `applied`, equal or lower → `stale_version`; the whole row is replaced.
Issued vouchers keep the values they copied. Withdrawing a reward = this event with `hidden_from`.

### `vendor.staff_changed` — live (points side; producer still to build)

`vendor_id` (as above), `user_id` (the JWT `sub`), `active` (boolean), `version` (≥ 1, per
vendor and user). One row per (vendor, user) in `vendor_staff` under the version guard. Active
staff may redeem that vendor's vouchers (`POST /api/v1/buddy-points/vouchers/redeem`) and may not
get a voucher there (403 `OWN_VENUE`, Spec §4.1). Schema:
`contracts/events/vendor.staff_changed.v1.schema.json`.

### `vendor.closed` — live (points side; producer still to build)

`vendor_id`. The vendor closed suddenly (Spec §5.2): in the event's transaction every `issued`
voucher of the vendor is cancelled (`cancel_reason` `vendor_closed`) and refunded at once,
**spendable at once** (Spec §2.2 step 3); outcome `vouchers_refunded`. A refund first pays down an
open fraud write-off (`write_off_recoveries`, migration 00050). A redelivery is a duplicate; a
second `vendor.closed` with another `event_id` finds nothing open. The backend also sends the
vendor's rewards again with `hidden_from` so nothing new is issued. A vendor leaving **with notice**
is not this event. Schema: `contracts/events/vendor.closed.v1.schema.json`.
### `review.created` — live (points side; the tripbuddy-backend producer is still to build)

Sent through the outbox when a review is published (not on edit). Schema:
`contracts/events/review.created.v1.schema.json` (intent 0050). The backend sends hashes, never the
review text or files.

```json
{
  "event_id": "8c1e4b2a-3d5f-4a7b-9e0c-1f2a3b4c5d60",
  "type": "review.created",
  "occurred_at": "2026-11-23T03:15:00Z",
  "data": {
    "review_id": "r_310",
    "user_id": "u_42",
    "place_id": "pl_77",
    "vendor_id": "v_9",
    "phone_verified": true,
    "stars": 5,
    "text_length": 64,
    "text_sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
    "photo_sha256": ["60303ae22b998861bce3b28f33eec1be758a213c86c93c076dbe9f558c11c752"],
    "video_sha256": [],
    "visited": true
  }
}
```

| Field | Rule |
|---|---|
| `review_id` | required, non-empty; the backend's review id (global: another user's id is 422) |
| `user_id` | required, non-empty; same value as the JWT `sub` |
| `place_id` | required, non-empty; the reviewed place |
| `vendor_id` | optional; the partner vendor whose venue the place is. An **active** `vendor_staff` row (vendor, user) makes the review `own_venue` (Spec §4.1) |
| `phone_verified` | the author's phone is verified at `occurred_at` |
| `stars` | 1–5 |
| `text_length` | ≥ 0; text length in characters (Unicode code points), surrounding whitespace trimmed |
| `text_sha256` | optional, 64 lowercase hex: SHA-256 of the UTF-8 text, surrounding whitespace trimmed; absent when there is no text |
| `photo_sha256`, `video_sha256` | required arrays (may be empty), at most [20] each, 64 lowercase hex: SHA-256 of each file as uploaded |
| `visited` | the backend's answer: a confirmed hangout stay or a redeemed voucher at this place in the last [7] days |
| `phone_id`, `device_id` | optional, 1–128 bytes; stored on the entry as for `post.created` |
| `occurred_at` | when the review was written; same [5 min] / [7 days] window; its Lao day is the review's day for the limits and the cap, and the points unlock [7 × 24 h] after it |

Checks, in order (one transaction under the wallet lock; Spec §1.3, §4.4):

1. **`already_processed`**: a review row exists (an edit, or a `review.deleted` that came first).
2. **`paused`**: `earn.rule.review` (seeded **off**, migration 00054) or `earn.category.create` was off.
3. **`user_banned`**, then **`not_eligible`**, **`deletion_pending`**, **`under_age`** /
   **`age_unknown`**, **`test_group`**: as for posts (§4). A flagged review approved later is
   checked again the same way (on its written day) and refused, not paid, if one applies then.
4. **`phone_unverified`**.
5. **`own_venue`**: the author is active staff of `vendor_id`.
6. Points: [5] stars + [10] text ≥ [30] + [15] ≥ [4] photos or ≥ 1 video + [10] visited (max [40]).
7. **`place_review_limit`**: a qualified review of the same place within [30 × 24 h].
8. **`daily_review_limit`**: [3] qualified reviews already on that Lao day.
9. **`daily_cap_reached`**: no room under the [150]/day counting cap; else amount = min(points, room).
10. Automatic check (exact matches): the same `text_sha256` (text ≥ [30]) on any account's review
    within [30 × 24 h] (`duplicate_text`), or a photo/video hash this user already used on another
    review (`photo_reused`) → **`held_for_review`**: amount 0, no entry, the review waits in the
    staff queue (`GET /api/v1/admin/reviews`); approving it later pays it (re-clamped to the room
    left on its day), rejecting it pays nothing.
11. **`awarded`**: an `earn` entry, category `create`, `rule_key` `review:{review_id}:earn:{user_id}:1`,
    reason `Review`, `spendable_after` = `occurred_at` + [7 × 24 h]. [10%] of awarded reviews (by
    review id) also wait in the queue as a spot-check; rejecting one takes the points back (clamped,
    the rest written off).

Every outcome but the first stores the review (and its file hashes), so a review is never paid
later under a new `event_id`.

### `review.deleted` — live (points side; the tripbuddy-backend producer is still to build)

Sent when a published review is deleted. Schema: `contracts/events/review.deleted.v1.schema.json`.

```json
{
  "event_id": "8c1e4b2a-3d5f-4a7b-9e0c-1f2a3b4c5d61",
  "type": "review.deleted",
  "occurred_at": "2026-11-24T03:15:00Z",
  "data": { "review_id": "r_310", "user_id": "u_42" }
}
```

Effect, as `post.deleted`: **`taken_back`** while the points are locked (`rule_key`
`review:{review_id}:take_back:{user_id}:1`, reason `ReviewDeleted`, clamped at the balance, the
rest in `fraud_write_offs`); **`unlocked`** after; **`not_earned`** when nothing was paid (a
flagged review leaves the queue; an unknown review is recorded as deleted so its late
`review.created` earns nothing); **`already_processed`** when deleted or rejected before. A ban or
kill switch does not stop it.

### `app.opened` — live (points side; the tripbuddy-backend producer is still to build)

Daily streak (Spec §1.1, Appendix A "Earn · Daily", intent 0051). Sent through the outbox when the
backend receives an app session of a signed-in user. The app reports the session once it has been
in the foreground for [3 s] (or when it ends); background refresh, push delivery and offline opens
are not sessions and are not sent. Schema: `contracts/events/app.opened.v1.schema.json`.

```json
{
  "event_id": "5c1d2e3f-4a5b-4c6d-8e7f-9a0b1c2d3e4f",
  "type": "app.opened",
  "occurred_at": "2026-12-01T01:15:00Z",
  "data": {
    "user_id": "u_42",
    "foreground_seconds": 12,
    "phone_verified": true,
    "phone_id": "ph_9",
    "device_id": "inst_77"
  }
}
```

| Field | Rule |
|---|---|
| `user_id` | required, non-empty; same value as the JWT `sub` |
| `foreground_seconds` | required integer ≥ 0; under [3] → `not_counted`, nothing decided |
| `phone_verified` | required boolean; `false` → `phone_unverified`, nothing decided (no streak before verification) |
| `phone_id`, `device_id` | optional, 1–128 bytes; stored on the entries as for `post.created` |
| `occurred_at` | when the **backend** received the session (the server's day, not the phone's); same [5 min] / [7 days] window; its Lao day is the streak day |

Checks, in order (one transaction under the wallet lock):

1. **`not_counted`**: under [3 s] in the foreground. Nothing stored but the event.
2. **`already_processed`**: the user's Lao day was already decided (`streak_days`).
   **`stale_day`**: a later day was already decided (a late delivery); streak days are decided in
   day order, so it changes nothing.
3. **`paused`** (`earn.rule.streak` or `earn.category.daily` off), then **`user_banned`**,
   **`not_eligible`**, **`deletion_pending`**, **`under_age`** / **`age_unknown`**, **`test_group`**
   (as for posts, §4), then **`phone_unverified`**: the answer follows the post order. A user
   refused by any of the user steps has the day stored as `refused` with that outcome (no streak
   day, never paid later), also while paused; an unverified
   phone decides nothing (an open after verification the same day counts); a paused day of an
   otherwise qualifying user **counts for the streak** with 0 points and is never paid later.
4. Missed days since the last streak day are saved first, oldest first: the free freeze of the
   missed day's ISO week (Monday–Sunday, Lao dates) when it is unused, then a bought freeze (max
   [2] held; bought from Phase 1b, so none yet). A saved day is a streak day with no points. If a
   missed day cannot be saved, no freeze is used and the run restarts at Day 1.
5. **`awarded`** / **`daily_cap_reached`**: the day pays [5] (`rule_key`
   `streak:{lao date}:earn:{user_id}:1`, reason `Streak`), and when the run reaches a multiple of
   [7] another [20] (`…:2`, reason `StreakDay7`; `day7: true`). Category `daily` (in the [150]/day
   cap: the bonus takes what room the +5 leaves), `funded_by` `tripbuddy`, not locked, counts as
   activity. A saved 7th day pays no bonus; the next counted day starts the new cycle. The Day 7 row
   in `streak_days` (`day7`) is the Lucky Wheel's extra spin (Phase 2, not built).

### Planned (not handled yet: the service answers 422 `UNKNOWN_EVENT_TYPE`)

- `user.phone_verified` — planned: lets the service keep its own verified flag.
- `campaign.activity_completed` — planned (intent 0037): pay a sponsor campaign's points per action
  from the sponsor's account, at most its quota per user per Lao day; proposed payload in
  `intent/0037-campaign-earns/spec.md` (needs a tripbuddy-backend producer).

Do not enqueue a planned type until this service handles it; it would dead-letter.

## 7. Worked example (bash + openssl)

`scripts/sign.sh` does the same for any internal call.

```bash
SECRET="$EVENTS_SECRET"
BODY='{"event_id":"7f6c1c1e-4a9b-4a63-9d55-0c2f4f3b8a10","type":"post.created","occurred_at":"2026-11-23T03:15:00Z","data":{"post_id":"p_123","user_id":"u_42","place_tagged":true,"new_media_count":2,"caption_length":48,"phone_verified":true}}'
TS=$(date +%s)
NONCE=$(openssl rand -hex 16)
BODY_HASH=$(printf '%s' "$BODY" | openssl dgst -sha256 -hex | sed 's/^.* //')
SIG=$(printf 'POST\n/internal/v1/events\n%s\n%s\n%s' "$TS" "$NONCE" "$BODY_HASH" | openssl dgst -sha256 -hmac "$SECRET" -hex | sed 's/^.* //')

curl -sS http://localhost:8080/internal/v1/events \
  -H 'Content-Type: application/json' \
  -H "X-Event-Id: 7f6c1c1e-4a9b-4a63-9d55-0c2f4f3b8a10" \
  -H "X-Timestamp: $TS" \
  -H "X-Nonce: $NONCE" \
  -H "X-Signature: sha256=$SIG" \
  --data-binary "$BODY"
```

Run the whole block again (new timestamp and nonce): the response has `"duplicate": true` and the
wallet does not change. Re-running only the `curl` line is a replay: 401 `INVALID_SIGNATURE`.

Python side (relay), for reference:

```python
def sign(secret: str, method: str, target: str, body: bytes) -> dict[str, str]:
    """target is the path and query exactly as sent, e.g. "/internal/v1/events"."""
    ts = str(int(time.time()))
    nonce = secrets.token_hex(16)
    canonical = "\n".join([method.upper(), target, ts, nonce, hashlib.sha256(body).hexdigest()])
    sig = hmac.new(secret.encode(), canonical.encode(), hashlib.sha256).hexdigest()
    return {"X-Timestamp": ts, "X-Nonce": nonce, "X-Signature": f"sha256={sig}"}

body = row.body.encode()  # stored bytes, signed as-is; never re-serialize between signing and sending
headers = {"X-Event-Id": row.event_id, **sign(secret, "POST", "/internal/v1/events", body)}
```

## 8. Pull feed (points-service → tripbuddy-backend)

The backend reads what happened to points (for notifications and its own views) by **pulling**;
this service never calls the backend.

`GET /internal/v1/feed?after=<id>&limit=<n>`, signed like the events call with `EVENTS_SECRET` over
the empty body (`scripts/feed.sh`). The query is part of the signed target: sign
`/internal/v1/feed?after=<id>&limit=<n>` exactly as sent.

- `after`: last id the reader has stored; 0 to start. `limit`: 1–500, default 100. Other values → 422
  `VALIDATION_ERROR`.
- Response `data`: `{"items": [...], "next_after": <id>}`. Items are ledger entries in id order:
  `id`, `type`, `user_id`, `amount` (signed), `rule_key`, `source_type`, `source_id`, `created_at`.
  `next_after` is the last item's id, or `after` when the page is empty.
- `type`: `points.earned` (earn), `points.taken_back`, `points.spent`, `points.expired`,
  `points.refunded`, `points.adjusted` (staff adjustment). `points.expired` with `source_type`
  `deletion` is an account-deletion forfeit (§6), not an inactivity expiry.
- Entries appear **15 seconds** after they are written: ids are taken before commit, so a lower id
  can commit after a higher one; the delay (longer than the service's 10 s transaction timeout, with
  `created_at` taken after the wallet lock) keeps a reader's cursor from passing it. A page ends at
  the first entry still inside the delay, even when later ids are older.
- The reader stores `next_after` in the same transaction as what it does with the items, and treats
  `id` as the dedupe key (a crash between the two re-reads the page).

## 8b. Streak reminders (points-service → tripbuddy-backend)

The backend sends the 8:00 PM push "Your {N}-day streak ends at midnight" (Spec §1.1); this service
only says who is due. `GET /internal/v1/streak-reminders?after=<user_id>&limit=<n>`, signed with
`EVENTS_SECRET` over the empty body and the query, as the feed.

- Day: today's Lao date on the service clock; call it at 20:00 Lao.
- Items: users with a run of [2]+ streak days (missed days a freeze would save on the next open
  count) and no `app.opened` decided today, as `{user_id, streak_days}`, in `user_id` order.
- `after`: the previous page's `next_after`, empty to start; `limit` 1–500, default 100 (other values
  → 422 `VALIDATION_ERROR`). `next_after` is the last user the page looked at (it may not be in
  `items`); `more` is true when the page was full (ask again with `after = next_after`, also after
  an empty page), false at the end.
- The user's "streak reminders" push setting lives in the backend: it filters before sending.

## 9. Alerts (tripbuddy-backend → points-service)

The backend detects some alerts but holds no Telegram or SMS secrets: it reports them here, and the
points monitor (`cmd/monitor`) pages on-call (Tech stack §9.3; decision T15, open). Today one
rule: `dead_letter`, any outbox item dead-lettered more than [1 h] ago (Spec §6 P1; Playbooks §4.6).
Runbook: `ops/monitor.md` "External alerts".

`POST /internal/v1/alerts`, signed as in §3 but with **`ADMIN_SECRET`** (no `X-Event-Id`):

```json
{"rule": "dead_letter", "state": "firing", "summary": "3 outbox items dead-lettered over 1 h ago; oldest 2 h 10 min"}
```

| Field | Required | Rules |
|---|---|---|
| `rule` | yes | a rule this service accepts (`monitor.External`): `dead_letter`. Any other → 422 `UNKNOWN_ALERT_RULE` |
| `state` | yes | `firing` or `resolved` |
| `subject` | no | 1–128 characters of `A-Z a-z 0-9 . _ : -`: one alert per rule and subject. Leave it out for `dead_letter` (one alert for the whole dead-letter list). Never a user id, phone number or `rule_key` (it carries the user id) |
| `summary` | when firing | at most 500 characters, no control characters (one line). Shown as is in Telegram and the staff dashboard: counts and ages only, **never user ids, phone numbers, `rule_key`s, payloads or secrets**. Ignored when resolved |

Any other field (e.g. `severity`) → 422 `VALIDATION_ERROR`: this service sets severity and playbook
(`dead_letter` → P1, `§4.6 dead_letter`).

- **`firing`** opens one alert per fingerprint (`rule`, or `rule:subject`); the monitor sends the
  opening message on its next run (≤ [5 min]) and an SMS when a P1 stays unacknowledged [15 min].
  `firing` while it is open updates the summary and `last_seen_at`: no second message.
- **`resolved`** closes the open alert; the monitor sends the "resolved" message. Nothing open →
  200 with `outcome: "not_open"`.
- **Re-send `firing` every [10 min] while the condition holds.** An alert not re-sent for [30 min]
  (`monitor.Settings.ExternalStaleAfter`) is resolved by the monitor with "Not re-sent since …", so
  a detector that died cannot hold an alert open, and on-call learns it stopped reporting.
- Every call is idempotent: retry a network error, 5xx or 503 with a new timestamp and nonce. A
  lost `resolved` is closed by the stale rule.

Detector (backend lane, not built): every [5 min], count `points_outbox` rows with
`dead_at < now() - interval '1 hour'`; above 0 → `firing` with the count and the oldest age, else
`resolved` (a repeated `resolved` is a harmless `not_open`).

200 `data`: `alert_id` (absent for `not_open`), `rule`, `fingerprint`, `severity`, `playbook`,
`outcome` (`opened`, `updated`, `resolved`, `not_open`).

| Status | `error.code` | Meaning | Caller |
|---|---|---|---|
| 200 | — | Recorded (`message: "Alert recorded"`) | done |
| 401 | `INVALID_SIGNATURE` | Bad signature (e.g. signed with `EVENTS_SECRET`), timestamp outside 300 s, nonce reused | fix secret or clock; log locally |
| 413 | `PAYLOAD_TOO_LARGE` | Body over 64 KiB | bug |
| 422 | `VALIDATION_ERROR` | Bad JSON, unknown field, bad `state`, `subject` or `summary` | bug |
| 422 | `UNKNOWN_ALERT_RULE` | `rule` not accepted here | bug, or this service not yet deployed with the rule |
| 503 | `SERVICE_BUSY` | Database busy, nothing written; `Retry-After: 1` | retry |

```bash
SIGN_SECRET="$ADMIN_SECRET" scripts/sign.sh POST /internal/v1/alerts \
  '{"rule":"dead_letter","state":"firing","summary":"1 outbox item dead-lettered over 1 h ago; oldest 1 h 5 min"}'
```
