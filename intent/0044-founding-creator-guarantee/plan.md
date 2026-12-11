# Plan: Founding Creators (Part 1) and the 150,000 LAK guarantee (Part 2) (from spec.md 2026-12-10)
Status: Part 1 built (#112). Part 2a built (job, rules, table, #118); Part 2b built (routes, page, #119).
Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

Scope of Part 1: spec requirements 1–2, the dashboard page **Founding Creators**. Part 2 (the
guarantee: `guarantee_lines`, `cmd/guarantee`, the approve/exclude routes, `guarantee_topup`, the
**Guarantee** page) follows intent 0043 (payouts, #109/#111) and is built below, behind
`creator.guarantee` until decision #6 (guarantee on) is taken.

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

## Part 2: the guarantee

Decision #6 (guarantee on) is not taken: everything below is gated by `creator.guarantee`, seeded
**off** by 00030 and not seeded again. Two stacked PRs: **2a** job, rules and table; **2b** staff
routes and the **Guarantee** page. Reason: one PR would be about 1,500 changed lines.

### Data shape
- `guarantee_lines` (00068): PK (`user_id`, `period_month`), `posts`, `earned_lak`,
  `guarantee_lak` (150,000 when computed), `topup_lak` (set and = guarantee − earned > 0 exactly
  when `pending`, `approved` or `excluded`), `outcome`, `entry_id` (set exactly when `approved`,
  UNIQUE, references `creator_earnings`), `decided_by`/`decided_at` (set exactly when decided),
  `reason` (≥ 5 characters exactly when `excluded`), `created_at`. Guard trigger: no DELETE or
  TRUNCATE; UPDATE only `pending` → `approved`|`excluded`, and only the decision columns.
  `period_month` references `creator_month_closes` **[proposal]**: a line exists only after the
  close, as the job requires.
- `creatorcash.GuaranteeLine` mirrors the row; `creatorcash.GuaranteeFacts` is what the job reads
  for one creator: the switch, `Founding`, the ban, posts and earned. `creatorcash.Founding` is the
  window of the snapshot in force on M's last day plus `EveryDay` (founding basis on every Lao day
  of M). `creatorcash/pgrepo` builds it with 0041's rule (`creator.InForce` and
  `creator.FoundingEveryDay`, new pure helpers next to `EligibleOn`), so the `creatorcash` package
  still does not import `creator` (the public API reaches `creatorcash` but never `creator`,
  `TestForbiddenEdges`).
- Grants in `db/roles.sql`: `points_app` SELECT, INSERT; `points_admin` SELECT and UPDATE of the
  five decision columns; `points_report` SELECT.

### Rules (pure, `internal/creatorcash/guarantee.go`)
- Constants `GuaranteeLAK` 150,000, `GuaranteePosts` 8, `GuaranteeMonths` 6, `GuaranteeSwitchKey`;
  2b adds `GuaranteeMaxCreators` 10 and `GuaranteeMonthCapLAK` 1,500,000 with the approval.
- `GuaranteeMonthsOf(from, until)`: the first 6 full calendar months inside the window.
- `Founding.IsGuaranteeMonth(M)`: M is one of those months of the window in force on M's last day.
  A creator whose invite was revoked before M's last day therefore gets **no line** for M
  **[proposal]**: req. 4 makes M not a guarantee month; `not_eligible` covers a window in force on
  the last day that did not cover every day (a revoke undone inside M) and a ban.
- `DecideGuarantee`: `guarantee_off`, `not_eligible`, `too_few_posts`, `earned_enough`, `pending`
  (top-up = 150,000 − earned), the first that applies.

### Job `cmd/guarantee` (2a)
- `creatorcash.ComputeGuarantee`: refuses a month that ends before `CREATOR_LAUNCH_DAY` and a month
  `creator_month_closes` does not have (`ErrMonthNotClosed`, exit 1). Reads the switch once per run
  **[proposal]** (the ledger reads its switches before the transaction too). Candidates are users
  with any founding snapshot effective by the last day, in `user_id COLLATE "C"` order. One
  transaction per creator: `LockCreator` (skip when no row), then snapshots, ban, posts, earned, then
  `INSERT … ON CONFLICT DO NOTHING`. A failure stops the run (exit 1); committed lines stay and a
  re-run writes only the missing ones.
- Posts (req. 7): `posted_at` in [M 00:00 Lao, M+1 00:00 Lao), a `counted` day whose highest
  revision's quantity is > 0. Earned (req. 8): `creator_month_lines.final_lak` (0 without a line)
  plus the `hold_release` rows keyed `hold_release:<hold id>` of the creator's hold of M.
- Config `config.LoadGuarantee`: `DATABASE_URL`, `GUARANTEE_MONTH` (default previous Lao month),
  `CREATOR_LAUNCH_DAY` (required), `LOG_LEVEL`. Pool profile `pgutil.Guarantee` (one connection).
- Deploy: Dockerfile and the CI build list carry `/guarantee`; CronJob `points-guarantee` in
  `k8s/uat` only, `suspend: true` like `points-creator-close`, `CREATOR_LAUNCH_DAY` set inline as on
  `points-api`. Schedule **[proposal]**: hourly 03:00–06:00 Lao time on the 15th instead of one run
  with a pod retry, so a run before the 02:00 close finishes is retried an hour later; a run after
  success writes nothing. Runbook `ops/guarantee.md`; `ops/kill-switches.md` marks the key live.

### Hold release netting (req. 13)
- `creatorcash/pgrepo.Tx.GuaranteeTopup` now also returns `pending` from `guarantee_lines`; 0045's
  `ApplyCorrection` already refuses with 409 `GUARANTEE_PENDING` and nets H − min(H, T). The
  approval locks the `creators` row first, the job too, so the release and the line never miss each
  other. Proven end to end in 2a (pending → refused, nothing written); 2b proves approved → netted.

### Staff routes (2b)
- `GET /api/v1/admin/guarantee/creators` (`bp.read`): req. 3, the months of the latest window with
  their line outcome (null before the line), plus months that have a line from an earlier window
  **[proposal]**; totals over the guarantee's life.
- `GET /api/v1/admin/guarantee/{YYYY-MM}` (`bp.read`): switch state, lines, totals against 10 and
  1,500,000. 404 when M has no line **[proposal]**: the job has not run, or no Founding Creator had
  M as a guarantee month (the page says both).
- `POST …/{YYYY-MM}/lines/{user_id}/approve` (`bp.approve`, step-up, no body) and `…/exclude`
  (`bp.approve`, step-up, `{"reason"}` ≥ 5 characters): one transaction each. Lock order: the
  `creators` row, one transaction-level advisory lock for the guarantee (approve only), the line
  `FOR UPDATE`. Refusals: 404, 409 `GUARANTEE_LINE_DECIDED`, 403 `SELF_ADJUSTMENT` (`sub` or
  `app_sub` = the line's user), 409 `GUARANTEE_OFF` (approve), 409 `GUARANTEE_LIMIT` (approve).
  Approve writes the `guarantee_topup` row (`guarantee_topup:<user>:<YYYY-MM>`, `approval_id` = the
  key, reason "Founding Creator guarantee", `created_by` = `sub`), the line and the audit row
  `guarantee.approved`; exclude writes the line and `guarantee.excluded`.
- Contract in `contracts/http/admin.openapi.json`, `make openapi`, generated web types.

### Web (2b)
- Page **Guarantee**: `web/src/routes/_staff/guarantee.tsx` (search check only: `?month=YYYY-MM`,
  default the previous Lao month, the one the job computes on the 15th) and `guarantee.lazy.tsx`.
  Texts in `web/src/features/guarantee/locales/{en,lo}.json`, loaded with the lazy chunks; the nav
  label `nav.guarantee` in the main dictionaries. Nav entry after Founding Creators, `bp.read`,
  "G then T".
- `features/guarantee/guarantee.ts` (pure): `OUTCOME_TONES` (a `Record` over the contract's
  outcomes, so a new outcome fails to compile); `lineActions(line, switchOn, session)`: Approve and
  Exclude only on a `pending` line, only with `bp.approve`, never on the caller's own line (sub or
  app_sub, adjustments' `ownWallet`), Approve only while the switch is on **[proposal]**: the server
  would refuse it with `GUARANTEE_OFF`, so the page shows the switch state and Exclude only.
  `refusalText`: the server's "CODE: message" plus what it means here for `GUARANTEE_LINE_DECIDED`,
  `SELF_ADJUSTMENT`, `GUARANTEE_OFF` and `GUARANTEE_LIMIT` (the reviews pattern);
  `STEP_UP_REQUIRED` keeps `errorText`'s own text, after the points client has asked for the code
  and sent the call again.
- The month view (`components/MonthView.tsx`): switch state, the totals against 10 lines and
  1,500,000 LAK, every line with its decision; a 404 is the page's own text (the job has not run,
  or nobody had the month). Approve is a confirm dialog with the line's numbers; Exclude is the
  shared `ReasonDialog` (minimum length from `/me`). Every decision or refusal reads the month and
  the summary again.
- Founding Creators: `CreatorTable` takes extra columns; the page reads the summary and adds
  guarantee months, each month's outcome (linking to `/guarantee?month=`) and approved top-ups, and
  the lifetime totals against 10 creators. A creator the summary lists but today's list does not
  (a revoked window with lines) shows only in those totals and on the Guarantee page **[proposal]**.

### Not done
- `v_creator_cash_unapproved` does not list `guarantee_topup` rows **[proposal]**: the line is the
  approval record. Every `guarantee_topup` row is tied to its approved line by
  `guarantee_lines.entry_id` (UNIQUE) and by the key CHECK of 00030. (The parallel intent 0046 PR's
  00067 replaces only `v_earn_entries`, so this is a choice, not a race.)
- No monitor rule (spec: the approve checks hold the limits; the payout batch has its own check).
- Production CronJob: the lead adds it after UAT has run a month, as for `points-creator-close`.

### Merge order
00068 must merge after the intent 0046 PR that takes 00067 (goose refuses a lower version that
arrives after a higher one was applied).

## Proof
- 2a: `go test ./internal/creator/ ./internal/creatorcash/ ./cmd/guarantee/ ./db/
  ./internal/platform/config/` (table tests of the rules, the job through `run` on Postgres as
  `points_app`, the pending hold release through 0045's service as `points_admin`), each new test
  seen failing with its guarded code broken; `GOFLAGS=-p=2 make check`; `make lint-ci`; CI.
- 2b: route tests through the staff router (permissions, step-up, every refusal, approve writes one
  row on a double click, limits under concurrent approvals), the netted release after an approval,
  `bun test` (`features/guarantee/guarantee.test.ts`, its locales test, the nav test), lint,
  typecheck, build, budget, types-diff, and `bun run e2e`: `e2e/guarantee.spec.ts` (the real 404
  month in en and lo; stood-in lines for the own line, the approval, the four refusals, the switch
  off and Exclude's reason; a stale sign-in whose approval reaches the real cmd/admin after the
  code) and `e2e/founding-creators.spec.ts` (real summary totals in en and lo; stood-in columns).
