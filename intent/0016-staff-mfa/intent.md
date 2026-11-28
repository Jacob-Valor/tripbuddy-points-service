# Intent: Identity token checks, stale-if-error keys and staff MFA in the staff API
Author: backend (Paper Plane). Origin: ticket (draft 16: TechStack §5.1, §5.4b; identity draft 3 §6.2, §11). Record: none. Status: draft.

## Problem
Draft 16 moves token issuing to `tripbuddy-identity-service` (T25, T40). Before the points deploy
(identity stage 1, T39) and before the 1a switch-on, points must verify those tokens the way every
verifier does, and staff money actions must need a second factor:
- **ID7 (token contract):** points checks no `iss`, allows no clock drift (a token 1 s past `exp` on
  a pod whose clock runs ahead is refused), accepts any `kid` string (a forged kid costs a JWKS
  refetch once a minute), and ignores `sid`, `amr`, `auth_time`. Staff tokens carry `sid` from stage 1.
- **ID6 (decided 2026-11-25):** after 10 minutes without a successful JWKS fetch every staff and
  app call fails. An identity outage stops the dashboard (and the API once it uses JWKS) within
  10 minutes. Decision: keep the last good keys up to [24 h] while fetches fail.
- **T36 / ID13 (staff MFA, before 1a):** staff sign in with a password only (FACTS: "No staff MFA").
  A phished password approves adjustments and turns stopped features back on.

## Proposed outcome
- Tokens from another issuer, with a forged `kid` or far past expiry are refused; 30 s of drift is
  tolerated; a forged kid never reaches the network.
- An identity outage of up to [24 h] does not log anyone out of points; a key identity removes is
  still dropped on the next successful fetch.
- With `STAFF_REQUIRE_TOTP` on, only TOTP sign-ins reach the staff API. Approve, reject and turning a
  feature back on need a sign-in at most [5 min] old; stopping a feature never does. The dashboard
  tells staff to confirm with their authenticator code.

## Affected users and systems
Staff on the points dashboard (`web/`, `cmd/admin`), app users once `cmd/api` sets `JWKS_URL`,
tripbuddy-identity-service (issuer, `kid`, claims), tripbuddy-backend (step-up endpoint, admin
kill-switch screen), ops (runbooks, manifests).

## Constraints
No money rule changes. `cmd/api` keeps its HS256 fallback exactly as today while `JWKS_URL` is
empty. `STAFF_REQUIRE_TOTP` stays off through 0a (T36). Values in brackets are proposals: they become
settings with the draft's default.

## Out of scope
Identity's own TOTP, lockout and recovery codes (ID19); the backend `POST /api/v1/auth/step-up` and
the dashboard's code field (T36 work list); step-up on the immediate-apply path ≤ 1,000 ([optional]
in ID13); permission grants (identity, ID16); the live staff status check (identity, ID18); the
session caps (identity and backend, ID15).

## Open questions
- The internal kill-switch route (`PUT /internal/v1/kill-switches/{key}`, HMAC with `ADMIN_SECRET`)
  carries no user token, so points cannot check step-up there; ID13 names `set <key> on`. The
  backend admin screen must step up before it calls. Owner: CTO + backend lead.
