# Intent: Internal-call signing like payments and identity, behind one router guard
Author: backend (Paper Plane). Origin: ticket (architecture review of draft 16). Record: none. Status: draft.

## Problem
The architecture review of draft 16 found, before the points service is deployed:
- **#2:** points signs internal calls as HMAC over `"<ts>.<body>"` (`X-Timestamp`,
  `X-Signature: sha256=<hex>`). Payments and the planned identity service sign
  `METHOD\nPATH?QUERY\nTS\nNONCE\nhex(SHA256(body))` with ±300 s and a single-use nonce (FACTS:
  "Internal calls (payments, and identity per ID8)"). Points binds neither method nor path and has
  no nonce, so a captured body can be replayed, or sent to another route, within 300 s; and the
  backend would need a second signer just for points.
- **#3:** each handler checks its own signature (`readSigned` in `internal/api/signed.go`, called
  from `events.go`, `feed.go`, `admin_switches.go`). The router registers the `/internal/v1/*`
  routes with no shared guard, so a new internal route can ship unauthenticated.

## Proposed outcome
Every internal call to points is signed the same way as payments and identity, so tripbuddy-backend
uses one signer for all three. A captured call cannot be replayed or redirected. No `/internal`
route can be added without the signature check, and a test proves it.

## Affected users and systems
tripbuddy-backend (event relay T6, admin kill-switch calls and feed reader: not built yet, so they
start on the new recipe), this service (router, authn, a nonce table, the retention job), ops
(scripts, runbooks). App users see nothing.

## Constraints
Nothing is deployed, so the old scheme is replaced, not kept beside the new one. Secrets stay as
they are (`EVENTS_SECRET` for events and feed, `ADMIN_SECRET` for kill switches). Nonces must be
shared by every API replica (Postgres). The runtime role gets only the grants it needs.

## Out of scope
Key rotation with two secrets per caller (payments has it; points has none today). The backend's
signer (tripbuddy-backend, its own PR). The backend's `X-Request-ID` handling (review #6, backend repo).

## Open questions
None.
