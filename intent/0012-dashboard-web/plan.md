# Plan: Dashboard web app (from spec.md 2026-11-24)
Status: in progress (shell, sign-in, overview, kill switches done; adjustments, wallets, alerts, reports next).

## Files that change
`web/**` (config, src/, e2e/, scripts/budget.mjs), `Dockerfile` (stage web), `.dockerignore`, `nix/shell.nix`
(nodejs_26, pnpm, bun), `.github/workflows/{web.yml,ci.yml}` (ci.yml also gets the staff/report DB passwords
the compose stack needs since intents 0007/0008).

## Order of work
1. Lib tests (money, dates, session, reason) then code. 2. App shell, sign-in, overview, kill switches.
3. Playwright smoke on the real staff API. 4. Image build and a browser check under CSP.

## Risks
First screen at 144 KB of 150: route code must stay in route chunks.

## Proof
`bun test`, `pnpm run lint|typecheck|types-diff|budget`, `pnpm exec playwright test` (2 passed against
`make up`), `docker build --target dashboard .` + browser check (no console errors).
