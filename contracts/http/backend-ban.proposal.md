# Proposal: staff ban, timed ban and unban in tripbuddy-backend

Status: **built on both sides, not merged** (intents 0057, 0059). Dashboard side: this repo's
`feature/user-ban` (intent 0059, `web/src/lib/api/backend-ban.ts` through `backend-client.ts`, base
`BACKEND_URL`; the Ban / Unban actions on User status, shown with `bp.ban`). Backend side:
tripbuddy-backend `feature/user-ban` (module `app/modules/user_ban`), stacked on
`feature/points-outbox` (signed outbox and relay). The dashboard must not merge before the backend.
Owner: backend lead; to confirm with the tech lead.

**As built in the backend (departures from the text below):**
- Only the `ADMIN_SUPER` role may call the three routes (the backend has roles, not a `users.ban`
  permission); others get 403 `FORBIDDEN`. Identity should grant `bp.ban` only to super-admins so
  the dashboard shows the buttons to the same people.
- Step-up is built for the two POSTs (GET has none): the backend reads `auth_time` from its own
  access token and answers 403 `STEP_UP_REQUIRED` when it is older than `STEP_UP_MAX_AGE_SECONDS`
  [300 s] or missing. Only a backend sign-in (`POST /api/v1/auth/login`) stamps it; `/auth/refresh`
  carries it forward unchanged. The backend has no authenticator-code route and identity's staff
  step-up does not re-issue the backend pair, so the dashboard cannot clear it with its code prompt:
  it shows the step-up text with "Sign in again" (a full sign-in) and the staff member repeats.
- Write limit (burst) is built: one token bucket per staff user (`sub`) shared by ban and unban,
  10 per minute with a burst of 5 (as the points staff API); over it 429 `RATE_LIMIT_EXCEEDED` with
  `details.retry_after_seconds`. With Redis down these two writes fail closed: 503
  `RATE_LIMIT_UNAVAILABLE` (the dashboard shows its outage text; the same request is safe to
  repeat). GET is not limited. Order: role, step-up, body and idempotency key, limit.
- The body is inside the backend envelope's `data`; `changed_at` has milliseconds; `version` is the
  per-user event version (0 when the user never had an event).
- `Idempotency-Key` is optional; a key reused with a different body → 409 `IDEMPOTENCY_KEY_REUSED`.
  A ban equal to the current one answers 200 with the current state and sends no event.
- A caller who is banned gets 403 `ACCOUNT_BANNED`. 422 `VALIDATION_ERROR` names the field in
  `fields[0].field`; 429 has `details.retry_after_seconds`. `reason` is capped at 1,000 characters.
- `GET` returns `history` (≤ 20, newest first), items `BanChange`: `{id: string, banned: boolean,
  kind: "cheating"|"timed"|null, until: string|null, reason: string|null, changed_by: string|null,
  changed_at: string, version: integer|null, source: string|null}`. `id` is the audit row's UUID
  (`audit_logs.id` is text), unique and never null: clients key on it. Rows written before the ban
  API, or by the older paths (`PUT /users/{id}/ban`, `PATCH /users/{id}/status`, which now also
  audit and send events), can have null `version`, `reason`, `source` and `changed_by`, and a ban
  from those paths has kind null;
  the review-author suspension is a `cheating` ban. Datetimes are UTC ISO-8601 with an offset.
- Unban has no staff check. A timed ban ends by a cron every minute (actor `system`, source
  `expiry`); the relay sends every minute, so points learns within about two minutes.
- Events: `user.banned` `{user_id, version, kind?, until?}` (`until` only for `timed`);
  `user.unbanned` `{user_id, version}`.

**Decisions (tech lead Jacob-Valor, 2026-12-11):**
1. Any admin may **not** undo a staff ban. The older admin routes (`PUT /users/{id}/ban`,
   `PATCH /users/{id}/status`, open to every admin role) refuse to lift or change a ban whose
   `users.ban_kind` is set unless the caller has a `USER_BAN_ADMIN_ROLES` role (`ADMIN_SUPER`):
   403 `BAN_REQUIRES_SUPER_ADMIN`. The dashboard has a text for it, though it only calls the routes
   above.
2. Step-up and the burst limit are built on the backend (above), not accepted as gaps.

Why the backend: it is the source of truth for users and their ban / delete status (TechStack §2).
Points only consumes `user.banned` / `user.unbanned` (contracts in `../events/`, T4, T37) and
refuses earning and spending while a user is banned. Points must never hold its own ban flag, or the
two would disagree.

Product rules this serves (Spec draft 16 §3.2):

| Kind | Points | Open vouchers | Creator earnings |
|---|---|---|---|
| `cheating` | Lost | Cancelled | Held [90 days], cancelled if confirmed |
| `timed` (not for cheating) | Kept; no earning or spending while banned [proposal] | Usable again after the ban ends | Held until the ban ends |

## Routes (backend, JSON envelope as every backend route)

Base: the backend admin API. All three take the staff member's **backend access token**
(`Authorization: Bearer`, the same token the dashboard already holds as `backendAccess` and
sends to identity for its staff pass, ID26), never the points staff pass.

### `POST /api/v1/admin/users/{user_id}/ban`

```json
{ "kind": "cheating", "until": null, "reason": "Fake reviews from 6 accounts on one phone" }
{ "kind": "timed", "until": "2027-01-15T17:00:00Z", "reason": "Abusive messages to a vendor" }
```

- `kind`: `cheating` | `timed`. `until`: required for `timed` (UTC ISO-8601 with offset, in the
  future, at most [365 days] ahead), must be `null` for `cheating`.
- `reason`: required, at least 5 characters after trimming (same as points' `audit.MinReasonLen`);
  stored in the audit log, never shown to the user.
- Header `Idempotency-Key` (UUID): a retry with the same key and body answers the first result.

200:

```json
{
  "user_id": "u_123",
  "banned": true,
  "kind": "timed",
  "until": "2027-01-15T17:00:00Z",
  "version": 42,
  "changed_by": "staff-sub",
  "changed_at": "2026-12-09T03:00:00Z"
}
```

Errors (clients branch on `error.code`): 401 `AUTHENTICATION_ERROR`; 403 `FORBIDDEN` (no ban
permission), `STEP_UP_REQUIRED` (sign-in older than [5 min], ID13), `CANNOT_BAN_STAFF` (staff are
disabled through identity, ID18); 404 `USER_NOT_FOUND`; 409 `ALREADY_BANNED` (the body differs from
the current ban: change it by unbanning first, so every change has its own reason); 422
`VALIDATION_ERROR`; 429 `RATE_LIMIT_EXCEEDED`.

### `POST /api/v1/admin/users/{user_id}/unban`

```json
{ "reason": "Appeal accepted: shared phone in a family" }
```

200: the same body with `banned: false`, `kind: null`, `until: null`. 409 `NOT_BANNED` when the user
is not banned; other errors as above.

### `GET /api/v1/admin/users/{user_id}/ban`

The backend's current ban (the body above) plus the last [20] changes (`kind`, `until`, `reason`,
`changed_by`, `changed_at`), so staff see the kind and end time that points does not receive.

## Who may call it

- A backend admin permission, proposed name **`users.ban`** (one permission for ban, timed ban and
  unban), granted in identity like the other staff permissions (two super-admins, ID16).
- The points staff token's `bp` claim carries a matching **`bp.ban`** only so the dashboard knows
  to show the buttons; the backend checks its own `users.ban`, never `bp.ban`.
- Ban and unban both need a fresh sign-in (step-up, `auth_time` within [5 min]): unlike a kill
  switch, neither direction is an incident brake, and both change what a person can do with money.
- Per staff user write limit as the points staff API ([10]/min, burst [5]).

## Audit

One audit row per change in the backend's audit log, in the **same transaction** as the change:
actor (`sub`), action (`ban` / `unban`), `kind`, `until`, `reason`, the previous state, the new
`version`, request id and idempotency key. Readable by staff with `users.ban`; never deleted.

## Events (T37)

In the same transaction as the change, the backend bumps the user's `version` (the one per-user
counter shared by every user event) and writes the outbox row:

- ban → `user.banned` `{ "user_id", "version" }` (`../events/user.banned.v1.schema.json`);
- unban, and the **end of a timed ban** (T33c: the backend ends it on time; consumers never read
  `until`) → `user.unbanned` `{ "user_id", "version" }`.

Proposed additive fields in `data` (v1 allows extra fields; points ignores them today):
`kind` (`cheating` | `timed`) and `until`. They let points act on a cheating ban (forfeit the points
and cancel open vouchers, Spec §3.2) in a later intent; today points only refuses earn and spend.

A retried request (same idempotency key) writes no second event.

## Open questions

- Who confirms a cheating ban before the points are lost and the creator earnings cancelled, and
  how long after the ban? Owner: Product + Finance.
- Does an `ALREADY_BANNED` conflict suit support, or should a timed ban be extendable in place?
  Owner: backend lead.
- Exact permission names (`users.ban`, `bp.ban`). Owner: tech lead + backend lead.
