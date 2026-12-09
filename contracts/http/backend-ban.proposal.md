# Proposal: staff ban, timed ban and unban in tripbuddy-backend

Status: **proposal, built on both sides, pending departures** (intents 0046, 0048). Dashboard side:
this repo's `feature/user-ban` (intent 0048, `web/src/lib/api/backend-ban.ts` through
`backend-client.ts`, base `BACKEND_URL`; the Ban / Unban actions on User status, shown with
`bp.ban`). Backend side: tripbuddy-backend `feature/user-ban`, stacked on `feature/points-outbox`.
Any departure the backend makes from this text is recorded here before either side merges; the
dashboard must not merge before the backend. Owner: backend lead; to confirm with the tech lead.
The dashboard reads `history` as the name of the GET's list of changes and an unban change as one
with `kind: null` (assumed, to confirm: backend lead).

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
exchanges for its points staff token), never the points staff token.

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
