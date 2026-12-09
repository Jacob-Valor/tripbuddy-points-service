# Intent: Dashboard sign-in through identity's staff session
Author: points service (Paper Plane). Origin: ticket (draft 16 Feature Inventory item "Sign-in via
identity staff session", P0, step 0a; Sequences draft 16 §10; Identity draft 3 §6.1, §6.2, ID13,
ID26). Record: none. Status: draft. Depends on: paperplanehq/tripbuddy-auth#1.

## Problem
The dashboard signs in at tripbuddy-backend `/api/v1/auth/login`, then trades the backend token at
`/api/v1/auth/staff-token`, a route nobody will build (ID26 replaced it with identity's staff
session). So no staff member can sign in to the points dashboard in UAT or production, and 0a
cannot ship it. A step-up refusal (`STEP_UP_REQUIRED`) tells staff to sign out and in again.

## Proposed outcome
Staff sign in with their identity staff account: email and password, then the 6-digit code from
their authenticator app (or one recovery code). The session renews itself through identity, and
Sign out ends it at identity. When the staff API asks for a fresh proof (approve, reject, turning a
switch back on), the dashboard asks for the code and finishes the action without a new sign-in.

## Affected users and systems
Staff (support, finance, tech); tripbuddy-identity (tripbuddy-auth: login, TOTP challenge and
step-up, refresh, logout); `cmd/dashboard`, `web/`; k8s `points-config`.

## Constraints
No money rule changes: the staff API's guard (`type=access`, `bp`, `sid`, `amr`, `auth_time`, ID7,
ID13) stays as it is. Identity is not reachable cross-origin (no CORS); identity draft 3 §6.1 routes
its staff calls through the dashboard's own host.

## Out of scope
TOTP enrolment screens (identity's enrol / confirm with an enrolment code a super admin approved),
recovery-code renewal, identity changes.

## Open questions
- Identity's tokens must carry what the staff guard reads (`bp` from the audience's
  permission_claim, `type=access`, `auth_time`, also after refresh and step-up). Owner:
  tripbuddy-auth#1.
- Where staff enrol until a screen exists (admin portal or identity script). Owner: identity lead.
