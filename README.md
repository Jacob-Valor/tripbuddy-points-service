# tripbuddy-points-service

The **Buddy Point** service for TripBuddy: an append-only points ledger with a wallet cache, the
earn rules, and the wallet API. It earns points from events sent by `tripbuddy-backend` (Python) and
serves the app's wallet screen. Product spec: current draft named in
[docs/spec-source.md](docs/spec-source.md).

Live today: `post.created` → post points; `GET /api/v1/buddy-points/wallet` (intent 0001).
`user.banned` / `user.unbanned` → a banned user's posts earn nothing (outcome `user_banned`, per-user
version guard T37, intent 0017). `user.earning_changed` → staff accounts and active vendor or sponsor
members earn nothing (outcome `not_eligible`, intent 0018). Account lifecycle (intents 0052-0054):
`user.age_changed` → under-13s earn nothing (`under_age`; 18+ for sponsor games; `age_unknown` while
`EARN_AGE_UNKNOWN=refuse`, default `allow` until the switch-over in
[ops/age-check.md](ops/age-check.md)); `user.deletion_requested` / `user.deletion_cancelled` → no earning during
the [30-day] grace (`deletion_pending`), then `cmd/deletion` forfeits the balance
([ops/deletion.md](ops/deletion.md)); the no-points test group (`test_group`,
[ops/test-group.md](ops/test-group.md)). Kill switches for earning (admin API,
[ops/kill-switches.md](ops/kill-switches.md)) and the transaction monitor `cmd/monitor` with
Telegram/SMS alerts ([ops/monitor.md](ops/monitor.md)) (intent 0002).
Built on `feature/points-v4` (intents 0004–0012): the backend pull feed (`docs/events.md` §8),
EdDSA/JWKS tokens, staff adjustments with a second approver and an audit log, the staff API
(`cmd/admin`), the monthly report job (`cmd/report`, [ops/report.md](ops/report.md)), phone/device
ids on entries, [contracts/](contracts/), and the staff dashboard (`web/` served by `cmd/dashboard`,
[ops/dashboard.md](ops/dashboard.md)). Deployment files: [k8s/](k8s/README.md).

Rules for contributors and AI agents: [AGENTS.md](AGENTS.md). Event contract:
[docs/events.md](docs/events.md). Changes start in [intent/](intent/).

## Architecture

```mermaid
flowchart LR
    app[TripBuddy app] -->|JWT| caddy[Caddy]
    subgraph backend[tripbuddy-backend · Python]
        api[API] -->|same transaction| outbox[(points_outbox)]
        relay[relay job] -->|reads| outbox
    end
    app --> api
    relay -->|POST /internal/v1/events · HMAC| caddy
    caddy --> svc[points-service · Go]
    svc --> pg[(Postgres: point_entries, wallets, post_decisions, inbound_events, user_status, earn_eligibility, fraud_write_offs)]
```

Inside the service, module first (folder map: [ARCHITECTURE.md](ARCHITECTURE.md)): a route in
`internal/ledger/handler` (mounted by `internal/server/public` behind a guard from `internal/auth`)
→ `internal/ledger` (money rules, one transaction per write) → `internal/ledger/pgrepo` (sqlc package
`ledgerdb`) → Postgres. `internal/earn` holds the pure earn rules; `internal/killswitch` the switches
(adapter `pgrepo/killswitchdb`); `internal/monitor` the alert rules (adapter `pgrepo/monitordb`,
reading the ledger only through `v_*` views).

## Quick start

Tools: `direnv allow` (or `nix develop`) gives go, sqlc, goose, golangci-lint, actionlint, hadolint,
shellcheck, psql, and the python3 / openssl / curl the scripts use, all pinned by `flake.lock`
(nixpkgs-unstable, bumped by a weekly PR). The shell sets `GOTOOLCHAIN=local`, so Go never downloads
another toolchain. Without nix: `brew install go sqlc golangci-lint postgresql actionlint hadolint
shellcheck` (Go 1.27). `make vulncheck` runs a pinned govulncheck with `go run`, so it needs nothing
installed. Docker is needed for Postgres and for the integration tests. `nix flake check` checks the
shell builds and the nix files are formatted (`nix fmt` fixes them).

Two database roles: the **schema owner** runs migrations (`MIGRATE_DATABASE_URL`); the API runs as
**`points_app`** (`DATABASE_URL`), created by `db/roles.sql` with only the grants it needs (append to
the ledger, update wallets), so it cannot drop the append-only trigger.

**Fastest: the compose stack** (`docker/`): Postgres, migrations, roles and the API as `points_app`.

```bash
cp docker/.env.example docker/.env   # fill it: openssl rand -hex 32 for each secret
make up                              # http://localhost:8080, Postgres on localhost:5434
make smoke                           # healthz, signed event, wallet, kill switch, monitor, reconcile
make down
```

**Or run the API from source** against your own Postgres:

```bash
cp .env.example .env            # then fill the secrets (see Environment); real ones from the vault
set -a; . ./.env; set +a        # direnv does this for you
make migrate                    # goose up, as MIGRATE_DATABASE_URL
go run ./cmd/migrate roles      # db/roles.sql: points_app + grants; after every migrate
psql "$MIGRATE_DATABASE_URL" -c "ALTER ROLE points_app PASSWORD '<password>'"   # once
make run                        # listens on :8080, as DATABASE_URL (points_app)
```

Try it (`scripts/`, see [scripts/README.md](scripts/README.md)):

```bash
scripts/send-event.sh post-1 user-1                 # signed post.created → outcome awarded, +10
curl -s localhost:8080/api/v1/buddy-points/wallet \
  -H "Authorization: Bearer $(scripts/mint-jwt.sh user-1)"
```

The signing rules behind `send-event.sh` are in [docs/events.md](docs/events.md#7-worked-example-bash--openssl).

## Environment

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `DATABASE_URL` | yes | — | Postgres URL for the API, as the `points_app` role |
| `MIGRATE_DATABASE_URL` | for `make migrate` | falls back to `DATABASE_URL` (with a warning) | Postgres URL as the schema owner |
| `DB_MAX_CONNS` | no | `10` | pgx pool size (≥ 1) |
| `JWT_SECRET` | until `JWKS_URL` is set | — | HS256 secret shared with tripbuddy-backend (user tokens); ≥ 32 chars |
| `JWKS_URL` | no | — | Identity JWKS (Ed25519). When set, only EdDSA tokens are accepted (TechStack T4); `kid` must be `YYYY-MM-<n>`, 30 s clock leeway (ID7) |
| `JWT_ISSUER` | with `JWKS_URL` | — | The one `iss` accepted, identity's `https://identity.<domain>` (ID7) |
| `JWKS_STALE_IF_ERROR` | no | `24h` | While JWKS fetches fail, keep the last good keys this long (≥ 10m; ID6) |
| `EVENTS_SECRET` | yes | — | HMAC secret shared with the Python relay; ≥ 32 chars, ≠ `JWT_SECRET` |
| `ADMIN_SECRET` | yes | — | HMAC secret for the admin kill-switch routes and reported alerts (tripbuddy-backend); ≥ 32 chars, ≠ the other two |
| `PORT` | no | `8080` | HTTP port |
| `LOG_LEVEL` | no | `info` | `debug`, `info`, `warn`, `error` |
| `SHUTDOWN_TIMEOUT` | no | `10s` | graceful shutdown wait |
| `CREATOR_BAN_HOLD_DAYS` | no | `90` | a cheating or unknown ban's creator payout hold shows "review due" this many days after the ban (intent 0043; 1..365) |

The API refuses to start if a secret is shorter than 32 characters, still contains `change-me`, or
if both secrets are equal. Generate one with `openssl rand -hex 32`.

Staff API (`cmd/admin`, `make run-admin`) reads its own set (`internal/platform/config/admin.go`):

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `ADMIN_DATABASE_URL` | yes | — | Postgres URL as the `points_admin` role |
| `JWKS_URL` | yes | — | Backend JWKS; EdDSA staff tokens with `aud` `points-dashboard` only |
| `JWT_ISSUER` | yes | — | expected `iss` of staff tokens |
| `JWKS_STALE_IF_ERROR` | no | `24h` | how long the last good keys are kept when a JWKS fetch fails |
| `ADJUST_APPROVAL_THRESHOLD` | no | `1000` | adjustments above it need a second person; `cmd/monitor` needs the same value |
| `STAFF_REQUIRE_TOTP` | no | `false` | When `true`, refuse staff tokens whose `amr` lacks `totp` (403 `MFA_REQUIRED`); off through 0a, on before 1a (T36, ID13) |
| `STEP_UP_MAX_AGE` | no | `5m` | Oldest `auth_time` accepted for approve, reject and turning a kill switch back on (403 `STEP_UP_REQUIRED`; ID13) |
| `STAFF_WRITES_PER_MINUTE` | no | `10` [proposal] | writes (POST/PUT/DELETE) per staff user per minute, sustained (≥ 1) |
| `STAFF_WRITE_BURST` | no | `5` [proposal] | writes a staff user may send at once (≥ 1) |
| `STAFF_READS_PER_MINUTE` | no | `120` [proposal] | reads per staff user per minute, all at once if need be (≥ 1) |
| `DELETION_GRACE_DAYS` | no | `30` | the user status screen's forfeit due date (intent 0057) and when a deletion is final for creator payout (intent 0043); give it `cmd/deletion`'s value (1..365) |
| `CREATOR_LAUNCH_DAY` | yes | — | the creator payout's migrated cash deadline (intent 0043, `creator.Deadline`); the API's value |
| `IDENTITY_URL` | yes | — | identity's base URL for the signed payout-account lookup (intent 0043) |
| `IDENTITY_SECRET` | yes | — | HMAC secret of that lookup; ≥ 32 chars |
| `PAYOUT_MINIMUM_LAK` | no | `100000` | a monthly payout line needs at least this owed (Spec §5.1) |
| `PAYOUT_DELETION_MINIMUM_LAK` | no | `20000` | a final deletion is paid from this owed (≤ the minimum) |
| `PAYOUT_CARRY_MONTHS` | no | `6` | below the minimum, paid anyway after this many months (1..24) |
| `PAYOUT_BUILD_DAY` | no | `21` [proposal] | the monthly batch for M opens on this Lao day of M+1 (1..28) |
| `PORT`, `DB_MAX_CONNS`, `LOG_LEVEL`, `SHUTDOWN_TIMEOUT` | no | `8081`, `5`, `info`, `10s` | as above |

The staff limits are keyed by the token's `sub` and kept in each pod's memory: with 2 replicas a
user gets up to twice each budget (accepted; the staff ingress also caps 5 rps). Over a limit the API
answers 429 `RATE_LIMIT_EXCEEDED` with `Retry-After`. Calls without a valid token are left to the
ingress.

## Make targets

| Target | Does |
|---|---|
| `make build` | `go build -o bin/ ./cmd/...` |
| `make test` | all tests with `-race` (integration tests need Docker) |
| `make test-short` | unit tests only (`-short`; integration tests skip) |
| `make cover` | tests with coverage → `coverage.out` |
| `make cover-check` | coverage floor for `internal/earn` and `internal/ledger` (`EARN_COVER_MIN`, `LEDGER_COVER_MIN`); what CI runs |
| `make lint` | `golangci-lint run` |
| `make lint-ci` | `actionlint` (workflows) + `hadolint Dockerfile` + `shellcheck` (scripts, evals) + `eval-harness` |
| `make eval-harness` | `evals/harness_test.sh`: grades stand-in agents to prove `evals/run.sh` works (no model) |
| `make plan-sync` | `scripts/plan-sync.sh $(BASE)` (default `develop`): the CI check that a code change updates the `plan.md` of each `Intent:` line in `PR_BODY`, or that `PR_BODY` says `Plan: n/a — <reason>` ([AGENTS.md](AGENTS.md) "Pull requests") |
| `make hooks` | once per clone: `git config core.hooksPath .githooks` (pre-push refuses `develop`/`uat`/`main`, and `prod-*`/`uat-*` tags unless `RELEASE_APPROVAL` is set) |
| `make vulncheck` | `go run golang.org/x/vuln/cmd/govulncheck@v1.3.0 ./...` |
| `make vet` | `go vet ./...` |
| `make sqlc` | regenerate the sqlc packages (`ledgerdb`, `killswitchdb`, `monitordb`) from `db/queries` |
| `make sqlc-diff` | fail if a generated sqlc package is stale |
| `make tidy-check` | fail if `go.mod`/`go.sum` are not tidy |
| `make check` | `vet` + `lint` + `sqlc-diff` + `tidy-check` + `test` — run before every PR |
| `make migrate` | apply migrations (`go run ./cmd/migrate up`) |
| `make run` | start the API (`go run ./cmd/api`) |
| `make run-monitor` | start the monitor (`go run ./cmd/monitor`); `MONITOR_SINK=log` for dev |
| `make docker` | build the `tripbuddy-points-service` image |
| `make up` / `make down` | start / stop the compose stack in `docker/` (needs `docker/.env`) |
| `make smoke` | `scripts/smoke.sh`: end-to-end check against the stack |

`cmd/migrate` subcommands (`/migrate` in the image; `MIGRATE_DATABASE_URL`):
`up | down | status` (goose, as the schema owner); `roles` (apply `db/roles.sql`: `points_app` and its
grants — run after every `up`).

`cmd/reconcile` (`/reconcile` in the image; `DATABASE_URL`, no arguments): read-only, `points_app`
is enough; compares every wallet with its ledger and exits 1 on any mismatch. From source:
`go run ./cmd/reconcile`. Schedule and failure runbook: [ops/reconcile.md](ops/reconcile.md).

`cmd/retention` (`/retention` in the image; `DATABASE_URL` as `points_app`, `INBOUND_PAYLOAD_RETENTION`
default `2160h`, no arguments): nulls the raw payload of inbound events older than the retention, in
batches of 5,000; dedupe keeps working from `result` and `payload_sha256`. Then deletes expired
`request_nonces` (signed-call nonces). From source: `go run ./cmd/retention`. Schedule and runbook:
[ops/retention.md](ops/retention.md).

`cmd/expire` (`/expire` in the image; `DATABASE_URL` as `points_app`, no arguments; intent 0035):
expires the whole balance of users with no activity for `EXPIRY_INACTIVE_MONTHS` [12] Lao months
(Spec B.2), one transaction per user, at most `EXPIRY_MAX_USERS` [5000] per run. Dry run unless
`EXPIRY_APPLY=true`; refuses while reconcile finds a wallet mismatch. From source:
`go run ./cmd/expire`. Runbook: [ops/expiry.md](ops/expiry.md).

`cmd/deletion` (`/deletion` in the image; `DATABASE_URL` as `points_app`, no arguments; intent 0053):
removes the whole balance of users whose `user.deletion_requested` is older than
`DELETION_GRACE_DAYS` [30] and not cancelled (Spec §3.2), one `expiry` entry with `source_type`
`deletion` per user, at most `DELETION_MAX_USERS` [5000] per run. Dry run unless
`DELETION_APPLY=true`; refuses while reconcile finds a wallet mismatch. Runbook:
[ops/deletion.md](ops/deletion.md).

`cmd/import-wallets` (`/import-wallets` in the image; `DATABASE_URL` as `points_app`; one-off, Spec
B.0, intent 0025): `-file <export.csv | ->` carries the old backend wallets into the ledger (× 10
points, creator points to `creator_earnings` cash). Dry run unless `-apply`; one transaction per
user; re-runs skip migrated users and refuse changed values; exit 1 on a bad file or a failed Spec
B.0 step 4 check. Runbook (export SQL, finance totals): [ops/wallet-migration.md](ops/wallet-migration.md).

`cmd/return-migrated-cash` (`/return-migrated-cash` in the image; `DATABASE_URL` as `points_app`,
`CREATOR_LAUNCH_DAY`, no arguments; one-off, intent 0046): returns the migrated creator cash of users
not payout-ready before `CREATOR_LAUNCH_DAY` + 6 months as Buddy Points (min of the migration row and
the cash balance, 10 LAK a point rounded up; skips banned, deleting, held and open-payout-line
users). Dry run unless `RETURN_APPLY=true`, which is refused before the deadline + 7 days; one
transaction per user; every run checks the records and exits 1 on a difference. Runbook:
[ops/migrated-cash.md](ops/migrated-cash.md).

CI (`.github/workflows/ci.yml`) runs the same compose stack and `scripts/smoke.sh`: build, migrate,
roles, `/healthz`, a signed `post.created`, the wallet read with a JWT, the `earn.rule.post` kill
switch (off → `paused`, on → `awarded`), the monitor container, then `/reconcile`. On pull requests
it also runs `plan-sync`; `vulncheck` also runs nightly.

Workflows that run Claude (each skips with a notice without `ANTHROPIC_API_KEY`; none approves or
merges): `agent-evals.yml` (eval suite, [evals/README.md](evals/README.md)), `ai-review.yml`
(advisory PR review against [REVIEW.md](REVIEW.md) and the linked intent), `spec-on-intent.yml`
(draft spec PR after an intent merges), `band-breach.yml` (draft intent PR when the monitor opens an
alert, [ops/monitor.md](ops/monitor.md)), `security-scan.yml` (weekly money/auth review and
govulncheck). How agents are gated (hooks, permissions, pre-push, managed settings):
[AGENTS.md](AGENTS.md#hooks-and-permissions).

## Endpoints

Every `/internal/*` route sits behind one signature guard (`internal/auth/signed_guard.go`): HMAC over
method, path and query, `X-Timestamp` (±300 s), single-use `X-Nonce` and the body hash, the same
recipe as payments and identity ([docs/events.md](docs/events.md) §3, `scripts/sign.sh`).

| Route | Auth | |
|---|---|---|
| `GET /healthz` | none | DB ping; 200 `{"status":"ok"}` or 503 `{"status":"unavailable"}` |
| `POST /internal/v1/events` | HMAC with `EVENTS_SECRET` (+ `X-Event-Id`) | Python relay only; `post.created` (post or reel), `post.deleted`, `review.created`, `review.deleted`, `user.banned`, `user.unbanned`, `user.earning_changed`, `campaign.activity_completed`, `app.opened` (daily streak) |
| `GET /internal/v1/feed` | HMAC with `EVENTS_SECRET` (signs the empty body and the query) | backend pull feed, docs/events.md §8 |
| `GET /internal/v1/streak-reminders` | HMAC with `EVENTS_SECRET` (signs the empty body and the query) | 8 PM streak push list for today's Lao date `{day, items: [{user_id, streak_days}], next_after, more}`, docs/events.md §8b |
| `GET /api/v1/buddy-points/wallet` | Bearer JWT | `{balance, locked, spendable, last_activity_at}` |
| `GET /api/v1/buddy-points/streak` | Bearer JWT | `{today, streak_days, cycle_day, counted_today, free_freeze_available, bought_freezes, next_open_is_day7, reminder_due}` (intent 0051) |
| `GET /internal/v1/kill-switches` | HMAC with `ADMIN_SECRET` (signs the empty body) | all switches `[{key, off, reason, changed_by, changed_at}]` |
| `PUT /internal/v1/kill-switches/{key}` | HMAC with `ADMIN_SECRET` | body `{off, reason (≥ 5 chars), actor_id}`; upserts the switch + audit row; returns the row |
| `POST /internal/v1/alerts` | HMAC with `ADMIN_SECRET` | backend reports an alert (`dead_letter`) for `cmd/monitor` to deliver; body `{rule, state, subject?, summary}`, docs/events.md §9 |

Responses use the tripbuddy-backend envelope (its `timestamp` and `meta.timestamp` are UTC, RFC 3339
with `Z`); clients branch on `error.code`:

| Code | Status | When |
|---|---|---|
| `VALIDATION_ERROR` | 422 | bad body, header/body `event_id` mismatch, `event_id` reused with a different body, `occurred_at` > 5 min in the future or > 7 days old |
| `UNKNOWN_EVENT_TYPE` | 422 | event type not handled yet |
| `UNKNOWN_ALERT_RULE` | 422 | `POST /internal/v1/alerts` with a rule that is not in `monitor.External` |
| `INVALID_SIGNATURE` | 401 | missing/bad HMAC, timestamp outside 300 s, nonce already used |
| `PAYLOAD_TOO_LARGE` | 413 | event body over 64 KiB |
| `AUTHENTICATION_ERROR` | 401 | missing, invalid or expired JWT |
| `AUTH_INVALID_TOKEN_TYPE` | 401 | JWT `type` is not `access` |
| `SERVICE_BUSY` | 503 | lock/statement timeout, deadlock or serialization failure; `Retry-After: 1`; retry |
| `NOT_FOUND` / `METHOD_NOT_ALLOWED` | 404 / 405 | unknown route or method |
| `INTERNAL_SERVER_ERROR` | 500 | unexpected error (logged with `request_id`) |

A paused earn (kill switch off) is a 200 with outcome `paused`, amount 0: the post is decided and
never paid later ([docs/events.md](docs/events.md)). A banned author's post is the same with outcome
`user_banned`, and an author who may not earn (staff account, vendor or sponsor member) with outcome
`not_eligible`; likewise `deletion_pending`, `under_age`, `age_unknown` and `test_group` (account
lifecycle, [docs/events.md](docs/events.md) §4); a user event whose version is not above
the stored one is a 200 with outcome `stale_version` and changes nothing. A `post.deleted` answers
`taken_back` (the post's points taken back while still locked, clamped at 0 with the rest written
off, `amount` ≤ 0 and `written_off`), `unlocked` (deleted after the points unlocked: they stay),
`not_earned` (nothing earned; a delete before its `post.created` stops that post from earning) or
`already_processed` ([docs/events.md](docs/events.md) §6). A `review.created` is `awarded`, or
`held_for_review` when the automatic check finds a duplicate text or a reused file (it waits in the
staff review queue, `GET /api/v1/admin/reviews`), or refused (`own_venue`, `place_review_limit`,
`daily_review_limit`, …); `review.deleted` answers like `post.deleted` (intent 0050). An
`app.opened` (daily streak, intent 0051) answers `awarded` (+5, +20 more on Day 7),
`daily_cap_reached`, `already_processed` (the Lao day is decided), `stale_day`, `not_counted`
(under 3 s), `paused`, `user_banned`, `not_eligible`, `deletion_pending`, `under_age`,
`age_unknown`, `test_group` or `phone_unverified`; a `review.created` is refused by the same
account lifecycle outcomes.

## Monitor

`cmd/monitor` (`/monitor` in the image) runs the alert rules every `MONITOR_INTERVAL` as
`points_app`, one active instance (advisory lock). Rules, routing, acks, SMS escalation, setup and
its environment (`MONITOR_SINK`, `MONITOR_INTERVAL`, `ACK_TIMEOUT`, `ADJUST_APPROVAL_THRESHOLD` (same
value as `cmd/admin`), the voucher bands `MONITOR_VENDOR_SPIKE_FACTOR`, `MONITOR_VENDOR_SPIKE_MIN`,
`MONITOR_VENDOR_DAY_FACTOR`, `MONITOR_VENDOR_DAY_MIN`, `MONITOR_VOUCHER_USER_DAY_MAX`, `TELEGRAM_BOT_TOKEN`,
`TELEGRAM_ONCALL_CHAT_ID`, `TELEGRAM_P2_CHAT_ID`, `ONCALL_PHONES`, `TELBIZ_CLIENT_ID`,
`TELBIZ_SECRET`, `RUNBOOK_URL`, optional `TELEGRAM_API_URL`, `TELBIZ_API_URL`):
[ops/monitor.md](ops/monitor.md). Dev: `MONITOR_SINK=log make run-monitor` needs only
`DATABASE_URL`.

## Repo map

```
cmd/api, cmd/admin,       binaries (wiring only): public + internal API, staff API, monthly report,
cmd/report, cmd/dashboard dashboard static server, migrations, monitor, reconcile
cmd/migrate, cmd/monitor, cmd/reconcile, cmd/retention (inbound payload retention),
cmd/close                 month close into period_closes, chained sha256 (ops/close.md)
cmd/expire                points expiry (Spec B.2, ops/expiry.md)
cmd/deletion              account deletion forfeit after the grace (Spec §3.2, ops/deletion.md)
cmd/import-wallets        one-off old wallet migration (Spec B.0)
db/migrations, db/queries goose migrations (00006: views the monitor reads), sqlc queries
db/roles.sql              points_app, points_admin, points_report roles and grants (run after every migrate)
internal/server/public    mounts cmd/api's routes (the signed table guards /internal); no route logic
internal/server/staff     mounts cmd/admin's routes behind the staff guard; /me and the per-user limit
internal/<module>/handler a module's HTTP routes (ledger, killswitch, adjust, monitor, report)
internal/adjust, audit    adjustments with a second approver; append-only audit log (pgrepo + adjustdb/auditdb)
internal/report           Spec D.9 monthly report (pgrepo + reportdb)
internal/dashboard        static server for web/dist: SPA fallback, cache, CSP, /config.json
internal/earn             earn rules (pure)
internal/ledger           money rules, wallet, feed, adjustments, reconcile, payload retention, month close, earn trail; pgrepo (+ ledgerdb, sqlc)
internal/killswitch       switch keys, validation, list/set; pgrepo (+ killswitchdb, sqlc)
internal/monitor          alert rules and lifecycle (pure); pgrepo (+ monitordb, sqlc) reads v_* views; notify
internal/auth             token code: HS256, JWKS EdDSA, HMAC + nonces (pgnonces + noncedb); user, signed and staff guards
internal/clients          telegram, telbiz, github
internal/platform         config (env loading), apperr, httpx (envelope, middleware), pgutil, ratelimit, serve, contract, testpg
internal/arch_test.go     forbidden import edges between packages
…/*db                     sqlc output (generated, never edit)
contracts/                OpenAPI for both processes, event schemas, pinned upstream (backend) copy
web/                      points dashboard (React, Vite, TanStack); embedded into cmd/dashboard
k8s/                      uat and prod manifests (kustomize), README with the deploy prerequisites
docs/                     events contract, generated openapi.json, spec source, must-test list, lessons
intent/                   intent → spec → plan per change
ops/                      control bands, runbooks (reconcile, retention, expiry, kill switches, monitor, report, close, dashboard)
evals/                    regression cases for the agent configuration; harness self-test and fixtures
docker/                   local compose stack (Postgres, migrate, roles, API, staff API, dev JWKS, monitor)
scripts/                  smoke test, event signer, feed, dev JWT and keys, kill switch, openapi, plan-sync
.claude/                  Claude Code hooks, permissions, skills, subagents, commands
.githooks/                pre-push guard for every tool (`make hooks`)
.github/workflows/        CI, web, agent evals, AI review, spec-on-intent, band-breach, security scan
```
