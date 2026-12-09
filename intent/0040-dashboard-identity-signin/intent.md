# Intent: Dashboard sign-in through identity's staff session (ID26)
Author: points service (Paper Plane). Origin: ticket (draft 16 Feature Inventory item "Sign-in via
identity staff session", P0, step 0a; decision ID26, `tripbuddy-point/draft_16/Decisions.md:149`;
Identity draft 3 §6.1, `architecture/TripBuddy_IdentityService_draft_3.md:225-232, 375-377`; ADR
`architecture/TripBuddy_IdentityBesideBackend_draft_1.md:9, 16, 28`). Record: none. Status: draft.
Depends on: paperplanehq/tripbuddy-auth#1 building identity's ID26 staff routes.

## Problem
The dashboard signs in at tripbuddy-backend `/api/v1/auth/login`, then trades the backend token at
`/api/v1/auth/staff-token`, a route nobody will build: ID26 replaced it at stage 1 with identity's
staff session (draft 3:221). So no staff member can sign in to the points dashboard in UAT or
production, and 0a cannot ship it. A step-up refusal (`STEP_UP_REQUIRED`) tells staff to sign out
and in again.

## Proposed outcome
Staff sign in with their backend email and password, as today. The dashboard then asks for the
6-digit code from their authenticator app (or one recovery code) and opens identity's staff session
with the backend token (draft 3:229, 375). The pass renews itself every 15 minutes through identity,
up to the 12-hour session cap. A staff member without an authenticator sets one up in the
dashboard with the enrolment code two super-admins issued (draft 3:232-233). When the staff API asks
for a fresh proof (approve, reject, turning a switch back on), the dashboard asks for the code and
finishes the action without a new sign-in (draft 3:377).

## Affected users and systems
Staff (support, finance, tech); tripbuddy-backend (login and refresh, unchanged); tripbuddy-identity
(tripbuddy-auth: `staff/session`, `staff/refresh`, `staff/step-up`, `staff/totp/enroll`);
`cmd/dashboard`, `web/`; k8s `points-config`.

## Constraints
No money rule changes: the staff API's guard (`type=access`, `bp`, `sid`, `amr`, `auth_time`, ID7,
ID13) stays as it is. No backend code change (ID26). Identity's staff routes live on its staff-only
host (D2, `Decisions.md:125`; draft 3:229-232); the dashboard reaches them on its own origin.

## Out of scope
Identity changes; recovery-code renewal; a QR code for enrolment; a backend or identity sign-out
call (develop had none, identity has no staff sign-out route).

## Open questions
- Error codes the design does not name for the staff routes (TOTP lock, no grant, not `ADMIN_*`,
  not enrolled, bad enrolment code): spec.md proposes identity's existing codes. Owner:
  tripbuddy-auth#1.
- Whether a recovery code travels in `totp_code` at `staff/session` (draft 3:229 names only that
  field; draft 3:375 counts recovery codes at sign-in). Owner: tripbuddy-auth#1.

## Changes after the ID26 decision
The first version of this intent (and PR #69's first commits) built the sign-in against the code on
tripbuddy-auth#1: staff signing in to identity with their own password (`/api/v1/auth/login`,
client `points-dashboard-web`, `/mfa/totp/challenge`). On 2026-12-09 the owner kept ID26 instead:
the password stays at the backend and identity only exchanges the backend token. The outcome above
is rewritten to that; enrolment moved from out of scope into the outcome.
