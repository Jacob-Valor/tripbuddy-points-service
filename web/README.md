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
| Sign-in | ID26 (intent 0040): email and password at tripbuddy-backend (`BACKEND_URL`, `/api/v1/auth/login`, renewed at `/api/v1/auth/refresh`); then the 6-digit code or a recovery code with that backend token to identity's `POST /api/v1/auth/staff/session` → 15-minute EdDSA pass (`aud=points-dashboard`, `bp.*`) and a single-use staff refresh token, renewed through `staff/refresh` a minute before the pass ends (12-hour cap). No authenticator yet: the enrolment step (`staff/totp/enroll`, enrolment code from two super-admins) shows the otpauth link, key and recovery codes. A staff API `STEP_UP_REQUIRED` or `MFA_REQUIRED` opens the code prompt: `staff/step-up` gives a pass with a fresh `auth_time`, then the refused call goes once more. Sign out forgets the session in the tab (identity has no staff sign-out). The `staff/*` paths go to this origin: `cmd/dashboard` forwards them to `IDENTITY_URL`, vite to `IDENTITY_URL` (default :8080). Texts load with the sign-in (`src/features/auth/locales/`) |
| Runtime config | `/config.json` (`backend_url`, `environment`, `runbook_url`) from `cmd/dashboard`; in dev and preview from `vite.config.ts` |

```bash
bun install
bun run dev             # http://localhost:5173, staff API proxied to :8081 (make up), password to BACKEND_URL, staff session to IDENTITY_URL
bun run build           # dist/ (+ .br/.gz); keeps dist/.gitkeep for the Go embed
bun test                # unit tests in src/
bun run e2e             # Playwright: needs `make up` (staff API + dev JWKS) and a build; the backend sign-in and identity's staff routes are answered in the browser (e2e/fixtures/login.ts)
bun run lint && bun run typecheck && bun run budget
```

Rules: no optimistic updates on money or switches (the screen shows the server's answer); every
write goes through `ReasonDialog` (before → after, the server's minimum reason length, server error shown);
money is right-aligned tabular numbers (`MoneyCell`); times shown in Asia/Vientiane, sent as UTC.

Funds pages are lazy routes (`*.lazy.tsx`) and their texts live in `src/features/funds/locales/`,
loaded with them, so they stay out of the first-screen budget.
The main dictionaries (`src/locales/`) are one chunk per language: `main.tsx` loads the saved one
before the first render, the other loads when staff switch. The toaster (sonner) is lazy too.
