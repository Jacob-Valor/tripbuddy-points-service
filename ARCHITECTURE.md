# Architecture of tripbuddy-points-service

<!-- From paperplanehq/paperplane-engineering templates/ARCHITECTURE.md. Keep it to one page and update it
     in the same PR as any change it describes. -->

## What this is

The Buddy Point ledger: tripbuddy-backend sends signed events and reads a signed feed and the 8 PM
streak reminder list, the app reads a user's wallet and daily streak, staff use the points dashboard
(`cmd/admin` + `cmd/dashboard`). It calls Telegram, Telbiz SMS, GitHub (monitor) and the identity
JWKS.

- Stack: Go (chi, pgx + sqlc, goose)
- Shape: module-first
- Issuer (sign-in service): not live yet: app tokens are HS256 from tripbuddy-backend until `JWKS_URL`
  is set; staff tokens are EdDSA from the identity JWKS · This service's audience name: `points-dashboard` (staff)
- Adoption level: L1 (boundaries checked by `internal/arch_test.go`, see departures) · Last checked: 2026-12-09

## Folder map

```
cmd/<binary>/             wiring only: api, admin, dashboard, migrate, monitor, reconcile, report, close, retention, expire, deletion, payables, import-wallets
internal/<module>/        rules (pure Go) · handler/ (routes) · pgrepo/ (repository + sqlc package)
internal/server/public    mounts cmd/api's routes behind the guards; no route logic
internal/server/staff     mounts cmd/admin's routes behind the staff guard; /me, per-user rate limit
internal/auth/            token code and the three guards; pgnonces (nonce store), authtest (tests)
internal/clients/         telegram, telbiz, github
internal/platform/        config, apperr, httpx, pgutil, ratelimit, serve, contract, testpg
internal/dashboard/       static server for the built dashboard (web/dist)
db/migrations, db/queries goose migrations; SQL for sqlc
contracts/                OpenAPI for both APIs, event schemas, pinned upstream copies
web/                      points dashboard (React); embedded only into cmd/dashboard
```

## Our names for the standard's roles

| Standard | In this repo |
|---|---|
| `platform/` (config, database, logging, errors, health) | `internal/platform` (`config`, `pgutil`, `apperr`, `httpx` incl. `Healthz`, `serve`) |
| The one place for token code | `internal/auth` (`RequireUser`, `RequireSigned`, `StaffGuard`; `auth.UserID`, `auth.Staff` give the caller) |
| Sign-in screens or module | service: none, this is not the issuer · dashboard: sign-in page in `web/src/features/auth`, its token handling only in `web/src/features/auth/session.ts` |
| `clients/` (outside systems) | `internal/clients`; the JWKS fetch lives in `internal/auth/jwks.go` (token code) |
| Jobs and the worker entry | one binary per job: `cmd/monitor`, `cmd/reconcile`, `cmd/report`, `cmd/close`, `cmd/retention`, `cmd/expire`, `cmd/deletion`, `cmd/payables`, `cmd/creatorclose`, `cmd/guarantee` (Kubernetes CronJobs and a Deployment); one-off `cmd/import-wallets` (Spec B.0, run by hand, `ops/wallet-migration.md`) |
| Where table definitions live | `db/migrations` (goose); owners in the Modules table |
| Route / service / repository / schema | `handler/` / the module package (`Service`) / `pgrepo/` / request and response structs in `handler/`, domain types in the module |

## Modules

| Module | What it does | Tables it owns | Uses (other modules' public entry) |
|---|---|---|---|
| `earn` | Earn rules and limits (pure) | none | none |
| `ledger` | Posting, wallet, feed, reconcile, adjustments applied, retention, old wallet migration (`Migrator`) and its creator cash returned to points (`Returner`, intent 0046; the `creators` lock through its `CreatorLock` port, wired in `cmd/return-migrated-cash`), month close (`Closer`) and earn trail (`EarnTrail`, intent 0031); funder-accounts shadow, its budget draws (intent 0030) and end-account slices (intent 0036); vouchers (intent 0034: issue, redeem, cancel, refund, expiry, reward and staff snapshots; intent 0056: `RefuseVoucher` for adjust's refusal refund, `VoucherDesk` staff reads); review earning, deletion take-back and the staff review decision (`DecideReview`, intent 0050); daily streak and its 8 PM reminder list (intent 0051); account lifecycle (intents 0052-0054: age check `EarnRefusal`/`SpendRefusal`/`AgeRefusal`, deletion forfeit `Deleter`, test group `TestGroups`); events, feed, wallet, voucher, history, streak, streak-reminders routes, staff test-group routes, staff user status (`UserStatuses`, intent 0057, read only), staff wallet, voucher, reward and vendor staff routes | `point_entries`, `wallets`, `post_decisions`, `reviews`, `review_media`, `inbound_events`, `user_status`, `earn_eligibility`, `fraud_write_offs`, `wallet_migrations`, `migrated_cash_returns`, `period_closes`, `budget_draws`, `end_slice_gaps`, `vouchers`, `voucher_scans`, `vendor_staff`, `reward_snapshots`, `voucher_issue_requests`, `write_off_recoveries`, `streak_days`, `user_ages`, `account_deletions`, `test_group_changes`, `test_group_members`; views `v_earn_entries` (without migration and migrated cash entries), `v_inbound_events`, `v_wallet_ledger_mismatch`, `v_admin_entries` (admin entries with `adjust`'s request that applied them), `v_account_mismatch`, `v_end_account_mismatch`, `v_review_queue` (pending review queue items, intent 0050) | `earn` |
| `killswitch` | Switch keys, list and set; signed internal and staff routes | `kill_switches`, `kill_switch_changes` | `earn`, `audit` |
| `adjust` | Staff adjustments with a second approver; staff routes | `adjustment_requests` | `ledger`, `audit`, `earn` |
| `issue` | Issue log (option C step 3, intent 0030): points issued into budgets and sponsor accounts, sponsor refunds, reserve top-ups and reclasses, each with a second approver; sponsor campaigns (ending one asks for the refund of the unused points); staff routes | `issue_log`, `account_slices` (credits and staff debits; view `account_balances`), `campaigns`; seeds the budget rows of `point_accounts` | `ledger` (account keys, slice rules), `audit` |
| `creator` | Creator eligibility (intent 0041, pure, writes no money): `creator.eligibility_changed` validation (`Validate`), who earns creator cash on a Lao day (`EligibleOn`), the launch-day deadline (`Deadline`); the `creators` row lock other creator-cash adapters take first (`pgrepo` `EnsureCreator`, `LockCreator`, `EnsureLocked`); staff creators routes. Its event reaches it through the ledger's `CreatorEvents` port, wired in `cmd/api` | `creators`, `creator_eligibility` | none |
| `review` | Staff review queue (intent 0050): list, approve, reject with a reason and an audit row; staff routes | none (the ledger owns `reviews`; this module owns who decides and the audit row) | `ledger`, `audit` |
| `payout` | Creator payout (intent 0043): monthly and extra batches of creator cash with a second approver (`bp.payout` + `bp.approve`), the build rule table and Owed(M) with the migrated cash rule (`creator.Deadline`), lazy 72 h expiry, the export file and its total check, transfer records with the supersede rule; identity's payout account through the `Accounts` port (`clients/identity`, wired in `cmd/admin`); staff routes. `pgrepo` locks `creators` rows (`creator/pgrepo.LockCreator`) in `user_id` order before batch rows | `creator_payout_batches`, `creator_payout_lines`, `creator_payout_exports`, `creator_payout_holds`; view `v_payout_batch_mismatch`; the `payout` kind of `creator_earnings` | `creator`, `audit` |
| `payable` | Vendor payable (intent 0026, Decisions #21): a LAK account per vendor (never points), owed from each redeemed voucher's copied share, paid or refunded by a two-approver request, disputes that hold their line; monthly vendor statement (Spec §5.2) and its CSV; the reconcile check; staff routes | `vendor_payable_entries`, `vendor_payment_requests`, `vendor_disputes`; the vendor rows of `point_accounts` (kind `vendor`, unit `lak`) | `audit`, `earn` (Lao month) |
| `creatorcash` | Creator pay from qualified views (intent 0042): `creator.views_qualified` (`Validate`, the rule order `Views.Apply`, `Decide`, the 60-day window), the rates and their one config check (`NewRates`), the month close math (`Compute`: cap, budget factor, hold) and `Closer` (`cmd/creatorclose`), the Founding Creator guarantee rules and job (`DecideGuarantee`, `ComputeGuarantee`, `cmd/guarantee`, intent 0044), the read views (`Months`); app route `GET /api/v1/creator-cash/months/{month}` and staff creator-cash routes. Its event reaches it through the ledger's `CreatorCashEvents` port, wired in `cmd/api`; `pgrepo` writes only the `post_day` and `month_close` kinds of `creator_earnings` and locks the month (advisory) before the `creators` row (`creator/pgrepo.LockCreator`) | `creator_posts`, `creator_post_days`, `creator_view_counts`, `creator_month_closes`, `creator_month_lines`, `creator_budget_holds`, `guarantee_lines`; appends to `creator_earnings` | `creator` (adapter only), `earn` |
| `audit` | Audit entry and its checks | `audit_log` | none |
| `monitor` | Alert rules, lifecycle, messages (`notify`); alerts other services report (`Ingest`); voucher rules `vendor_spike`, `vendor_day_high`, `voucher_user_day_high` (intent 0055); staff alerts route, signed internal alerts route | `monitor_alerts`, `monitor_state`; reads views `v_voucher_issues`, `v_voucher_redemptions` (00060) | `earn` |
| `report` | Spec D.9 monthly report (with the vendor payables LAK lines, intent 0026); staff list and CSV routes; sponsor statements from the funder-account moves (intent 0033) and their staff route; weekly farming report (Spec D.8, intent 0055) and its staff route | `report_runs`; views `v_points_given_monthly`, `v_end_totals_monthly`, `v_sponsor_statement_monthly`, `v_wallet_picture` (ledger picture for Finance and the dashboard, intent 0027) | `earn` |
| `auth` (shared) | Single-use nonces for signed calls | `request_nonces` | none |

## One request, traced

`POST /internal/v1/events` (the backend relay sends a post):

1. `internal/server/public/router.go`: the `signed` table mounts the route with the `EVENTS_SECRET` verifier.
2. `internal/auth/signed_guard.go` `RequireSigned`: caps the body, checks the HMAC and timestamp, records the nonce (`internal/auth/pgnonces`).
3. `internal/ledger/handler/events.go` `PostEvent`: decodes the event, checks `X-Event-Id`.
4. `internal/ledger/service.go` `HandleEvent`: kill-switch port, earn rules (`internal/earn`), one transaction.
5. `internal/ledger/pgrepo/repo.go` (sqlc `ledgerdb`): event row, wallet lock, entry, wallet update; back to `httpx.WriteSuccess`.

## Outside systems

| System | Wrapper | Timeout | What happens when it is down |
|---|---|---|---|
| Telegram Bot API | `internal/clients/telegram` | 15 s per call (long poll adds its wait) | Alert message not sent; escalation still counts from `opened_at`, so the SMS goes out; polling retries |
| Telbiz SMS | `internal/clients/telbiz` | 15 s | If every SMS fails, the next monitor run retries; one sent = escalated |
| GitHub `repository_dispatch` | `internal/clients/github` | 10 s | Warning logged (`breach dispatch failed`); never delays the page |
| Identity JWKS | `internal/auth/jwks.go` | 5 s | Last good keys kept for `JWKS_STALE_IF_ERROR` (24 h), then staff tokens refused |
| tripbuddy-backend | none: it calls us (signed events, feed, streak reminders, admin switches, reported alerts) | n/a | Events wait in its outbox and are retried; an alert it stops re-sending resolves after [30 min] |

## Public routes (no guard)

| Route | Why it is public |
|---|---|
| `GET /healthz` (cmd/api, cmd/admin) | Kubernetes probes; answers only up or down |
| `cmd/dashboard`: static files and `/config.json` | The built dashboard and its public settings (backend URL, environment); every API call it makes is guarded |

## Joins across modules

| Query | Modules | Why it is not a call to the owner |
|---|---|---|
| `db/queries/report.sql` reads `point_entries`, `wallets`, `fraud_write_offs`, `entry_moves` (read-only) | report → ledger | One consistent month-end snapshot in one statement; the report must not change the ledger |
| `db/queries/monitor.sql` reads the `v_*` views (read-only) | monitor → ledger (and adjust through `v_admin_entries`, vouchers through `v_voucher_issues` and `v_voucher_redemptions`) | Views are the published read model (migrations 00006, 00018, 00060); a test fails if the monitor names a table |
| `db/queries/report.sql` `FarmingPairs`, `FarmingLinkedAccounts` read `vouchers`, `vendor_staff` and `point_entries.phone_id` / `device_id` (read-only, as `points_admin`) | report → vouchers (no owner yet), ledger | One read-only staff report (Spec D.8) over one snapshot; moves to the voucher module's read port when that module lands |
| `db/queries/report.sql` `ReportVendorPayables` reads `vendor_payable_entries`, `vendor_disputes`, `vouchers` (read-only) | report → payable, ledger (`vouchers`) | The month's vendor lines in the report's snapshot, LAK only (intent 0026) |
| `db/queries/payable.sql` reads `vouchers` (redeemed: vendor, share, `received_at`) and inserts the vendor rows of `point_accounts` | payable → ledger (`vouchers`, `point_accounts`) | The owed line is a copy of the voucher's share, keyed by its id; `PostOwedForVoucher` lets the redeem (intent 0034) post it in its own transaction once that module owns `vouchers` |
| `adjust/pgrepo` writes the ledger entry inside the staff transaction via `ledger/pgrepo.WithTx` + `ledger.Service.ApplyAdjustment` | adjust → ledger | One staff action is one transaction: request, audit row and ledger entry commit together; the ledger's own code writes its tables |
| `review/pgrepo` runs `ledger.Service.DecideReview` inside the staff transaction via `ledger/pgrepo.WithTx`, next to the audit row | review → ledger | Same reason as adjust: review row, entry and audit row commit together; the ledger's own code writes `reviews` and `point_entries` |
| `db/queries/ledger.sql` appends the opening `creator_earnings` row (`kind = 'migration'`) and reads those rows back for the Spec B.0 checks | ledger → creator cash (no owner yet) | Spec B.0 step 4 needs entry, wallet, creator row and record in one transaction; moves to the creator-cash module's port when that module lands |
| `db/queries/ledger.sql` `MigratedCashFacts`, `InsertToPoints`, `CashReturnStates` read `creator_earnings`, `creators`, `creator_payout_holds`, `creator_payout_lines` (read-only) and append the `to_points` row | ledger → creator cash, creator, payout | Intent 0046: the skip rule and the amount are read under the `creators` lock in the transaction that writes the row, the entry and the record; `to_points` is the ledger's own kind (0b writer rule) |

## Where we depart from the standard

| What | Why | Ends when | Agreed with (name, date) |
|---|---|---|---|
| `internal/platform/config` imports `monitor` (`monitor.Default`), `auth` (`KeySetMaxAge`) and two client validators (`telbiz.NormalisePhone`, `github.ValidRepository`) | Config refuses a bad value at start-up with the same rule the code uses; one definition of each default | The checks move into each module's `Settings` validation, called from `cmd/*` | pending: Pay |
| Boundaries are a Go test (`internal/arch_test.go`, transitive import-edge table), not `depguard` in `golangci-lint` | It was here before the standard and checks transitive edges | The CTO accepts the test as this repo's L3 check, or `depguard` rules replace it | pending: Pay |
| `internal/ledger/service.go` is 406 lines (standard: split near 300) | Splitting rules is a behaviour-sensitive change, not part of a move | The ledger is next changed heavily | pending: Pay |
| Test group starts and ends (intent 0054) are recorded in the ledger's own append-only `test_group_changes` (actor, reason), not in `audit_log` | `ledger` may not import `audit` (`TestForbiddenEdges`), and the change must commit with the state it controls in one transaction | The audit log gets a port the ledger can call, or the test group moves to its own module | pending: Pay |
| App user tokens are HS256 from tripbuddy-backend, not the issuer's EdDSA | The issuer is not live for app users | `JWKS_URL` is set for `cmd/api` (HS256 then refused, T4) | pending: Pay |
| The dashboard keeps its staff token in `sessionStorage` (`web/src/features/auth/session.ts`); the standard wants no browser-readable token storage in a new web app | The backend issues the dashboard token today (T4) and there is no server session to hold it; `sessionStorage` at least ends with the tab | The dashboard signs in through the identity issuer's session (identity stage 1) | pending: Pay |
