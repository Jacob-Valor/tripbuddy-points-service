# Plan: Staff user status (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Files that change
- `db/queries/ledger.sql` (`StaffUserState`); `make sqlc`. `db/roles.sql`: no new grant
  (`points_admin` already reads the four event tables for the review queue and the flagged-review
  approval, intents 0050 and 0052-0054); a comment says the staff view relies on them. No migration.
- `internal/ledger/userstatus.go` (new: `UserStatuses`, `UserStatusView`, `UserRecord`,
  `UserStatusRepo`), `internal/ledger/service.go` (`walletView` shared with the staff view),
  `internal/ledger/pgrepo/userstatus.go` (new: `Repo.UserRecord`, one snapshot).
- `internal/ledger/handler/staff_userstatus.go` (new), `internal/server/staff/router.go`,
  `cmd/admin/main.go`, `internal/platform/config/admin.go` (`DELETION_GRACE_DAYS`) and
  `migrate.go` (shared range check `checkGraceDays`).
- Contracts: `contracts/http/admin.openapi.json`, `docs/openapi.json`,
  `contracts/http/backend-ban.proposal.md` (new), `contracts/README.md`.
- Dashboard: `web/src/features/users/` (new: api, status rules, i18n and locales, components),
  `web/src/routes/_staff/users/index.lazy.tsx` and `$userId.lazy.tsx` (new), nav entry
  (`nav.ts`, `SidebarNavLink.tsx`, "G then U"), `nav.userStatus` in the main locales,
  `routeTree.gen.ts`, `generated/admin.ts`.
- Config and docs: `k8s/uat/manifests.yaml` (`DELETION_GRACE_DAYS` on `points-admin`),
  `.env.example`, `README.md`, `ARCHITECTURE.md`, `docs/must-test.md`.
- Tests: `internal/server/staff/userstatus_test.go`, `router_test.go`, `contract_test.go`;
  `internal/ledger/staffstatus_test.go`; `internal/ledger/pgrepo/staffstatus_test.go`;
  `internal/platform/config/admin_test.go`; `web/src/features/users/status.test.ts`,
  `locales/locales.test.ts`; `web/src/components/shell/nav.test.ts`.

## Order of work
1. Query, grants, adapter. 2. Service and its rules (age on the Lao date, test group, due date).
3. Handler, route, config, wiring. 4. Contract, OpenAPI, web types. 5. Dashboard screen.
6. Backend ban proposal. 7. Tests and docs.

## Risks
- The test group "withheld now" copies the earn rule's condition; if `inTestGroup` changes, this
  view must too (`TestUserStatusTestGroup` pins the cases).
- First-screen bundle: 148.5 KB before, 148.8 KB after (nav entry and label only; the screen is
  lazy). 1.2 KB of headroom left.
- Option not taken: calling a backend ban endpoint from the dashboard. It is not known to exist,
  and AGENTS.md forbids an endpoint that does no real work.
- Departed from the spec: none.

## Proof
`make check`; `make cover-check`; web `bun install --frozen-lockfile && bun run typecheck && bun run
lint && bun test && bun run types-diff && bun run build && bun run budget`. Named tests:
`docs/must-test.md` "Staff user status (intent 0057)".
