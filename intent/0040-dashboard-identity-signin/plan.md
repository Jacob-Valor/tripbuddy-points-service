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
