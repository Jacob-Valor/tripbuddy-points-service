# Plan: Dashboard web app (from spec.md 2026-11-24)
Status: done.

## Files that change
`web/**` (config, src/, e2e/, scripts/budget.mjs), `Dockerfile` (stage web), `.dockerignore`, `nix/shell.nix`
(nodejs_26, pnpm, bun), `.github/workflows/{web.yml,ci.yml}` (ci.yml also gets the staff/report DB passwords
the compose stack needs since intents 0007/0008).

## Order of work
1. Lib tests (money, dates, session, reason) then code. 2. App shell, sign-in, overview, kill switches.
3. Playwright smoke on the real staff API. 4. Image build and a browser check under CSP.
5. Adjustments (list, filter, detail, new, approve, reject/withdraw), wallets (summary, keyset pages),
   alerts, monthly reports (download checked against the stored sha256).

## Risks
Departed from the plan: no `reconcile` screen (the staff API has no reconcile route; wallet/ledger
mismatches reach staff as monitor alerts). Found while testing: `Intl` grouping for `lo-LA` differs by
ICU build (Chromium "2,000", Node/bun "2.000"), so points use a fixed "," grouping; `validateSearch`
uses plain code so zod stays out of the first screen (149.9 → 128 KB); sign-in redirects only to a
same-site path (`//host` refused).

## Proof
`bun test` (15), `pnpm run lint|typecheck|types-diff|budget` (128 KB), `pnpm exec playwright test`
(4 passed against `make up`: kill switch round trip, reader view, two-person adjustment into the
wallet, report download), `docker build --target dashboard .` + browser check (no console errors).
