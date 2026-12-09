# Spec: Dashboard sign-in through identity's staff session (from intent.md 2026-12-09)
Status: draft. Skills applied: none (no ledger write). Contract: tripbuddy-auth branch
`feature/identity-service` (PR #1) as of 5642914.

## Requirements
1. Password step: `POST /api/v1/auth/login` `{email, password, client_id: "points-dashboard-web"}`.
   For the staff realm identity always answers `{mfa_required: true, challenge_id, enrolled,
   expires_in}` (internal/auth/session.go:160-169). An answer without `mfa_required` is refused.
2. `enrolled: false` keeps the password step and says to finish enrolment with the team lead.
3. Code step: `POST /api/v1/auth/mfa/totp/challenge` `{challenge_id, code}` (6 digits) or
   `{challenge_id, recovery_code}` (mfa.go:299-390) → tokens `{access_token, refresh_token,
   expires_in, refresh_expires_in}` (session.go:235-243). The token must have `aud`
   `points-dashboard`.
4. Errors by `error.code`, own words in en and lo: `INVALID_CREDENTIALS`, `ACCOUNT_LOCKED`
   (minutes from `details.seconds_until_unlock`), `AUTH_ACCOUNT_INACTIVE`, `AUTH_CLIENT_INVALID`,
   `RATE_LIMIT_EXCEEDED` (`details.retry_after_seconds`), `MFA_INVALID`; `MFA_CHALLENGE_EXPIRED`
   and `MFA_ENROLMENT_REQUIRED` go back to the password step. Anything else: "Sign-in failed:
   message".
5. Session in sessionStorage: access token, its end, refresh token, `sub`, `bp`, `app_sub`
   (intent 0039, empty when absent). Renewed [60 s] before the token ends through `POST
   /api/v1/auth/refresh` (rotating: one renewal at a time); any renewal failure signs out.
6. Sign out: `POST /api/v1/auth/logout` with the access token (ends this session, session.go:323-380).
7. Step-up: a staff API 403 `STEP_UP_REQUIRED` or `MFA_REQUIRED` opens a code prompt → `POST
   /api/v1/auth/mfa/totp/challenge` `{code}` with the bearer token (mfa.go:392-447) → refresh →
   the refused request is sent once more. Cancel leaves the refusal text.
8. Same origin: `cmd/dashboard` forwards exactly the four paths above (POST) to `IDENTITY_URL`
   (required, absolute http(s)); every other `/api/v1/auth/*` path is 405 on the dashboard host.
   CSP `connect-src 'self'`. `/config.json` drops `backend_url`; `BACKEND_URL` is removed.

## Design
`web/src/lib/api/identity-client.ts` (the five calls), `features/auth/session.ts` (`sessionFrom`),
`SessionProvider` (`start`, `stepUp`, `signOut`, timer renewal), `components/SignInForm.tsx`
(password, code), `components/StepUpDialog.tsx` + `reauth.ts` (prompt shared by concurrent
refusals), `points-client.ts` middleware (retry once), `identity-errors.ts` (code → text table).
Go: `internal/dashboard` `httputil.ReverseProxy` behind an allow-list; `config.Dashboard.IdentityURL`.

## Money and security check
No ledger write. The staff API still verifies every token (issuer, kid, `type`, `aud`, `sid`,
`amr`, `auth_time`); the browser only reads claims to draw screens. The forwarder passes no other
identity route, keeps the `X-Forwarded-For` chain, and sits behind the `points-staff` ingress
allow-list (D2). Tokens stay in sessionStorage as before.

## Areas of concern
- Identity tokens today carry `perm` (not `bp`), no `type`, no `auth_time`
  (internal/tokens/tokens.go:20-28, 114-128): the staff guard refuses them until tripbuddy-auth#1
  fixes Sign and refresh (owner: identity).
- Identity trusts `X-Forwarded-For` only from loopback (internal/auth/auth.go:134-149): its login
  limit and audit see the dashboard pod's address.

## Open questions carried from intent.md
See intent.md.
