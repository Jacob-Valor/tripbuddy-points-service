# Plan: Module-first layout (from intent.md 2026-12-01)
Status: built; merged to develop in #23 (2026-12-01). No spec.md: no behaviour changes; this plan is
the design. Accepted by: Pay (CTO), 2026-12-01, as reported by zhang.

## Target tree
```
cmd/*                         unchanged: wiring only
internal/
  <module>/                   rules (pure), handler/ (routes), pgrepo/ or pgstore/ (+ sqlc)
    ledger/handler            events, feed, wallet (Public); staff wallet (Staff)
    killswitch/handler        signed internal list/put (Internal); staff list/put (Staff)
    adjust/handler            staff adjustments
    monitor/handler           staff alerts
    report/handler            staff report list and CSV
    earn, audit               no routes
  server/public               cmd/api router: mounts handlers, signed table   (was internal/api)
  server/staff                cmd/admin router: staff guard, /me, per-user limit (was internal/adminapi)
  auth/                       tokens, HMAC, nonces, RequireUser, RequireSigned, StaffGuard (was platform/authn + guards)
    authtest/ pgnonces/
  clients/telegram|telbiz|github                                            (was platform/*)
  platform/config|testpg|apperr|httpx|pgutil|ratelimit|serve|contract       (config, testpg were internal/*)
```

## What changed, by file
- Moves (`git mv`, imports rewritten): `platform/authn` → `auth` (package `auth`, `authntest` →
  `authtest`), `platform/{telegram,telbiz,github}` → `clients/`, `config` and `testpg` → `platform/`,
  `api` → `server/public`, `adminapi` → `server/staff`; `sqlc.yaml` nonce output path.
- Guards to `internal/auth`: `signed_guard.go` (`RequireSigned`, `SignedBody`, signature headers,
  `MaxSignedBody` = old `api.MaxEventBody`), `user_guard.go` (`RequireUser`, `UserID`, `Tokens`),
  `staff_guard.go` (`StaffGuard`: `Require`, `Need`, `StepUp`, `FreshAuth`; `Staff(ctx)`;
  `StaffAudience` and `Perm*` = old `adminapi.Audience`, `adminapi.Perm*`).
- Handlers to the modules, code unchanged apart from the receiver: `ledger/handler` (`events.go`,
  `feed.go`, `wallet.go`, `staff_wallet.go`; `HeaderEventID`), `killswitch/handler` (`internal.go`
  with `signedError`, `staff.go`), `adjust/handler`, `monitor/handler`, `report/handler`.
- `platform/httpx/request.go`: `FieldErr` (was `api.fieldError`), `QueryInt`, `DecodeJSON`,
  `Decode`, `ErrBadBody`, `MaxJSONBody` (were `adminapi` helpers, same 16 KiB cap).
- Routers keep their `Deps` (cmd/* and tests unchanged in shape); staff `Deps` fields now use the
  handler packages' interfaces.
- `internal/arch_test.go`: edge table for the new tree (no module imports `internal/server`;
  `platform`, `auth`, `clients` import no module; one `unless` for `platform/config`); adapter and
  `testpg` paths.
- Tests moved with their package (`server/public`, `server/staff`), `../../` paths one level deeper,
  `staff(…)` test helper renamed `staffToken(…)`.
- Docs: `ARCHITECTURE.md` (new, L1), AGENTS.md "Architecture", README, REVIEW.md,
  `contracts/README.md`, `docs/events.md`, `docs/must-test.md`, eval 0010, `scripts/sign.sh`; one
  description in `contracts/http/admin.openapi.json` → `make openapi`, `bun run types`.

## Proof
`make check` (vet, lint, sqlc-diff, tidy-check, all tests with Postgres), `make openapi-diff`,
`bun run types-diff`, `make smoke` against the compose stack.

## Risks
Open branches that touch `internal/api` or `internal/adminapi` need `develop` merged in and their
imports moved. No runtime change is intended; the router tests and the contract tests prove the
served routes and the OpenAPI files still match.
