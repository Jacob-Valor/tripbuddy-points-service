# Plan: Dashboard sign-in through identity's staff session (from spec.md 2026-12-09)
Status: built (feature/dashboard-identity-signin). Accepted by: <engineer>, <date>.

## Files that change
- Go: `internal/dashboard/handler.go` (identity forwarder, CSP), `internal/platform/config/dashboard.go`
  (`IDENTITY_URL` replaces `BACKEND_URL`), `cmd/dashboard/main.go`, their tests;
  `internal/server/staff/contract_test.go` (reads `identity-client.ts`).
- Web: `src/lib/api/identity-client.ts` (was `backend-client.ts`), `errors.ts` (`details`,
  `isReauthCode`), `points-client.ts` (`staffAuth` retry), `src/lib/config.ts`,
  `src/features/auth/{session,reauth,identity-errors}.ts`, `SessionProvider.tsx`,
  `components/{SignInForm,CodeField,StepUpDialog}.tsx`, `src/components/AppShell.tsx` (mounts the
  prompt), `features/adjustments/components/DecisionButtons.tsx` (no Approve on one's own wallet,
  intent 0039), `vite.config.ts` and `.env.example` (`IDENTITY_URL` proxy), locales en + lo.
- e2e: `fixtures/login.ts` (identity stood in for in the browser), `signin.spec.ts`,
  `issue-approve.spec.ts` (step-up through identity), `pages.spec.ts`.
- Config and docs: `k8s/{uat,prod}/kustomization.yaml`, `k8s/README.md`, `docker/compose.yaml`
  (comment), `ops/dashboard.md`, `web/README.md`.

## Order of work
1. Go forwarder and config, with tests (four paths forwarded, others 405, 502 when identity is down).
2. Identity client, session and provider; delete the backend exchange and its types.
3. Sign-in form steps and error table; step-up prompt and the points client retry.
4. e2e fixtures and specs; docs and k8s.

## Risks
- Departure from the request: the browser does not call `IDENTITY_URL` directly (identity has no
  CORS); `cmd/dashboard` forwards, as identity draft 3 §6.1 routes it. So `IDENTITY_URL` is server
  config, not in `/config.json`.
- The StepUpDialog lives in the staff layout, not `main.tsx`: in `main.tsx` it pulled the dialog
  code into the first screen (174.8 KB against the 150 KB budget; 149.5 KB now).
- Enrolment UI not built: identity's flow shows a TOTP secret to type or scan; a QR code needs a new
  dependency and the first-screen budget has 0.5 KB left.
- Real end to end waits for identity: until its tokens carry `bp`, `type` and `auth_time`, the staff
  API refuses them; the e2e signs its own tokens in the design's shape.

## Proof
`make check`; `cd web && bun test && bun run typecheck && bun run lint && bun run types-diff &&
bun run build && bun run budget`; compose stack + `make smoke` + `bun run e2e` (signin.spec.ts,
issue-approve.spec.ts step-up); `go test ./internal/dashboard/ -run TestForwardsSignInCallsToIdentity`.

## Changes after review (independent verdict on #69)
- Forwarder: bounds the whole identity call (connect, answer, body) at 10 s, inside the server's
  30 s WriteTimeout (`TestSilentIdentityTimesOut`); reads a sign-in body whole up to
  64 KiB first and refuses a larger one with 413 `REQUEST_TOO_LARGE` before identity sees it; drops
  the browser's `Cookie` and query; drops identity's `Set-Cookie` and its copies of this host's
  security headers; identity down answers 502 `IDENTITY_UNAVAILABLE` in the API envelope, shown as
  an outage text (`auth.identityDown`). Test: `TestIdentityForwardKeepsTheOriginClean`.
- `app_sub` has no producer yet: identity's token carries none, so Approve stays visible on the
  owner's own wallet until tripbuddy-auth#1 adds it (server side: #68 `SELF_ADJUSTMENT`).
- Identity records this pod's address for staff sign-ins (it trusts `X-Forwarded-For` only from
  its own proxy): identity's Caddy should trust the points egress range, and `clientIP` should take
  the right-most untrusted address. Not changeable here.
- If identity sends its answer headers and then stalls, the call is still cut at 10 s, but the
  browser already has the status, so it sees a cut-off answer and the generic sign-in error, not
  the outage text. Nothing can change a status once sent.
- Own wallet (intent 0029 outcome 3): the pending row and the create toast say an adjustment to
  your own wallet (by `sub` or `app_sub`) always needs a second person; the new-adjustment form
  shows "needs a second person" for it at any amount (`ownWallet`, `DecisionButtons.test.ts`).
  The reason shows to every viewer of the request page (`bp.read`), not only approvers; Approve is
  hidden from the wallet owner by `sub` or `app_sub`, matching #68's `SELF_ADJUSTMENT`.
