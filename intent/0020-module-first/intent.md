# Intent: Module-first layout (Paper Plane architecture standard)
Author: zhang (TripBuddy). Origin: idea (Paper Plane `architecture.md`, standard v2.3/v2.4, survey 2026-11-30). Record: none. Status: draft; needs the CTO's (Pay) yes before Ready.

## Problem
The org standard puts each module's routes, rules and repository in its own folder, token code in one
`auth/` place and outside systems under `clients/`. This repo already layers its code (pure areas,
Postgres adapters, wiring-only `cmd/*`, an import-edge test), but routes sit in two transport packages
(`internal/api`, `internal/adminapi`, the second an "admin module" the standard rules out), token code
and the three guards are spread over `platform/authn`, `api/signed.go`, `api/wallet.go` and
`adminapi/router.go`, the Telegram, Telbiz and GitHub clients sit in `platform/`, and there is no
`ARCHITECTURE.md` (below L1). New Phase 1a modules (vouchers, creators) would copy the old shape.

## Proposed outcome
Same behaviour, standard shape: `internal/<module>/{rules, handler/, pgrepo/}`; `internal/server/{public,
staff}` only mount handlers; `internal/auth` holds every token check and guard; `internal/clients` the
outside systems; `internal/platform` config, errors, HTTP helpers, pools; `ARCHITECTURE.md` filled from
the guide's template with the departures that remain.

## Affected users and systems
Contributors and AI agents (paths, AGENTS.md, README). No API, event, data or deploy change.

## Constraints
No change to any route, status, error code, envelope, event, money rule or migration. Every existing
test keeps passing under its new path. `cmd/*` paths, image targets and `k8s/` unchanged. Old intents
keep their old paths (history).

## Out of scope
Moving `platform/config`'s value checks out of `monitor`, `auth` and the clients (listed departure);
`depguard` in `make check` (the import-edge test does the job today); splitting `ledger/service.go`
(406 lines); renaming `pgstore` to `pgrepo`.

## Open questions
Does the CTO schedule this during the 1–14 Dec build, or after the launch? Open branches that touch
`internal/api` or `internal/adminapi` will need a merge of `develop`.
