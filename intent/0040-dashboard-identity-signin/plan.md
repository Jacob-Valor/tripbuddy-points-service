# Plan: Dashboard sign-in through identity's staff session (from spec.md 2026-12-09)
Status: built (feature/dashboard-identity-signin). Accepted by: <engineer>, <date>.

## Files that change
- Go: `internal/dashboard/handler.go` (forwarder for the four `staff/*` paths; CSP `connect-src`
  with the `BACKEND_URL` origin; `backend_url` in `/config.json`), `internal/platform/config/dashboard.go`
  (`BACKEND_URL` and `IDENTITY_URL`, both required), `cmd/dashboard/main.go`, their tests;
  `internal/server/staff/contract_test.go` (reads `identity-client.ts` for `AUDIENCE`).
- Web: `src/lib/api/backend-client.ts` (develop's, minus the staff-token exchange),
  `identity-client.ts` (four staff routes), `errors.ts` (`details`, `isReauthCode`),
  `points-client.ts` (`staffAuth` retry), `src/lib/config.ts` (`backend_url`),
  `src/lib/i18n-scoped.ts` (lazy dictionaries; Funds moved onto it),
  `src/features/auth/{session,session-store,staff-pass,reauth,signin-errors,i18n}.ts`, `SessionProvider.tsx`,
  `components/{SignInForm,EnrolStep,CodeField,FormAlert,StepUpDialog}.tsx`,
  `features/auth/locales/{en,lo}.json` + `locales.test.ts`, `src/components/AppShell.tsx` (mounts
  the prompt), `features/adjustments/components/{DecisionButtons,NewAdjustmentDialog}.tsx` (own
  wallet, intent 0029), `vite.config.ts` and `.env.example` (`BACKEND_URL`, `IDENTITY_URL`
  proxy for `/api/v1/auth/staff`), main locales en + lo.
- e2e: `fixtures/login.ts` (backend sign-in and identity's staff routes stood in for in the
  browser), `signin.spec.ts`, `issue-approve.spec.ts` (step-up), `pages.spec.ts`.
- Config and docs: `k8s/{uat,prod}/kustomization.yaml` (`BACKEND_URL` kept, `IDENTITY_URL` added),
  `k8s/README.md`, `docker/compose.yaml` (comment), `ops/dashboard.md`, `web/README.md`.

## Order of work
1. Go forwarder allow-list and config, with tests (four paths forwarded, others 405, 502 when
   identity is down or silent, both URLs required).
2. Backend client back; identity client for the staff routes; session read/store vs make/renew.
3. Sign-in form steps (password, code, enrolment), error table; step-up prompt and the points
   client retry.
4. e2e stand-ins and specs; docs and k8s.

## Risks
- The browser calls the backend cross-origin (as on develop) and identity on its own origin:
  `cmd/dashboard` forwards the `staff/*` paths because identity's staff host has no CORS (draft
  3:221, 229).
- First-screen budget: 150 KB. The sign-in texts and the code that makes a session would put it
  over; texts load with the lazy `/login` and staff-layout chunks (measured 149.2 KB).
- Enrolment has no QR code (no library); a staff member on a desktop types the key into the app.
- Real end to end waits for identity's staff routes (tripbuddy-auth#1); the e2e signs its own
  passes in the design's shape.

## Proof
`make check`; `cd web && bun install --frozen-lockfile && bun test && bun run typecheck && bun run
lint && bun run types-diff && bun run build && bun run budget`; compose stack + `make smoke` + `bun
run e2e` (`signin.spec.ts`: wrong password, locked, wrong code then recovery code, TOTP lock, no
grant, enrolment, renewal, expired backend token; `issue-approve.spec.ts` step-up);
`go test ./internal/dashboard/ -run TestForwardsStaffSessionCallsToIdentity`.

## Changes after review (independent verdict on #69)
- Forwarder: bounds the whole identity call (connect, answer, body) at 10 s, inside the server's
  30 s WriteTimeout (`TestSilentIdentityTimesOut`); reads a body whole up to 64 KiB first and
  refuses a larger one with 413 `REQUEST_TOO_LARGE` before identity sees it; drops the browser's
  `Cookie` and query; drops identity's `Set-Cookie` and its copies of this host's security
  headers; identity down answers 502 `IDENTITY_UNAVAILABLE` in the API envelope, shown as an
  outage text. Test: `TestIdentityForwardKeepsTheOriginClean`.
- Identity records this pod's address for staff calls (it trusts `X-Forwarded-For` only from
  loopback today): identity's proxy should trust the points egress range. Not changeable here.
- If identity sends its answer headers and then stalls, the call is still cut at 10 s, but the
  browser already has the status, so it sees a cut-off answer and the generic sign-in error, not
  the outage text.
- Own wallet (intent 0029 outcome 3): the pending row and the create toast say an adjustment to
  your own wallet (by `sub` or `app_sub`) always needs a second person; the form shows "needs a
  second person" for it at any amount (`ownWallet`, `DecisionButtons.test.ts`). The reason shows to
  every viewer of the request page; Approve is hidden from the wallet owner, matching #68's
  `SELF_ADJUSTMENT`.

## Changes after the ID26 decision
The owner kept ID26 on 2026-12-09 (`Decisions.md:149`). What the code does now, against the plan
above's first version (identity password login):
- Sign-in: password at the backend (develop's `backendAuth.login`), then `staff/session` with the
  backend token. Identity's `/auth/login`, `/mfa/totp/challenge`, `/auth/refresh` and
  `/auth/logout` are no longer called or forwarded; `BACKEND_URL` is back in config, k8s,
  `/config.json` and the CSP.
- Session: holds the backend tokens beside the pass. `staff-pass.ts` `renew` spends the staff
  refresh token (refresh or step-up) and, on `AUTHENTICATION_ERROR`, refreshes the backend token
  once and repeats. Step-up returns the new pass itself, so no refresh follows it.
- Enrolment is built (`EnrolStep.tsx`), inside the lazy `/login` chunk; a separate route would have
  to carry the backend token across a navigation.
- Sign out makes no call (identity has no staff sign-out; develop never called the backend's).
- Error table follows the staff routes (spec requirement 7); five codes are proposals for
  tripbuddy-auth#1 (`ACCOUNT_LOCKED` for the TOTP lock, `AUTHORIZATION_ERROR`, `MFA_INVALID`,
  `MFA_ENROLMENT_REQUIRED`, `MFA_ENROLMENT_CODE_INVALID`); the design's 403
  `details.reason=mfa_required` also opens the enrolment step.
- Departure: the sign-in texts moved to `features/auth/locales/` (lazy, like Funds) and Funds'
  hook became the shared `lib/i18n-scoped.ts`; without it the first screen measured 150.1 KB.

## Changes after review (independent verdict on cf0c150)
- When identity refused the repeat after a backend refresh (a wrong step-up code), the new backend
  pair was lost and the session kept the spent one, so the next attempt signed the person out.
  `renew` now hands the renewed pair to `keep` before the repeat, and `SessionProvider` saves it
  (never into a session signed out meanwhile). Test: "backend refreshed, repeat refused".
- The design's not-enrolled answer (403, `details.reason=mfa_required`, draft 3:267) opens the
  enrolment step whatever its code.
- Citations: backend sign-in is draft 3 §6.4 (draft 3:375); the error table names which codes the
  design gives and marks the five proposals.

## Changes after review (verdict on 9fea40b)
- A renewal or step-up still in flight across a sign-out and someone else's sign-in in the same tab
  could save the old person's pass over the new session (or sign the new person out when it
  failed). `session-store.ts` now holds the session with a generation that sign-in and sign-out
  bump; each renewal or step-up writes through a writer taken when it was called, which does
  nothing once its generation has passed. Test: `session-store.test.ts`.
