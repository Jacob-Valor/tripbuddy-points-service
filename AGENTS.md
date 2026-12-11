# AGENTS.md — tripbuddy-points-service

Rules for every contributor to this repo: people and AI coding tools (Claude Code, Pi, Copilot,
Cursor…). `CLAUDE.md` points here. TripBuddy is a social tourism app for Laos, built by the
Paper Plane team in the `paperplanehq` GitHub org. This repo is the **Buddy Point** service: the
points ledger, earn rules, vouchers, approvals, creator cash and payouts, the vendor payable and
money reports (product spec: current draft named in [docs/spec-source.md](docs/spec-source.md)).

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
**not done** in the PR body instead of leaving it silent. The body also names its plan with a line
`Intent: intent/NNNN-slug` or `Plan: n/a — <reason>` (e.g. a dependency bump). CI job `plan-sync`
(`scripts/plan-sync.sh`) checks it when the PR changes code under `internal/`, `cmd/` or `db/`
(generated sqlc packages and `*_test.go` excluded): each linked folder's `plan.md` must be in the
diff (record what the code does, including where it departed from the plan); `Plan: n/a` passes;
with neither line, only a changed `intent/*/plan.md` passes. The AI review (`ai-review.yml`) reads
the linked folder's `spec.md` and `plan.md` and reports "no intent linked" when there is none.

**Ready for review means** (the paperplanehq org check `standard / PR body is complete` enforces the
body in org repos; no workflow in this repo defines it and it does not run on its PRs, so check the
body yourself):
- a **draft PR the day the branch is created**: the board shows the work; nobody reads branches;
- body filled: what changed · how verified (commands run) · risk and what is not done ·
  `AI-assisted: yes/no`;
- under ~400 changed lines (lockfiles and generated code excluded) or the reason stated; one concern
  per PR;
- stacks at most two deep, bottom one ready; merges go bottom-up, rebase after each;
- the reviewer answers within one working day; the author answers comments the same day.

## Rules for AI coding agents

- Work only on a feature/fix branch. Never commit to, push to, merge into or promote `develop`,
  `uat` or `main`, and never approve or merge a pull request — a human does that. Enforced in
  Claude Code by `production-gate.sh` and `permissions.deny` (`.claude/settings.json`), and for
  every tool by `.githooks/pre-push` once you have run `make hooks` (see "Hooks and permissions").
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

Go 1.27.5 (`go.mod` pins the patch level: `setup-go` reads it, and a bare `1.27` took the runner's
cached older patch), chi v5, pgx v5 + sqlc, goose migrations, golang-jwt (HS256 tokens issued by
`tripbuddy-backend`, EdDSA tokens from identity's JWKS), Postgres. Python sends events through an
outbox (`docs/events.md`).

### Commands
- Dev shell: `direnv allow` (or `nix develop`) — pins go, sqlc, goose, golangci-lint, actionlint,
  hadolint, shellcheck, kustomize, kubeconform, postgres, python3, openssl, curl, jq, Node and bun
  (`web/`) (`flake.lock`, nixpkgs-unstable, weekly update PR; `nix/shell.nix`, which overrides go
  to the 1.27.5 source until the locked nixpkgs has it; drop the override then).
  `GOTOOLCHAIN=local`: never let Go fetch another toolchain. `make vulncheck` runs a
  pinned govulncheck via `go run`. After editing nix files: `nix fmt`, then `nix flake check`.
- Run locally: `make up` (compose stack in `docker/`, needs `docker/.env`), `make smoke`, `make down`.
  From source: `make migrate`, `go run ./cmd/migrate roles`, then `make run` (README quick start).
  Wallet vs ledger check: `go run ./cmd/reconcile` from source, `/reconcile` in the image (no
  arguments, `DATABASE_URL`; schedule and runbook: `ops/reconcile.md`). Read-only; exit 1 = money
  bug, page. Inbound payload retention and expired request nonces: `go run ./cmd/retention`,
  `/retention` in the image (no arguments; runbook `ops/retention.md`). Month close: `go run
  ./cmd/close`, `/close` in the image (`CLOSE_MONTH`, `CLOSE_VERIFY=true` only verifies; runbook
  `ops/close.md`). Points expiry: `go run ./cmd/expire`, `/expire` in the image (dry run unless
  `EXPIRY_APPLY=true`; runbook `ops/expiry.md`). The same pattern (`go run ./cmd/<name>`,
  `/<name>` in the image) for the creator cash month close `creatorclose` (`ops/creator-close.md`),
  the account deletion forfeit `deletion` (dry run unless `DELETION_APPLY=true`;
  `ops/deletion.md`), voucher expiry `expire-vouchers` (`ops/voucher-expiry.md`), the vendor
  payable catch-up `payables` (`ops/vendor-payable.md`), the Founding Creator guarantee lines
  `guarantee` (`ops/guarantee.md`) and the one-off migrated creator cash return
  `return-migrated-cash` (dry run unless `RETURN_APPLY=true`; `ops/migrated-cash.md`). Funder shadow
  in UAT and its 14-night proof: `ops/funder-shadow.md`. Creator payout: `ops/payout.md`.
- Try it: `scripts/send-event.sh <post_id> <user_id>` (signed event), `scripts/mint-jwt.sh <user_id>`
  (dev token), `scripts/kill-switch.sh` (list / turn a switch off or on, `ops/kill-switches.md`),
  `scripts/feed.sh [after] [limit]` (one feed page), `scripts/sign.sh <METHOD> <path?query> [body]`
  (any signed internal call, `SIGN_SECRET`). Dev secrets only.
- Monitor: `make run-monitor` (`go run ./cmd/monitor`; `MONITOR_SINK=log` for dev, runbook
  `ops/monitor.md`).
- Build: `make build`. Lint: `make lint`; workflows, Dockerfile, shell scripts and the `k8s/`
  manifests (`make k8s-check`): `make lint-ci`.
  Vulnerabilities: `make vulncheck`. Regenerate sqlc: `make sqlc`. Contracts (`contracts/README.md`):
  after changing `contracts/http/`, `make openapi` regenerates `docs/openapi.json`. CI runs lint,
  sqlc diff, OpenAPI diff and lint-ci inside the nix shell (versions only from `flake.lock`).
- Test: `make test` — integration tests start `postgres:19-alpine` with testcontainers, so they
  need Docker; without Docker or with `-short` they skip. Unit only: `make test-short`.
  Coverage: `make cover`; CI runs `make cover-check` (`scripts/cover-check.sh`) and
  `scripts/smoke.sh` against the compose stack.
- All checks: `make check` = `vet` + `lint` + `sqlc-diff` + `openapi-diff` + `tidy-check` + `test`.
- Once per clone: `make hooks` (`git config core.hooksPath .githooks`; turns on the pre-push guard).
- Agent tooling: `make eval-harness` (proves `evals/run.sh` grades correctly, with stand-in agents;
  also part of `make lint-ci`), `make plan-sync` (the CI plan check against `BASE`, default
  `develop`; set `PR_BODY` to test a PR body).

### Endpoints and env
- `GET /healthz`; `POST /internal/v1/events` (HMAC with `EVENTS_SECRET`: the backend's Python relay,
  and identity for its own events; every type, e.g. `post.deleted` (take-back, intent 0032),
  `campaign.activity_completed` (intent 0037) and the `user.*` and `creator.*` events, is in
  `docs/events.md` §6 and `contracts/events/`). App routes (Bearer JWT, `type = access`, user =
  `sub`): `GET /api/v1/buddy-points/{wallet,history,streak}` (streak: intent 0051),
  `GET|POST /api/v1/buddy-points/vouchers`, `POST /api/v1/buddy-points/vouchers/{voucherID}/cancel`
  and `POST /api/v1/buddy-points/vouchers/redeem` (intent 0034), `GET
  /api/v1/creator-cash/months/{month}` (the creator's own month in LAK, intent 0042).
  `GET /internal/v1/kill-switches`, `PUT /internal/v1/kill-switches/{key}` (HMAC with
  `ADMIN_SECRET`, tripbuddy-backend admin only); `GET /internal/v1/feed` (HMAC with `EVENTS_SECRET`,
  backend pull feed, `docs/events.md` §8); `GET /internal/v1/streak-reminders` (HMAC with
  `EVENTS_SECRET`, who is due the 8 PM streak push, §8b); `POST /internal/v1/alerts` (HMAC with
  `ADMIN_SECRET`, intent 0024: tripbuddy-backend reports an alert such as `dead_letter`; points sets
  severity and playbook, `cmd/monitor` delivers it; `docs/events.md` §9).
- Internal-call HMAC (intent 0015; same recipe as payments and identity): `X-Timestamp` (±300 s),
  `X-Nonce` (single use per secret, `request_nonces`), `X-Signature: sha256=` hex HMAC-SHA256 of
  `METHOD\nPATH?QUERY\nTS\nNONCE\nhex(SHA256(body))` (`docs/events.md` §3, test vector there).
- Env (`cmd/api`): `DATABASE_URL` (runtime role `points_app`), `EVENTS_SECRET`, `ADMIN_SECRET`, and
  `JWT_SECRET` until `JWKS_URL` is set (then EdDSA only, HS256 refused; T4; with `JWT_ISSUER`
  required and `JWKS_STALE_IF_ERROR`, default 24h, ID6) (secrets ≥ 32 chars, distinct, no
  `change-me`); `CREATOR_LAUNCH_DAY` (required, `YYYY-MM-DD`, the Phase 0b launch Lao date, intent
  0041; `cmd/admin` needs it too); `EARN_AGE_UNKNOWN` (`allow` [default] or `refuse`, intent 0052,
  `ops/age-check.md`); the creator cash rates and cap `CREATOR_REEL_RATE_LAK_PER_1000` (5000),
  `CREATOR_REEL_FLOOR_LAK_PER_1000` (3000), `CREATOR_PHOTO_RATE_LAK` (1.25),
  `CREATOR_PHOTO_FLOOR_LAK` (0.75), `CREATOR_MONTHLY_CAP_LAK` (2000000) (intent 0042; also
  `cmd/admin` and `cmd/creatorclose`, checked with `creatorcash.NewRates`); `CREATOR_BAN_HOLD_DAYS`
  (90, 1..365: when a banned creator's payout hold is due for review, intent 0043);
  `MIGRATE_DATABASE_URL` (schema owner, `cmd/migrate`), `DB_MAX_CONNS`, `PORT`, `LOG_LEVEL`,
  `SHUTDOWN_TIMEOUT` (optional). Monitor env (`internal/platform/config/monitor.go`):
  `ops/monitor.md`; it also reads `ADJUST_APPROVAL_THRESHOLD` (same default and check as the staff
  API) for `unapproved_admin_change` (intent 0023).
- Staff API (`cmd/admin`, port 8081, `internal/server/staff`, intent 0007): `/api/v1/admin/{me,
  adjustments[/{id}[/approve|/reject]], creator-disputes[/{id}[/answered|/no-change]],
  issues[/{id}[/approve|/reject]], accounts[/{id}], campaigns[/{id}[/end]], kill-switches[/{key}],
  wallets/{user_id}, users/{user_id}/status, vouchers[/{id}|/by-code/{code}], rewards,
  vendors/{id}/staff, voucher-refunds[/{id}[/approve|/reject]], alerts, reports[/farming],
  reports/{YYYY-MM}.csv, sponsors/{id}/statement, creators[/{user_id}], reviews[/{id}[/approve|
  /reject]], test-group, vendors[/{id}/statement[.csv]], vendor-payments[/{id}[/approve|/reject]],
  vendor-disputes[/{id}/close], creator-cash/{closes[/{month}],creators/{user_id},holds},
  guarantee/{creators,{month}[/lines/{user_id}/{approve,exclude}]},
  payouts[/candidates|/{id}[/approve|/reject|/export.csv|/lines/{user_id}/{paid,failed}]],
  payouts/holds[/{id}/release]}`; `creators` carries each creator's Founding window, which the
  dashboard's Founding Creators page lists (intent 0044). The four `guarantee` routes are the
  Founding Creator guarantee review (intent 0044, `ops/guarantee.md`): the two reads need `bp.read`,
  approve and exclude need `bp.approve` and step-up (one approver, never on their own line; the
  payout batch is the second gate). Intent 0022: a request still pending 72 h after it was made
  expires (`decided_by = system`; approve/reject → 409 `ADJUSTMENT_EXPIRED`); reject by its own
  requester is a withdrawal (status `withdrawn`, T23 option (a)).
  EdDSA staff token only (`iss` = `JWT_ISSUER`, `kid` `YYYY-MM-<n>`, 30 s leeway, `sid` required;
  `aud` has `points-dashboard`, permissions in `bp`: `bp.read`, `bp.adjust`,
  `bp.approve`, `bp.kill_switch`, `bp.report`, `bp.payout` (every `payouts` route; approve, reject
  and a confirmed transfer record also need `bp.approve`, intent 0043, `ops/payout.md`)); actor =
  `sub`. Staff MFA (intent 0016): with `STAFF_REQUIRE_TOTP` (false) every call needs `totp` in `amr`
  (403 `MFA_REQUIRED`);
  approve, reject, the payout export, a confirmed payout transfer record, a guarantee approve or
  exclude, starting the test group and turning a kill switch on need `auth_time` within
  `STEP_UP_MAX_AGE` (5m) (403 `STEP_UP_REQUIRED`); turning one off never does. Per staff user
  (`sub`, per pod, intent 0021), checked after the token and before permissions and step-up: writes
  `STAFF_WRITES_PER_MINUTE` [10] with burst `STAFF_WRITE_BURST` [5], reads
  `STAFF_READS_PER_MINUTE` [120]; over it → 429
  `RATE_LIMIT_EXCEEDED` + `Retry-After`. Env: `ADMIN_DATABASE_URL` (role `points_admin`),
  `JWKS_URL`, `JWT_ISSUER`, `CREATOR_LAUNCH_DAY`, `IDENTITY_URL` and `IDENTITY_SECRET` (identity's
  signed payout-account lookup, `internal/clients/identity`) (all required), `JWKS_STALE_IF_ERROR`
  (24h), `STAFF_REQUIRE_TOTP`, `STEP_UP_MAX_AGE`, `ADJUST_APPROVAL_THRESHOLD` (1000), the three
  `STAFF_*` limits, the `CREATOR_*` rates and cap, `DELETION_GRACE_DAYS` (30, set to `cmd/deletion`'s
  value: it only shows the forfeit due date), `PAYOUT_MINIMUM_LAK` (100000),
  `PAYOUT_DELETION_MINIMUM_LAK` (20000, not above the minimum), `PAYOUT_CARRY_MONTHS` (6, 1..24),
  `PAYOUT_BUILD_DAY` (21, 1..28), `PORT`, `DB_MAX_CONNS`, `LOG_LEVEL`, `SHUTDOWN_TIMEOUT`. Locally:
  `make run-admin`; compose serves a dev JWKS from `docker/.test-keys/` (`scripts/test-keys.sh`,
  run by `make up`).
- Points dashboard (`cmd/dashboard`, runbook `ops/dashboard.md`): `BACKEND_URL` (required, staff
  sign-in at tripbuddy-backend), `IDENTITY_URL` (required, where the four identity staff session
  calls are forwarded), `ENVIRONMENT` (`dev`, `uat` or `prod`), `RUNBOOK_URL`,
  `IDENTITY_INVITE_URL` (optional, identity's Founding Creator invite page, intent 0044), `PORT`
  (8082); all but `IDENTITY_URL` and `PORT` reach the browser as `/config.json`. No database, no secret.
- Monthly report (`cmd/report`, intent 0008, runbook `ops/report.md`): `REPORT_DATABASE_URL` (role
  `points_report`), `REPORT_MONTH=YYYY-MM` (default: previous Lao month; unfinished months refused).
- Inbound payload retention (`cmd/retention`, intents 0014 and 0015, runbook `ops/retention.md`):
  `DATABASE_URL` (role `points_app`), `INBOUND_PAYLOAD_RETENTION` (Go duration, default `2160h` =
  90 days, > 0); also deletes expired `request_nonces`.
- Month close (`cmd/close`, intent 0031, runbook `ops/close.md`): `REPORT_DATABASE_URL` (role
  `points_report`), `CLOSE_MONTH=YYYY-MM`, `CLOSE_VERIFY` (true: verify only, exit 1 when not closed);
  a closed month is verified, never rewritten.
- Points expiry (`cmd/expire`, intent 0035, runbook `ops/expiry.md`): `DATABASE_URL` (role
  `points_app`), `EXPIRY_APPLY` (false: dry run), `EXPIRY_MAX_USERS` (5000 per run, > 0),
  `EXPIRY_INACTIVE_MONTHS` (12, 1..120).
- Creator cash month close (`cmd/creatorclose`, intent 0042, runbook `ops/creator-close.md`):
  `DATABASE_URL` (role `points_app`), `CREATOR_CLOSE_MONTH=YYYY-MM` (default: previous Lao month;
  refused before 02:00 Lao on the 15th of the next month), `CREATOR_MONTHLY_BUDGET_LAK` (required,
  whole LAK > 0), the `CREATOR_*` rates and cap; a month already closed writes nothing.
- Founding Creator guarantee lines (`cmd/guarantee`, intent 0044, runbook `ops/guarantee.md`):
  `DATABASE_URL` (role `points_app`), `CREATOR_LAUNCH_DAY` (required), `GUARANTEE_MONTH=YYYY-MM`
  (default: previous Lao month). One `guarantee_lines` row per creator for whom the month is a
  guarantee month; no money: a `pending` line pays only when staff approve it. Exit 1 until
  `cmd/creatorclose` has closed the month; a re-run writes only the missing lines. CronJob
  `points-guarantee` (hourly 03:00-06:00 Lao on the 15th) is UAT only and `suspend: true` with
  `points-creator-close`.
- Account deletion forfeit (`cmd/deletion`, intent 0053, runbook `ops/deletion.md`): `DATABASE_URL`
  (role `points_app`), `DELETION_APPLY` (false: dry run), `DELETION_GRACE_DAYS` (30, 1..365),
  `DELETION_MAX_USERS` (5000 per run, > 0).
- Voucher expiry (`cmd/expire-vouchers`, intent 0034, runbook `ops/voucher-expiry.md`):
  `DATABASE_URL` (role `points_app`), `VOUCHER_EXPIRY_MAX` (5000 per run, > 0); no dry run, it only
  gives points back.
- Vendor payable catch-up (`cmd/payables`, intent 0026, runbook `ops/vendor-payable.md`):
  `DATABASE_URL` (role `points_app`), `PAYABLES_BATCH` (1000 owed lines per transaction,
  1..10000); safe to run twice or concurrently.
- Migrated creator cash return (`cmd/return-migrated-cash`, intent 0046, one-off run by hand, runbook
  `ops/migrated-cash.md`): `DATABASE_URL` (role `points_app`), `CREATOR_LAUNCH_DAY` (required),
  `RETURN_APPLY` (false: dry run; true is refused before `CREATOR_LAUNCH_DAY` + 6 months + 7 days).
  Users not payout-ready before the deadline get their migrated creator cash back as points, one
  transaction and one append-only `migrated_cash_returns` row per user; every run checks the
  records and exits 1 on a difference.

### Architecture
Module first, then layer (Paper Plane `architecture.md`; folder map and departures in
[ARCHITECTURE.md](ARCHITECTURE.md), intent 0020). Each module owns its rules, its routes and its
Postgres adapter.
- `cmd/api` HTTP server, `cmd/admin` staff API, `cmd/report` monthly report job, `cmd/migrate`
  migrations (`up|down|status|roles`), `cmd/monitor` alert loop, `cmd/reconcile` wallet vs ledger
  check, `cmd/retention` inbound payload retention, `cmd/close` month close, `cmd/expire` points
  expiry, `cmd/expire-vouchers` voucher expiry, `cmd/deletion` account deletion forfeit,
  `cmd/payables` vendor payable catch-up, `cmd/creatorclose` creator cash month close,
  `cmd/guarantee` Founding Creator guarantee lines, `cmd/import-wallets` one-off old wallet
  migration (`ops/wallet-migration.md`), `cmd/return-migrated-cash` one-off migrated creator cash
  return (`ops/migrated-cash.md`),
  `cmd/dashboard` points dashboard static server
  (`internal/dashboard`; the app is `web/`, embedded from `web/dist` by `web/embed.go`; only
  `cmd/dashboard` may import `web`). Wiring only:
  config, pools, adapters. Image targets: `docker build --target dashboard .` and `docker build .`
  (api; every other binary, each at `/<name>`).
- Modules (`internal/<module>`): the package itself is the service, pure rules (no `net/http`, SQL or
  pgx); `handler/` its HTTP routes; `pgrepo/` its repository with its sqlc package.
  `earn` (rules only); `ledger` (posting, wallet, history, `Reconcile`, `Feed`, `ApplyAdjustment`,
  funder accounts and entry moves, end slices, month close and earn trail, expiry, post take-back,
  vouchers and their expiry, streak, review rows (`DecideReview`), account deletion forfeit, test
  group, user status, wallet import and its migrated creator cash returned to points (`Returner`,
  the `creators` row lock through its `CreatorLock` port, wired in `cmd/return-migrated-cash`);
  routes: events, feed, streak reminders, wallet, history,
  vouchers, streak, staff wallet, user status, test group, vouchers, rewards, vendor staff);
  `killswitch` (keys, validation, List/Set; routes: signed internal and staff); `monitor` (rules,
  alert lifecycle, message texts; `notify` delivers through the clients; routes: staff alerts,
  signed internal alerts); `adjust` (staff adjustments, creator cash corrections, creator disputes
  and voucher refusal refunds, second approver; routes: staff); `audit` (audit entry and its
  checks); `report` (Spec D.9 report, sponsor statement, weekly farming report; routes: staff list,
  CSV, statement, farming); `issue` (issue log with second approver, budgets, campaigns; routes:
  staff issues, accounts, campaigns); `creator` (creator eligibility from identity's
  `creator.eligibility_changed`, the launch-day deadline; imports no module; routes: staff
  creators); `creatorcash` (creator pay in LAK from qualified views, rates, month close math, the
  Founding Creator guarantee lines and their review; routes: the creator's own month, staff creator
  cash, staff guarantee); `payout` (creator payout batches with a
  second approver, holds; identity's payout accounts through a port; routes: staff payouts);
  `payable` (vendor payable in LAK: owed lines, statements, payments with a second person,
  disputes; never points; routes: staff vendors, vendor payments and disputes); `review` (staff
  review queue, intent 0050; the ledger owns the rows and their points; routes: staff reviews).
- `internal/server/public` (cmd/api) and `internal/server/staff` (cmd/admin) only mount the modules'
  handlers behind their guards; `staff` also serves `/me` (policy of several modules) and the
  per-user rate limit. Add an internal route to the `signed` table in `public/router.go`, never with
  `r.Get`/`r.Post` (`TestInternalRoutesRequireSignature` walks the router).
- `internal/auth`: the one place for token code. HS256 and JWKS EdDSA tokens, HMAC with nonces
  (`pgnonces` + `noncedb` is the nonce store; `authtest` signs for tests), and the guards:
  `RequireUser` (app token, `UserID`), `RequireSigned` (verifies with the route's secret, caps the
  body, records the nonce, hands the verified body to the handler as `SignedBody`) and
  `StaffGuard` (`Require`, `Need`, `StepUp`, `FreshAuth`; actor `auth.Staff(ctx).Subject`).
- `internal/clients`: `telegram`, `telbiz`, `github`, `identity` (HTTP clients; base URLs are
  config's env defaults, identity's is `IDENTITY_URL`).
- `internal/platform`: `config` (`api.go` `Load` and `LaunchDay`, `admin.go` `LoadAdmin`,
  `report.go` `LoadReport`, `dashboard.go` `LoadDashboard`, `close.go` `LoadClose`,
  `creator_close.go` `LoadCreatorClose` and the creator rates, `guarantee.go` `LoadGuarantee`;
  `migrate.go` `LoadMigrate`, `LoadReconcile`, `LoadRetention`, `LoadExpiry`, `LoadVoucherExpiry`,
  `LoadDeletion`, `LoadPayables`, `LoadImportWallets`, `LoadReturnMigratedCash`;
  `monitor.go` `LoadMonitor` and its validation), `apperr` (a Kind: Invalid 422, NotFound 404,
  Forbidden 403, Conflict 409, Busy 503), `httpx` (envelope, request log, panic recovery, `Fail`
  answers every business error for both APIs, `TooManyRequests`, `Healthz`, request helpers
  `FieldErr`, `QueryInt`, `Decode`), `ratelimit` (in-memory token bucket per key, idle keys
  dropped), `pgutil` (named pool profiles `API`/`Report`/`Monitor`/`Reconcile`/`Retention`/`Expire`/
  `ExpireVouchers`/`Deletion`/`Payables`/`ImportWallets`/`ReturnMigratedCash`/`CreatorClose`/
  `Guarantee`; adapters turn a
  retryable database error into Busy with `pgutil.Busy`; adapters and `cmd/*` only), `serve` (HTTP
  server timeouts, listen and graceful shutdown), `contract`, `testpg` (tests only).
- Adapters, the only database code: `internal/ledger/pgrepo`, `internal/killswitch/pgrepo`,
  `internal/monitor/pgrepo`, `internal/adjust/pgrepo`, `internal/audit/pgrepo`,
  `internal/report/pgrepo`, `internal/issue/pgrepo`, `internal/creator/pgrepo`,
  `internal/creatorcash/pgrepo`, `internal/payable/pgrepo`, `internal/payout/pgrepo`,
  `internal/review/pgrepo`, `internal/auth/pgnonces`. Each but `review/pgrepo` has its own sqlc
  package (`ledgerdb`, `killswitchdb`, `monitordb`, `adjustdb`, `auditdb`, `reportdb`, `issuedb`,
  `creatordb`, `creatorcashdb`, `payabledb`, `payoutdb`, `noncedb`) generated from
  `db/queries/{ledger,kill_switches,monitor,adjust,audit,report,issue,creator,creator_cash,payable,payout,nonces}.sql`.
  Only `cmd/*` and other adapters
  import an adapter: `adjust/pgrepo` owns the staff transaction and writes requests, audit rows and
  the ledger entry in it (`ledger/pgrepo.WithTx` + `ledger.Service.ApplyAdjustment`);
  `review/pgrepo` does the same with `ledger.Service.DecideReview`; `payout/pgrepo` locks creators
  rows through `creator/pgrepo`, and `cmd/return-migrated-cash` hands `ledger/pgrepo` the same lock
  (`WithCreatorLock`).
- The monitor reads the ledger only through the views `v_earn_entries`, `v_inbound_events`,
  `v_wallet_ledger_mismatch` (migration 00006), `v_admin_entries` (00018), `v_review_queue` (00053),
  `v_voucher_issues` and `v_voucher_redemptions` (00060), `v_payout_batch_mismatch` (00066) plus its
  own `monitor_*` tables; `TestQueriesUseViewsOnly` fails if `db/queries/monitor.sql` names anything
  else.
- `internal/arch_test.go` holds the table of forbidden import edges (`TestForbiddenEdges`): modules
  are siblings and reach one another only through the edges the code needs (adjust → audit,
  creator, creatorcash, earn, ledger; creatorcash → audit, creator, earn; issue → audit, ledger;
  killswitch → audit, earn; ledger → earn; monitor → earn; payable → audit, earn; payout → audit,
  creator; report → earn; review → audit, ledger); no module imports
  `internal/server`; `platform`, `auth` and `clients` import no module (one listed departure:
  `platform/config` checks values with `monitor.Default`, `auth.KeySetMaxAge` and two client
  validators); public ↛ staff and back. Also: modules stay pure, only `cmd/*` and adapters wire
  adapters (so a handler never reaches pgx), `testpg` never reaches a binary. Add an edge to the
  table, not a comment.
- Kill switches: the ledger asks a narrow `Switches` port **before** the event transaction; an
  earn switched off is `paused` (post decided, never paid later). A switch applies to events
  received after its change commits; an event racing the change may still earn.
  `ledger.funder_shadow` (migration 00021) is seeded **off** and inverted: on writes funder accounts,
  entry moves, budget draws and end slices, and `cmd/reconcile` checks the funder accounts and moves
  only while it is on (budget, sponsor and end accounts, the vendor payable and creator cash are
  checked either way); off writes none of
  them (`ops/kill-switches.md`).
- `db/migrations`: goose. A committed migration is never edited; add a new one.

### Money rules (never break)
- The ledger (`point_entries`) is append-only; a database trigger rejects UPDATE and DELETE.
- A balance never goes below 0. Take-backs clamp at 0; the rest goes to `fraud_write_offs`.
- Every entry has a unique `rule_key`; a retry or duplicate event never pays twice.
- One database transaction per write: event row, wallet lock (`FOR UPDATE`), entry, wallet update.
- Points are integers. No floats for points or LAK.
- Times are stored UTC; the "day" for limits is the Lao date (Asia/Vientiane, UTC+7).

### Things agents get wrong
- Editing generated sqlc code (`internal/*/pgrepo/*db/`, `internal/monitor/pgrepo/monitordb/`) by
  hand instead of the `db/queries/*.sql` file and `make sqlc` (a Claude Code hook blocks it).
- Editing a committed migration instead of adding a new one (a Claude Code hook blocks it, but only
  for migrations already committed to git).
- Using the UTC date for daily limits instead of the Lao date.
- Treating a unique-violation on `rule_key` as an error: it means "already applied", return the
  original result.
- Running Go or `make` checks outside the dev shell. The host Go is older than `go.mod`'s
  `go 1.27.5`, and with `GOTOOLCHAIN=local` it refuses (`go: go.mod requires go >= 1.27.5 (running
  go 1.27.3; GOTOOLCHAIN=local)`) instead of fetching a toolchain. Run them as `nix develop
  --command make …` (or inside `direnv`). Agents did this twice while preparing #119.

### Verifying your work
- `make check` must finish with no errors. Paste the output before reporting a task done.
- If a test fails, fix the code, not the test. During a fix task (`SDLC_TASK=fix`) a hook blocks
  edits to `*_test.go`.
- New earn or spend rule: a table test of the rule plus one integration test through the HTTP
  endpoint.

### Hooks and permissions
Claude Code only (`.claude/settings.json`); other tools run none of these, so follow the rules by
hand there:
- `protect-paths.sh` (before Edit/Write; the path is resolved first, so `..` does not get around
  it) blocks generated sqlc packages, migrations already committed to git, `*_test.go` during a
  fix task (`SDLC_TASK=fix`), and the agent configuration — `.claude/**`, `evals/cases/**`,
  `.githooks/**`, `REVIEW.md`, `AGENTS.md`, `CLAUDE.md` — unless `SDLC_TASK=config` is set (use it
  only for a task whose purpose is changing that configuration, and say so in the PR).
- `production-gate.sh` (before Bash) blocks production deploys and migrations (`prod`/`production`
  with deploy, migrate, goose, psql, kubectl, helm, rollout or docker push), `git tag prod-*`/`uat-*`,
  pushing tags, pushes to `main`/`uat`/`develop` (also `HEAD:main` or a bare push from one of them),
  force pushes, `gh pr merge`, `gh pr review --approve`, `gh release create` and `gh workflow run`
  for production — unless the release manager sets `RELEASE_APPROVAL=<name and ticket>` for the
  session.
- `gofmt-on-edit.sh` (after Edit/Write) formats Go files.
- `stop-check.sh` (Stop): when Go, SQL or `go.mod` files differ from HEAD (untracked included),
  runs `make vet lint test-short` (no Docker) and makes the session keep working until it passes.
  `STOP_CHECK=off` skips it. It is not `make check`: run that yourself before reporting done.
- `permissions` in `.claude/settings.json` deny reading `.env`, `.env.*` and `docker/.env` and
  running `git push`, `gh pr merge`, `gh pr review`, `psql` and `kubectl`; allow `make`, `go
  test/build/vet` and `git diff/status/log` without a prompt; bypass-permissions mode is disabled.

For every tool and person: `.githooks/pre-push` refuses pushes to `develop`/`uat`/`main`, and
`prod-*`/`uat-*` tags unless `RELEASE_APPROVAL` is set, once `make hooks` has run in the clone.
Organisation-wide, IT can install the managed settings template (`docs/managed-settings.json`,
explained in [docs/managed-settings.md](docs/managed-settings.md)); a developer cannot override
managed settings. GitHub branch protection stays the final gate.

### How work flows here (ADLC: agentic development lifecycle)
Every change leaves its artifacts in git, and each stage starts by reading the previous one. AI agents
do the work at each stage; people approve at the gates in the last column:

| Stage | Artifact | Who approves |
|---|---|---|
| Plan | `intent/<id>-<slug>/intent.md` (`/intent`) | Product owner (merge of the intent PR) |
| Design | `intent/<id>-<slug>/spec.md` (`/spec`) | Product owner; tech lead for money or security changes |
| Build | `intent/<id>-<slug>/plan.md` (`/plan`, plan mode), then code + tests | Engineer; tech lead for money changes |
| Test | `make check` in CI (`ci.yml`); agent evals in `evals/` (`agent-evals.yml`: config changes and nightly, 3 trials per case) | CI |
| Deploy | PR body links its intent; `plan-sync` checks it; AI review against `REVIEW.md` (`ai-review.yml`, advisory, never approves) | Code owner (branch protection) |
| Maintain | `cmd/monitor` opens an alert → `band-breach.yml` drafts an `intent.md` PR (`Origin: monitor`); weekly `security-scan.yml`; lessons in `docs/lessons.md` | Service owner triages |

Stage triggers: the product owner merging an `intent.md` into `develop` starts `spec-on-intent.yml`,
which opens a draft PR with its `spec.md`. Plan mode and the code stay with the engineer. When the
code departs from `plan.md`, update `plan.md` in the same PR (`plan-sync` fails otherwise). When an
agent makes the same mistake twice, add it to "Things agents get wrong" above.

## AI agents
- Repo skills: `.claude/skills/` (ledger money rules, writing an intent). Subagents: `.claude/agents/` (verifier, ledger-auditor, code-simplifier). Commands: `.claude/commands/` (`/intent`, `/spec`, `/plan`).
- Workflows that run Claude (each skips with a notice when `ANTHROPIC_API_KEY` is absent):
  `agent-evals.yml` (evals), `ai-review.yml` (PR review against `REVIEW.md`), `spec-on-intent.yml`
  (spec PR for a merged intent), `band-breach.yml` (intent PR for a monitor alert),
  `security-scan.yml` (weekly money/auth review plus govulncheck). None can approve or merge.
