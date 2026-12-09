# Spec: Dashboard sign-in through identity's staff session (from intent.md 2026-12-09)
Status: draft. Skills applied: none (no ledger write). Contract: decision ID26
(`tripbuddy-point/draft_16/Decisions.md:149`) and identity draft 3
(`tripbuddy-point/architecture/TripBuddy_IdentityService_draft_3.md`, cited as "draft 3:line"), as of
tripbuddy-point 30587ae. tripbuddy-auth#1 (5642914) has none of these routes yet.

## Requirements
1. Password step, unchanged from develop: `POST {BACKEND_URL}/api/v1/auth/login` `{email,
   password}` → backend tokens `{access_token, refresh_token, expires_in}`; renewal `POST
   {BACKEND_URL}/api/v1/auth/refresh` `{refresh_token}` (draft 3:375 "backend login as today").
   `BACKEND_URL` returns to `cmd/dashboard`'s config, `/config.json` (`backend_url`) and the CSP
   `connect-src`.
2. Code step: `POST /api/v1/auth/staff/session`, `Authorization: Bearer <backend token>`, body
   `{audience: "points-dashboard", totp_code}` → `{access_token, expires_in: 900, refresh_token,
   refresh_expires_in}` (draft 3:225, 229). A recovery code goes in `totp_code` (draft 3:375 counts
   recovery codes at sign-in) [proposal]. The pass must have `aud` `points-dashboard`.
3. Renewal 60 s before the pass ends: `POST /api/v1/auth/staff/refresh` `{refresh_token, audience}`
   with the backend token (draft 3:230). The staff refresh token is single use, so renewal and
   step-up never run at once. When identity answers `AUTHENTICATION_ERROR` (the backend refused its
   token, draft 3:291; the backend token lasts 120 min, draft 3:375), the dashboard refreshes the
   backend token once and repeats the call; identity checks the backend token before anything else
   (draft 3:225), so nothing was spent. Any other failure signs out.
4. Step-up: a staff API 403 `STEP_UP_REQUIRED` or `MFA_REQUIRED` opens one shared code prompt →
   `POST /api/v1/auth/staff/step-up` `{refresh_token, audience, totp_code}` with the backend token
   → a new pass with a fresh `auth_time`, same session cap (draft 3:231, 377) → the refused request
   is sent once more. Cancel leaves the refusal text.
5. Enrolment: `POST /api/v1/auth/staff/totp/enroll` `{enrollment_code}` with the backend token →
   `{otpauth_uri, recovery_codes}` shown once (draft 3:232). The dashboard shows the `otpauth://`
   link, the key from its `secret` parameter (copy button) and the 10 recovery codes; no QR code.
   Then the first code opens the session at `staff/session` (draft 3:232 "the first valid code at
   `staff/session` sets `totp_enabled_at`"). Reached from the code step's "Set up your
   authenticator", or automatically when `staff/session` answers that the account has no
   authenticator.
6. Sign out drops the session from the tab. No call: develop's dashboard made none, the backend
   logout was never called here, and identity's staff routes have no sign-out (draft 3:229-232,
   406). The staff refresh token stays valid until the 12-hour cap (draft 3:262).
7. Errors by `error.code`, own words in en and lo:

   | Code | Source | Text | Form goes to |
   |---|---|---|---|
   | `INVALID_CREDENTIALS` | backend login (`app/modules/auth/errors.py:34`) | wrong email or password | stays |
   | `ACCOUNT_LOCKED` + `seconds_until_unlock` | backend login (`auth_service.py:353`) | locked, minutes left | stays |
   | `ACCOUNT_LOCKED` without a wait | identity: 5 wrong codes → 15-min lock (draft 3:229, 375); code from draft 3:155 [proposal] | locked for 15 minutes | stays |
   | `ACCOUNT_BANNED` | backend login (`errors.py:37`) | account not active | stays |
   | `RATE_LIMIT_EXCEEDED` | backend (`retry_after_seconds`), identity (T35) | too many attempts | stays |
   | `AUTHENTICATION_ERROR` | identity: `/auth/me` answered 401 (draft 3:291) | sign in again | password |
   | `ACCOUNT_DISABLED` | identity: `/auth/me` answered 403 (draft 3:291) | account not active | password |
   | `STATUS_UNAVAILABLE` | identity: `/auth/me` timeout or 5xx (draft 3:291) | sign-in unavailable | stays |
   | `IDENTITY_UNAVAILABLE` | this host's forwarder (502) | sign-in unavailable | stays |
   | `AUTHORIZATION_ERROR` | identity: not `ADMIN_*` or no grant (draft 3:229); code as identity's other 403s (tripbuddy-auth `pkg/identityclient/http.go:41, 55`) [proposal] | no Buddy Point permissions | password |
   | `MFA_INVALID` | identity: wrong code; the design names no code, taken from tripbuddy-auth `internal/auth/mfa.go:30` [proposal] | code not right | stays |
   | `MFA_ENROLMENT_REQUIRED` | identity: no authenticator; the design names only the reason (next row) [proposal] | not set up yet | enrolment |
   | any code, 403 with `details.reason=mfa_required` | identity: not enrolled while `STAFF_REQUIRE_TOTP` is on (draft 3:267; new details go in `details.reason`, draft 3:156) | not set up yet | enrolment |
   | `MFA_ENROLMENT_CODE_INVALID` | identity: enrolment code used, expired, unapproved or another account's (draft 3:232); tripbuddy-auth's existing code [proposal] | enrolment code does not work | stays |

   Anything else: "Sign-in failed: message". Named by the design: `AUTHENTICATION_ERROR`,
   `ACCOUNT_DISABLED`, `STATUS_UNAVAILABLE` (draft 3:291), the `mfa_required` reason (draft 3:267)
   and the backend's `ACCOUNT_LOCKED` (draft 3:155). Five codes are proposals for tripbuddy-auth#1:
   `ACCOUNT_LOCKED` for identity's TOTP lock, `AUTHORIZATION_ERROR`, `MFA_INVALID`,
   `MFA_ENROLMENT_REQUIRED`, `MFA_ENROLMENT_CODE_INVALID`.
8. Same origin: `cmd/dashboard` forwards exactly the four `staff/*` paths above (POST) to
   `IDENTITY_URL` (required, absolute http(s)), with #69's hardening: 10 s deadline for the whole
   call, 64 KiB body cap (413 `REQUEST_TOO_LARGE`), browser cookie and query dropped, identity's
   `Set-Cookie` and security headers dropped, 502 `IDENTITY_UNAVAILABLE` envelope when identity is
   down or silent. Every other `/api/v1/auth/*` path is 405 on the dashboard host.
9. Own wallet (intent 0029 outcome 3, kept from #69): the pass `sub` is the staff session's account,
   whose id is the backend `users.id` (draft 3:308 "`account_id` = the backend `users.id`"; draft
   3:230 checks `/auth/me` `data.id` against it), which is the wallet `user_id`. So `sub` alone
   identifies the owner; `app_sub` is still read when a pass carries one.

## Design
- `web/src/lib/api/backend-client.ts` (develop's login and refresh, without the staff-token
  exchange), `identity-client.ts` (the four staff routes).
- `features/auth/session.ts` reads and stores a `Session` (pass, staff refresh token, backend
  tokens, `sub`, `app_sub`, `bp`); `staff-pass.ts` makes one (`claimsOf`, `sessionFrom`) and renews
  it (`renew`: refresh, or step-up with a code, with the backend-token retry).
- `SessionProvider` (`start`, `stepUp`, `signOut`, timer renewal; one refresh-token spend at a
  time); `components/SignInForm.tsx` as a three-step machine (password, code, enrolment);
  `EnrolStep.tsx`; `StepUpDialog.tsx` + `reauth.ts`; `points-client.ts` middleware (retry once);
  `signin-errors.ts` (the table above).
- Sign-in texts live in `features/auth/locales/{en,lo}.json` and load with the lazy `/login` and
  staff-layout chunks (`lib/i18n-scoped.ts`, shared with Funds), so the first screen stays under
  150 KB.
- Go: `internal/dashboard` `httputil.ReverseProxy` behind the four-path allow-list;
  `config.Dashboard.BackendURL` and `IdentityURL`.

## Money and security check
No ledger write. The staff API still verifies every pass (issuer, kid, `type`, `aud`, `sid`, `amr`,
`auth_time`); the browser only reads claims to draw screens. The forwarder passes no other identity
route and sits behind the `points-staff` ingress allow-list (D2). Tokens stay in sessionStorage as
before; the backend tokens now sit beside the pass (develop kept them there too).

## Areas of concern
- tripbuddy-auth#1 has no ID26 staff route today; until it does, no deployed dashboard can sign in.
- Identity trusts `X-Forwarded-For` only from loopback (tripbuddy-auth `internal/auth/auth.go:134-149`):
  its rate limit and audit see the dashboard pod's address.

## Open questions carried from intent.md
See intent.md.

## Changes after the ID26 decision
The first spec followed tripbuddy-auth#1's code: identity password login with client
`points-dashboard-web`, `/mfa/totp/challenge` for the code and for step-up, identity `/auth/refresh`
and `/auth/logout`, `BACKEND_URL` removed. The owner kept ID26 on 2026-12-09, so requirements 1-8
were rewritten: the backend login and `BACKEND_URL` come back, identity is reached only through
the four `staff/*` routes with the backend token, step-up returns the new pass directly (no
refresh after it), enrolment is built, sign-out makes no call, and the error table follows the
staff routes.
