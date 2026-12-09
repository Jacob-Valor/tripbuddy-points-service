# Plan: Staff ban actions on User status (from spec.md 2026-12-09)
Status: built. Accepted by: <name>, <date>.

## Files that change
- Go: `internal/auth/staff_guard.go` (`PermBan`, used by no route);
  `internal/server/staff/banperm_test.go` (new), `router_test.go` (`ban-only` token),
  `contract_test.go` (enum).
- Contracts: `contracts/http/admin.openapi.json` (`Permission` gets `bp.ban`), `docs/openapi.json`,
  `contracts/http/backend-ban.proposal.md` (status line), `contracts/README.md`.
- Web: `src/lib/api/backend-client.ts` (`backendCall`, shared by the auth calls),
  `src/lib/api/backend-ban.ts` (new), `src/features/users/ban.ts`, `banApi.ts`,
  `components/BanPanel.tsx` (new), users locales, `src/routes/_staff/users/$userId.lazy.tsx`,
  `src/routes/_staff/profile.tsx` and main locales (`perm.bp.ban`), `generated/admin.ts`.
- Tests: `web/src/features/users/ban.test.ts`, `web/src/lib/api/backend-ban.test.ts`,
  `web/e2e/user-ban.spec.ts`.
- Docs: `ops/dashboard.md`, `docs/must-test.md`.

## Order of work
1. `bp.ban` in Go, contract, types. 2. Backend client. 3. Rules and their tests. 4. Panel and
dialogs, texts. 5. e2e spec. 6. Docs and proposal status.

## Risks
- The backend's final contract may differ (field names, codes): the UI relies on the list in the
  PR body; recheck it against the backend PR before merging. Must not merge before the backend PR.
- First-screen bundle: 148.8 KB before, 149.0 KB after (`backendCall`, the enum value, the profile
  label); the ban code is only in the lazy `_userId.lazy` chunk.
- Option not taken: a separate points route proxying the ban (points would hold ban power).
- Departed from the spec: none.

## Proof
`make check`; web `bun install --frozen-lockfile && bun run typecheck && bun run lint && bun test &&
bun run types-diff && bun run build && bun run budget`. `web/e2e/user-ban.spec.ts` needs the compose
stack and Playwright's Chromium (`bun run e2e`).
