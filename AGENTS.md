# AGENTS.md — tripbuddy-points-service

Rules for every contributor to this repo: people and AI coding tools (Claude Code, Pi, Copilot,
Cursor…). `CLAUDE.md` points here. TripBuddy is a social tourism app for Laos, built by the
Paper Plane team in the `paperplanehq` GitHub org. This repo is the **Buddy Point** service: the
points ledger, earn rules, vouchers, approvals and money reports (product spec: current draft named
in [docs/spec-source.md](docs/spec-source.md)).

## How we work as a team

**Branches:** `feature/* | fix/* | docs/* | chore/*` → PR → `develop` → PR → `uat` → PR → `main`.

- `develop`, `uat` and `main` are protected: a pull request with 1 approval and green CI, no direct
  push, no force-push, no deletion. Start every task from an up-to-date `develop`
  (`git switch develop && git pull`), then `git switch -c feature/<short-topic>`.
- One task = one branch = one PR. Keep PRs small enough to review in one sitting. If the same task
  touches several repos, use the same branch name in each and link the PRs.
- PR into `develop` is **squash-merged**. Promotions `develop → uat` and `uat → main` are
  **merge commits** and are done by the lead. UAT releases are tagged `uat-YYYY.MM.DD`, production
  `prod-YYYY.MM.DD`; production is built only from a tag on `main`.
- Hotfix: `hotfix/<topic>` from `main` → PR into `main` → tag → merge `main` back into `uat` and
  `develop` the same day.
- Commit messages: Conventional Commits (`feat(scope): …`, `fix(scope): …`, `docs`, `chore`,
  `refactor`, `test`), subject ≤ 72 characters, written in English.
- Commit with your own GitHub account and git email — never someone else's identity.
- Push every branch that has commits. A branch that exists on one laptop has no backup and no review.

**Pull requests:** say what changed, why, and how you verified it (commands run). Write what is
**not done** in the PR body instead of leaving it silent.

**Ready for review means** (the CI check `standard / PR body is complete` enforces the body):
- a **draft PR the day the branch is created**: the board shows the work; nobody reads branches;
- body filled: what changed · how verified (commands run) · risk and what is not done ·
  `AI-assisted: yes/no`;
- under ~400 changed lines (lockfiles and generated code excluded) or the reason stated; one concern
  per PR;
- stacks at most two deep, bottom one ready; merges go bottom-up, rebase after each;
- the reviewer answers within one working day; the author answers comments the same day.

## Rules for AI coding agents

- Work only on a feature/fix branch. Never commit to, push to, merge into or promote `develop`,
  `uat` or `main`, and never approve or merge a pull request — a human does that.
- Mark the PR **AI-assisted** and list what the agent verified by actually running it.
- Never force-push a branch someone else may have pulled. Never delete a branch you did not create.
- Never touch production (deploys, prod databases, infrastructure) unless the lead asks in writing.
- Never put secrets in code, commits, PR text or logs. Ask the lead if a credential seems missing.

## Rules for everyone

- **Secrets:** never commit `.env` files, keys or tokens. `.env.example` lists every variable with a
  placeholder; dev/UAT values come from the team password vault; production secrets are sealed by the
  lead. A leaked secret is rotated, not "removed in a later commit".
- **Real and complete:** every endpoint does real work against the real database. No mock data in
  shipped code.
- **Read before you write:** search the codebase for an existing package, query or helper before
  creating a new one; reuse or extend it.
- **Don't break what works:** before changing a working endpoint or job, list what it does today and
  re-check those after your change.
- **API contract** (shared by app, portals and backend): the same JSON envelope as
  `tripbuddy-backend`; clients branch on `error.code`, never on message text; datetimes sent as UTC
  ISO-8601 with an offset.
- **Comments** explain *why* in one or two lines; no commented-out code.
- **Done means verified:** run the checks below and exercise the change yourself. "It should work"
  is not done.

## This repo

Go 1.27, chi v5, pgx v5 + sqlc, goose migrations, golang-jwt (HS256 tokens issued by
`tripbuddy-backend`), Postgres. Python sends events through an outbox (`docs/events.md`).

### Commands
- Dev shell: `direnv allow` (or `nix develop`) — pins go, sqlc, goose, golangci-lint, actionlint,
  hadolint, shellcheck, postgres, python3, openssl, curl (`flake.lock`, nixpkgs-unstable, weekly
  update PR). `GOTOOLCHAIN=local`: never let Go fetch another toolchain. `make vulncheck` runs a
  pinned govulncheck via `go run`. After editing nix files: `nix fmt`, then `nix flake check`.
- Run locally: `make up` (compose stack in `docker/`, needs `docker/.env`), `make smoke`, `make down`.
  From source: `make migrate`, `go run ./cmd/migrate roles`, then `make run` (README quick start).
  Wallet vs ledger check: `go run ./cmd/reconcile` from source, `/reconcile` in the image (no
  arguments, `DATABASE_URL`; schedule and runbook: `ops/reconcile.md`). Read-only; exit 1 = money
  bug, page.
- Try it: `scripts/send-event.sh <post_id> <user_id>` (signed event), `scripts/mint-jwt.sh <user_id>`
  (dev token), `scripts/kill-switch.sh` (list / turn a switch off or on, `ops/kill-switches.md`).
  Dev secrets only.
- Monitor: `make run-monitor` (`go run ./cmd/monitor`; `MONITOR_SINK=log` for dev, runbook
  `ops/monitor.md`).
- Build: `make build`. Lint: `make lint`; workflows, Dockerfile and shell scripts: `make lint-ci`.
  Vulnerabilities: `make vulncheck`. Regenerate sqlc: `make sqlc`. CI runs lint, sqlc diff and
  lint-ci inside the nix shell (versions only from `flake.lock`).
- Test: `make test` — integration tests start `postgres:19-alpine` with testcontainers, so they
  need Docker; without Docker or with `-short` they skip. Unit only: `make test-short`.
  Coverage: `make cover`; CI runs `make cover-check` (`scripts/cover-check.sh`) and
  `scripts/smoke.sh` against the compose stack.
- All checks: `make check` = `vet` + `lint` + `sqlc-diff` + `tidy-check` + `test`.

### Endpoints and env
- `GET /healthz`; `POST /internal/v1/events` (HMAC, Python relay only, contract in
  `docs/events.md`); `GET /api/v1/buddy-points/wallet` (Bearer JWT, `type = access`, user = `sub`);
  `GET /internal/v1/kill-switches`, `PUT /internal/v1/kill-switches/{key}` (HMAC with
  `ADMIN_SECRET`, tripbuddy-backend admin only).
- Env: `DATABASE_URL` (runtime role `points_app`), `JWT_SECRET`, `EVENTS_SECRET`, `ADMIN_SECRET`
  (required; secrets ≥ 32 chars, distinct, no `change-me`); `MIGRATE_DATABASE_URL` (schema owner,
  `cmd/migrate`), `DB_MAX_CONNS`, `PORT`, `LOG_LEVEL`, `SHUTDOWN_TIMEOUT` (optional). Monitor env
  (`internal/config/monitor.go`): `ops/monitor.md`.

### Architecture
One package per area; each area owns its rules, its port and its Postgres adapter.
- `cmd/api` HTTP server, `cmd/migrate` migrations (`up|down|status|roles`), `cmd/monitor` alert
  loop, `cmd/reconcile` wallet vs ledger check. Wiring only: config, pools, adapters.
- `internal/config`: `api.go` (`Load`), `migrate.go` (`LoadMigrate`, `LoadReconcile`), `monitor.go`
  (`LoadMonitor` and its validation).
- `internal/api`: router and one file per feature (`events.go`, `wallet.go`, `admin_switches.go`).
  `internal/platform`: authn (JWT, HMAC), httpx (envelope), pgutil (pool limits, retryable
  errors; adapters and `cmd/*` only), telegram and telbiz (HTTP clients, configurable base URL).
- Areas (pure rules, no `net/http`, SQL or pgx): `internal/earn`; `internal/ledger` (posting,
  wallet, `Reconcile`); `internal/killswitch` (keys, validation, List/Set); `internal/monitor`
  (rules, alert lifecycle).
- Adapters, the only database code: `internal/ledger/pgrepo`, `internal/killswitch/pgrepo`,
  `internal/monitor/pgstore`. Each has its own sqlc package (`ledgerdb`, `killswitchdb`,
  `monitordb`) generated from `db/queries/{ledger,kill_switches,monitor}.sql`. Only `cmd/*`
  imports an adapter.
- The monitor reads the ledger only through the views `v_earn_entries`, `v_inbound_events`,
  `v_wallet_ledger_mismatch` (migration 00006) plus its own `monitor_*` tables; a test fails if
  `db/queries/monitor.sql` names anything else.
- `internal/arch_test.go` holds the table of forbidden import edges (`TestForbiddenEdges`): api ↛
  adapters, pgutil or monitor; earn ↛ ledger, killswitch, monitor; ledger ↛ killswitch, monitor;
  killswitch ↛ ledger, monitor; monitor ↛ ledger, killswitch; platform ↛ any area, api or config;
  config ↛ any area. Also: areas stay pure, only `cmd/*` wires adapters, `testpg` never reaches a
  binary. Add an edge to the table, not a comment.
- Kill switches: the ledger asks a narrow `Switches` port **before** the event transaction; an
  earn switched off is `paused` (post decided, never paid later). A switch applies to events
  received after its change commits; an event racing the change may still earn.
- `db/migrations`: goose. A committed migration is never edited; add a new one.

### Money rules (never break)
- The ledger (`point_entries`) is append-only; a database trigger rejects UPDATE and DELETE.
- A balance never goes below 0. Take-backs clamp at 0; the rest goes to `fraud_write_offs`.
- Every entry has a unique `rule_key`; a retry or duplicate event never pays twice.
- One database transaction per write: event row, wallet lock (`FOR UPDATE`), entry, wallet update.
- Points are integers. No floats for points or LAK.
- Times are stored UTC; the "day" for limits is the Lao date (Asia/Vientiane, UTC+7).

### Things agents get wrong
- Editing generated sqlc code (`internal/*/pgrepo/*db/`, `internal/monitor/pgstore/monitordb/`) by
  hand instead of the `db/queries/*.sql` file and `make sqlc` (a Claude Code hook blocks it).
- Editing a committed migration instead of adding a new one (a Claude Code hook blocks it, but only
  for migrations already committed to git).
- Using the UTC date for daily limits instead of the Lao date.
- Treating a unique-violation on `rule_key` as an error: it means "already applied", return the
  original result.

### Verifying your work
- `make check` must finish with no errors. Paste the output before reporting a task done.
- If a test fails, fix the code, not the test. During a fix task (`SDLC_TASK=fix`) a hook blocks
  edits to `*_test.go`.
- New earn or spend rule: a table test of the rule plus one integration test through the HTTP
  endpoint.

Hooks: `protect-paths.sh` (generated sqlc packages, committed migrations, tests during `SDLC_TASK=fix`),
`production-gate.sh` and `gofmt-on-edit.sh` run in **Claude Code only** (`.claude/settings.json`).
Other tools run none, so follow these rules by hand there.

### How work flows here (AI-native SDLC)
Every change leaves its artifacts in git, and each stage starts by reading the previous one:

| Stage | Artifact | Who approves |
|---|---|---|
| Plan | `intent/<id>-<slug>/intent.md` (`/intent`) | Product owner (merge of the intent PR) |
| Design | `intent/<id>-<slug>/spec.md` (`/spec`) | Product owner; tech lead for money or security changes |
| Build | `intent/<id>-<slug>/plan.md` (`/plan`, plan mode), then code + tests | Engineer; tech lead for money changes |
| Test | `make check` output in the PR; evals in `evals/` | CI |
| Deploy | PR reviewed against `REVIEW.md` | Code owner (branch protection) |
| Maintain | `ops/bands.yaml` breach → new `intent.md`; lessons in `docs/lessons.md` | Service owner triages |

When the code departs from `plan.md`, update `plan.md` in the same commit. When an agent makes the
same mistake twice, add it to "Things agents get wrong" above.

## AI agents
- Repo skills: `.claude/skills/` (ledger money rules, writing an intent). Subagents: `.claude/agents/` (verifier, ledger-auditor, code-simplifier). Commands: `.claude/commands/` (`/intent`, `/spec`, `/plan`).
