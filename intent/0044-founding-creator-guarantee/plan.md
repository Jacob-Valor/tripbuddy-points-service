# Plan: Founding Creator list page, Part 1 only (from spec.md 2026-12-10)
Status: built (Part 1). Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

Scope: spec Part 1 (requirements 1–2), the dashboard page **Founding Creators**. Part 2 (the
guarantee: `guarantee_lines`, `cmd/guarantee`, the approve/exclude routes, `guarantee_topup`, the
**Guarantee** page) is **not built** here: it follows intent 0043 (payouts, #109/#111) and is built
only once decision #6 (guarantee on) is taken.

## Files that change
- `web/src/routes/_staff/founding-creators.lazy.tsx`: the page, lazy-loaded. Reads intent 0041's
  `GET /api/v1/admin/creators?basis=founding` (`bp.read`) through the existing `useCreators`.
- `web/src/features/creators/components/FoundingCreators.tsx`: "n of 10", the empty state, the
  table (0041's `CreatorTable`), and **Invite**.
- `web/src/features/creators/founding.ts`: `FOUNDING_CAP = 10` (HowItWorks:150; no setting holds it,
  identity enforces it) and `inviteHref`.
- `web/src/features/creators/locales/{en,lo}.json`: the page's texts (load with the lazy route);
  `web/src/locales/{en,lo}.json`: the nav label only.
- `web/src/components/shell/nav.ts`: nav entry after Creators, `bp.read`, "G then N".
- Runtime config `identity_invite_url` from `IDENTITY_INVITE_URL` (optional, absolute http(s) when
  set): `internal/platform/config/dashboard.go`, `internal/dashboard/handler.go`,
  `cmd/dashboard/main.go`, `web/src/lib/config.ts`, `web/vite.config.ts`.
- No points route, no table, no migration. Pending invites come from identity, not points.
- `web/e2e/{creators,creator-cash,creator-disputes}.spec.ts`: the sidebar "Creators" link is now
  matched exactly, since "Founding Creators" also contains it.

## Order of work
1. Runtime config field (Go and web), unset everywhere: identity has no invite flow yet.
2. Page, component, texts, nav entry.
3. Unit tests (count, empty, Invite with and without the URL) and a Playwright smoke (en + lo).

## Risks
- Identity's invite flow is not built ("Delivered by other teams"). Until `IDENTITY_INVITE_URL` is
  set, **Invite** is a disabled button with a one-line reason, never a dead link. Once identity ships
  its staff API (list with pending, file, approve, reject, revoke), the page should call it on
  identity's origin instead of linking out; that is a later PR with identity's contract.
- "n" counts today's Founding Creators (`basis=founding`), not identity's open invites: a pending or
  not-yet-started invite is not counted here.

## Proof
- `bun test` (`src/features/creators/founding.test.tsx`, locales tests, nav test), lint, typecheck,
  build, budget, types-diff.
- `bun run e2e` with `e2e/founding-creators.spec.ts` (en + lo) against the compose stack.
- `go test ./internal/dashboard/ ./internal/platform/config/ ./cmd/dashboard/`; `make check`.
