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
| Sign-in | tripbuddy-backend `POST /api/v1/auth/login`, then `POST /api/v1/auth/staff-token` → short-lived EdDSA token (`expires_in`) with `aud=points-dashboard` and `bp.*` (**backend T4 work, not built yet**); renewed a minute before it ends |
| Runtime config | `/config.json` (`backend_url`, `environment`) from `cmd/dashboard`; in dev and preview from `vite.config.ts` |

```bash
bun install
bun run dev             # http://localhost:5173, staff API proxied to :8081 (make up)
bun run build           # dist/ (+ .br/.gz); keeps dist/.gitkeep for the Go embed
bun test                # unit tests in src/
bun run e2e             # Playwright: needs `make up` (staff API + dev JWKS) and a build
bun run lint && bun run typecheck && bun run budget
```

Rules: no optimistic updates on money or switches (the screen shows the server's answer); every
write goes through `ReasonDialog` (before → after, the server's minimum reason length, server error shown);
money is right-aligned tabular numbers (`MoneyCell`); times shown in Asia/Vientiane, sent as UTC.

Funds pages are lazy routes (`*.lazy.tsx`) and their texts live in `src/features/funds/locales/`,
loaded with them, so they stay out of the first-screen budget.
