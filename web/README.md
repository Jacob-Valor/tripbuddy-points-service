# web/ — points dashboard

Staff dashboard for Buddy Point (AdminDashboard draft 1): kill switches, adjustments with a second
approver, wallet lookup, alerts and the monthly report. Built here, served by `cmd/dashboard`
(embedded `dist/`), talking to the staff API (`cmd/admin`) on the same origin.

| | |
|---|---|
| Stack | React 19.3 + React Compiler 1.0, TypeScript 7, Vite 8, TanStack Router (file routes) / Query / Table 9, Tailwind 4, Radix (shadcn style), react-hook-form + zod, Biome, Playwright |
| Packages | **pnpm installs** (`pnpm-lock.yaml`, org "pnpm only"); scripts run with `pnpm run …`, unit tests with `bun test` |
| Node | 26 LTS (`.nvmrc`); the nix shell has Node 26, pnpm and bun |
| API types | `src/lib/api/generated/admin.ts` from `../contracts/http/admin.openapi.json`: `pnpm run types` (CI: `types-diff`) |
| Sign-in | tripbuddy-backend `POST /api/v1/auth/login`, then `POST /api/v1/auth/staff-token` → 15-min EdDSA token with `aud=points-dashboard` and `bp.*` (**backend T4 work, not built yet**); renewed a minute before it ends |
| Runtime config | `/config.json` (`backend_url`, `admin_api_base`, `environment`) from `cmd/dashboard`; in dev and preview from `vite.config.ts` |

```bash
pnpm install
pnpm run dev            # http://localhost:5173, staff API proxied to :8081 (make up)
pnpm run build          # dist/ (+ .br/.gz); keeps dist/.gitkeep for the Go embed
bun test                # unit tests in src/
pnpm run e2e            # Playwright: needs `make up` (staff API + dev JWKS) and a build
pnpm run lint && pnpm run typecheck && pnpm run budget
```

Rules: no optimistic updates on money or switches (the screen shows the server's answer); every
write goes through `ReasonDialog` (before → after, reason ≥ 5 characters, server error shown);
money is right-aligned tabular numbers (`MoneyCell`); times shown in Asia/Vientiane, sent as UTC.
