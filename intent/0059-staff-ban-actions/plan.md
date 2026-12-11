# Plan: Staff ban actions on User status (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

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
- Tests: `web/src/features/users/ban.test.ts`, `web/src/features/users/history.test.tsx`,
  `web/src/lib/api/backend-ban.test.ts`, `web/e2e/user-ban.spec.ts`.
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

## What the code does differently (rebase onto the ID26 sign-in, 2026-12-09)
- Renumbered from intent 0048 to 0059: the team's dashboard sign-in (intent 0040) and creator cash
  (0041-0046) took the old numbers.
- The dashboard now signs in per ID26 (backend login, then identity's staff pass; intent 0040).
  The new `Session` still keeps the backend access token (`backendAccess`, renewed by
  `staff-pass.ts` `renew` when identity answers `AUTHENTICATION_ERROR`), so the ban panel sends
  that token unchanged. `backendCall` was re-applied on top of the new `backend-client.ts` (the
  sign-in calls go through it); `web/e2e/user-ban.spec.ts` expects the stand-in's new token name
  (`backend-e2e-ban-1`).
- A backend token past its 120 minutes is refreshed only at the next pass renewal, so a ban sent in
  that window can get `AUTHENTICATION_ERROR` (spec "Areas of concern").

## What the code does differently (review fixes, 2026-12-10)
- The cheating-ban texts (`ban.kindHelp.cheating`, `ban.cheatingEffect`, English and Lao) said the
  user loses their points, open vouchers are cancelled and creator earnings are held, and that an
  unban gives nothing back. None of that is built: `user.banned` only refuses earning and spending,
  voucher redeem has no ban check, and `user.unbanned` restores both. The texts now say exactly
  that, and that forfeiture and voucher cancel are not built yet (spec req. 4).

## What the code does differently (shared ban contract, 2026-12-11)
Review of tripbuddy-backend #407 (P2): history rows can have null `version`, `reason`, `source`
and `changed_by` (older admin paths, audit rows from before the ban API), and the panel keyed rows
on `version`. The contract both sides now build to is in `contracts/http/backend-ban.proposal.md`.
- `BanChange` is `{id, banned, kind, until, reason, changed_by, changed_at, version, source}` with
  the nullable fields as the contract says; `action` became `banned`. `id` is a string: the audit
  row's UUID (the first draft of the contract said integer; the backend's `audit_logs.id` is text).
  The history keys on `id` and shows "actor not recorded", "No reason recorded.", "Source not
  recorded" for a null field and leaves a null version out (English and Lao).
- Decisions by the tech lead: any admin may not undo a staff ban (the backend's older routes
  answer 403 `BAN_REQUIRES_SUPER_ADMIN`, which has its own text here), and step-up and the burst
  limit are built on the backend, not accepted as gaps.
- `STEP_UP_REQUIRED` is now sent. Departure from the plan to reuse the dashboard's
  authenticator-code prompt: the backend reads `auth_time` from its own access token, which only a
  backend sign-in renews (`/auth/refresh` carries it forward, the backend has no code route, and
  identity's staff step-up does not re-issue the backend pair). The prompt could not clear it, so
  the dialog shows the step-up text with "Sign in again" and does not retry.
- #123's lesson: ban and unban re-read the backend ban after a refusal too (`onSettled`), so
  `ALREADY_BANNED` / `NOT_BANNED` after another staff member's change shows the new state; the
  dialogs are outside the re-read part of the panel, so the refusal stays visible. The panel has no
  `DataTable` (the history is a list keyed by `id`).
- 503 `RATE_LIMIT_UNAVAILABLE` (limit store down, ban writes fail closed) is shown as the outage
  text: the same request is safe to repeat.

## What the code does differently (verdict notes on #92, 2026-12-11)
- The backend has no `users.ban` permission; it allows only its super-admin role
  (`USER_BAN_ADMIN_ROLES` = `ADMIN_SUPER`). `ban.error.FORBIDDEN`, `perm.bp.ban` (English and Lao),
  `ops/dashboard.md` and the code comments now say so.
- The `id` key is proven by the e2e unban case, not `history.test.tsx`: `renderToString` never
  reconciles keys. With `key={c.version}` that case shows the older 10/11 row twice after the
  re-read. `docs/must-test.md` credits it.
- `docs/events.md` §2: 12 attempts dead-letter after about an hour (waits capped at 15 minutes),
  not "≈ a day", and re-queueing a dead row is the backend's job (backend #406 review, P3).
