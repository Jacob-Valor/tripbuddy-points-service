# web/ — points dashboard

Staff dashboard for Buddy Point (AdminDashboard draft 1): kill switches, adjustments with a second
approver, wallet lookup, alerts and the monthly report; Funds (intent 0038): issue log, accounts with
their slices, sponsor campaigns and sponsor statements. Built here, served by `cmd/dashboard`
(embedded `dist/`), talking to the staff API (`cmd/admin`) on the same origin.

| | |
|---|---|
| Stack | React 19.3 + React Compiler 1.0, TypeScript 7, Vite 8, TanStack Router (file routes) / Query / Table 9, Tailwind 4, Radix (shadcn style), react-hook-form + zod, Biome, Playwright |
| Packages | **bun** 1.4.5 (`packageManager`; the nix shell pins it): installs from `bun.lock`, runs the scripts and the unit tests. `bunfig.toml`: strict (isolated) `node_modules`, no versions under a day old |
| Node | 26 LTS (`.nvmrc`) runs Vite, Playwright and the budget script; the nix shell has Node 26 and bun |
| API types | `src/lib/api/generated/admin.ts` (types, and runtime lists of the contract's enums: permissions, ledger types and categories, alert severities, adjustment statuses) from `../contracts/http/admin.openapi.json`: `bun run types` (CI: `types-diff`), with the generator locked in `tools/openapi-types` (it needs the TypeScript 5 API) |
| Policy | Numbers the server enforces (approval threshold, adjustment cap, reason length, LAK per point, lock days, issue cap, sponsor LAK per point, campaign quota cap) come from `/api/v1/admin/me` (`settings`), never from the web |
| Sign-in | Identity's staff session (intent 0040, tripbuddy-auth): `POST /api/v1/auth/login` (`client_id` `points-dashboard-web`) → authenticator challenge → `POST /api/v1/auth/mfa/totp/challenge` with the 6-digit code or a recovery code → 15-minute EdDSA token (`aud=points-dashboard`, `bp.*`) and a rotating refresh token, renewed through `POST /api/v1/auth/refresh` a minute before it ends; Sign out calls `POST /api/v1/auth/logout`. A staff API `STEP_UP_REQUIRED` or `MFA_REQUIRED` opens the code prompt: identity step-up (same challenge route with the bearer token), a refresh, then the refused call once more. The browser calls these paths on its own origin: `cmd/dashboard` forwards them to `IDENTITY_URL` (identity draft 3 §6.1), vite to `IDENTITY_URL` (default identity's `make local-run`, `:8080`). TOTP enrolment is not in the dashboard |
| Runtime config | `/config.json` (`environment`, `runbook_url`) from `cmd/dashboard`; in dev and preview from `vite.config.ts` |

```bash
bun install
bun run dev             # http://localhost:5173, staff API proxied to :8081 (make up), sign-in to IDENTITY_URL
bun run build           # dist/ (+ .br/.gz); keeps dist/.gitkeep for the Go embed
bun test                # unit tests in src/
bun run e2e             # Playwright: needs `make up` (staff API + dev JWKS) and a build; identity is answered in the browser (e2e/fixtures/login.ts)
bun run lint && bun run typecheck && bun run budget
```

Rules: no optimistic updates on money or switches (the screen shows the server's answer); every
write goes through `ReasonDialog` (before → after, the server's minimum reason length, server error shown);
money is right-aligned tabular numbers (`MoneyCell`); times shown in Asia/Vientiane, sent as UTC.

Funds pages are lazy routes (`*.lazy.tsx`) and their texts live in `src/features/funds/locales/`,
loaded with them, so they stay out of the first-screen budget.
