# Spec: Dashboard web app (from intent.md 2026-11-24)
Status: accepted. Skills applied: frontend conventions from AdminDashboard draft 1.

## Requirements
1. Sign-in: backend `/api/v1/auth/login`, then `/api/v1/auth/staff-token` (proposal) → token with
   `aud=points-dashboard`; renewed 60 s before expiry (refresh the backend login on 401); any
   renewal failure signs out. Session in sessionStorage.
2. Navigation and actions follow the token's `bp.*`; the API checks every call regardless.
3. Every write: confirm dialog with before → after, reason ≥ 5 characters (same rule as the API),
   the server's error code and message shown on refusal; no optimistic updates.
4. Lao default, English switch; Vientiane times; points with Lao grouping, right-aligned.
5. First screen ≤ 150 KB gzip; `.br`/`.gz` built; API types generated from the contract.

## Design
Vite 8 + React 19.3 + React Compiler (Babel preset), TanStack Router (file routes, code split),
Query, Table 9; Tailwind 4; Radix; react-hook-form + zod; Biome; bun test; Playwright e2e against
the compose stack's real staff API (only the backend login is stood in, with tokens signed by the
dev key the compose JWKS serves). Dockerfile stage `web` (Node 26, bun, digest-pinned).

## Money and security check
No secret in the browser; staff token short-lived; CSP enforced by `cmd/dashboard` (checked in a
browser against the production image: no violations).

## Areas of concern
openapi-typescript needs the TypeScript 5 API: it is locked with typescript@5.9.3 in
`web/tools/openapi-types` (`bun run types`); the app itself type-checks with TypeScript 7.

## Open questions carried from intent.md
Staff-token endpoint.
