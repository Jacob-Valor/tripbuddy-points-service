# Spec: Points dashboard screens for option C (from intent.md 2026-12-08)
Status: draft. Skills applied: ledger-money-rules (for what the screens must show and never do);
intents 0012, 0013 (dashboard), 0016 (staff MFA), 0030, 0033; `web/README.md`.

## Requirements
Pages (TanStack file routes under `web/src/routes/_staff/`, code-split like the others), with the
permission that shows the page in the nav and the one the server checks for each call:

| Route | Shows | Read | Writes (button shown only with) |
|---|---|---|---|
| `/issues` | issue log: status tabs (pending default, approved, rejected, expired, withdrawn, all), account filter, newest first | `GET /issues?status&account_id&limit` `bp.read` | New request `bp.adjust` |
| `/issues/$issueId` | one request: kind, account(s), points (signed), LAK for sponsor rows, reason, requester, decision, expires at | `GET /issues/{id}` `bp.read` | Approve / Reject `bp.approve` (step-up); requester sees Withdraw |
| `/accounts` | reserve, 7 budgets, sponsor accounts (+ 4 end accounts after intent 0036), balance; sponsor rows with LAK value at [12] | `GET /accounts` `bp.read` | — |
| `/accounts/$accountId` | balance, the [16] slices (bar + table), the account's issue log rows, its active campaign (sponsor) | `GET /accounts/{id}` (new), `GET /issues?account_id=` `bp.read` | New request prefilled `bp.adjust` |
| `/campaigns` | list, status filter (active, ended, all) | `GET /campaigns?status` `bp.read` | New campaign `bp.adjust` |
| `/campaigns/$campaignId` | campaign, sponsor balance, refund requests with links, paid totals once intent 0037 adds them | `GET /campaigns/{id}` (new) `bp.read` | End campaign `bp.adjust` |
| `/statements` | sponsor + Lao month form; the seven numbers; the add-up line; from / to in Vientiane | `GET /sponsors/{id}/statement?month=` `bp.report` | — |

1. Nav (`components/shell/nav.ts`, the one table of pages): a group "Funds" after "Points" with
   Issue log (`bp.read`, count = pending issues, "G then i"), Accounts (`bp.read`, "G then b"),
   Campaigns (`bp.read`, "G then c"), Sponsor statements (`bp.report`, "G then s"); new
   `NavIcon`s. The search palette and "G then" read the same table.
2. New request dialog (`bp.adjust`): kind `issue` | `reserve_topup` | `reclass` | `refund`; the form
   follows the server's shapes (intent 0030 req. 2): issue → a budget (reserve included) or a
   sponsor account (an existing one from `/accounts`, or a new sponsor id `[A-Za-z0-9_-]{1,64}` for
   a first purchase); top-up → from `budget:reserve` (fixed) into a category budget; reclass → from
   one category budget into another budget; refund → an existing sponsor account. Amount 1 to
   `settings.issue_max_amount`; for sponsor rows the LAK line = amount × `settings.sponsor_point_lak`
   (shown as "Sponsor pays" or "Refund to sponsor"); reason ≥ `settings.min_reason_len`. zod schema
   mirrors these; the server's answer decides. 201 → the request's page.
3. Decisions: as adjustments (`DecisionButtons`): the requester never sees Approve and sees
   Withdraw instead of Reject; Approve opens a confirm dialog with the summary (kind, accounts,
   points, LAK); Reject asks a reason. Errors by code: `SAME_APPROVER`, `ALREADY_DECIDED`,
   `ISSUE_EXPIRED` (the page and lists are read again), `INSUFFICIENT_BALANCE` ("the account holds
   fewer points than this request takes; it stays pending"), `STEP_UP_REQUIRED` and
   `MFA_REQUIRED` (the existing `auth.stepUpRequired` / `auth.mfaRequired` text, dialog stays
   open). After a decision the issue, the lists, `/accounts` and the account page are read again.
4. Step-up: approve and reject of an issue need `auth_time` within `STEP_UP_MAX_AGE` [5 min] (server,
   #54). The dashboard never decides freshness itself; it shows the server's 403 and keeps the
   dialog so the person can confirm with the authenticator and retry. Creating a request, a
   campaign or ending one has no step-up on the server and none in the web (open question for the
   end).
5. Accounts page: the slice bar shows each slice's share of the balance, the table lists slice
   0–15 with balance; sum shown equals the account balance (the API returns both; a mismatch is
   shown as an error banner, never hidden). Accounts list sorts reserve, budgets, sponsors, end.
6. Campaigns: New campaign dialog: sponsor account (from `/accounts` kind sponsor), activity
   (`^[a-z][a-z0-9_]{0,63}$`), quota per user per Lao day (1 to
   `settings.campaign_max_quota_per_user_day`), points per action once intent 0037's field is in the
   contract, starts / ends picked in Vientiane time and sent as UTC with offset, ends after starts.
   Errors: `CAMPAIGN_RUNNING`, `REFUND_PENDING` (with a link to the pending refund in the issue
   log), `VALIDATION_ERROR`. End campaign: `ReasonDialog` with the sponsor balance that will be
   asked back ("before → after: 0 left in the campaign, N points in M refund requests"); the answer
   lists the created refund requests (`CampaignEnd.refunds`) with links; `CAMPAIGN_ENDED` reloads.
   A link to the sponsor's kill switch `game.sponsor.{sid}` for `bp.kill_switch`.
7. Statement: sponsor id field (free text, same pattern as the server; with `bp.read` a picker of
   sponsor accounts), month picker of Lao months, default the previous one; the seven numbers in
   `MoneyCell`s; the line closing = opening + given + returned − redeemed − expired − taken_back,
   computed in the web and shown as a check (a difference is shown as an error, never corrected);
   `MONTH_NOT_FINISHED` and `VALIDATION_ERROR` shown by code; a note that statements cover only
   the time the funder shadow was on (intent 0033 "Areas of concern").
8. Readers: a `bp.read`-only person sees every list and page but no New / Approve / Reject / End
   button (`RequirePermission`); a `bp.report`-only person sees only Sponsor statements in the nav.
9. i18n: every new text has an `en` and a `lo` key (`locales.test.ts` parity); numbers and dates
   through the existing `lib/money.ts` and `lib/dates.ts`.
10. Staff API additions (small, read-only, `cmd/admin`):
    - `GET /api/v1/admin/accounts/{id}` (`bp.read`, read limit): `{id, kind, balance, slices:
      [16 integers]}`; 404 `NOT_FOUND` for an unknown account; 422 for a malformed id.
    - `GET /api/v1/admin/campaigns/{id}` (`bp.read`, read limit): the `Campaign` plus
      `sponsor_balance` and `refunds` (the `IssueRequest`s in `campaign_refunds`); 404 `NOT_FOUND`.
      Intent 0037 adds its `summary` to the same route (whichever lands first adds the route).
    - `/me` `settings` gains `issue_max_amount` [10,000,000], `sponsor_point_lak` [12],
      `campaign_max_quota_per_user_day` [10,000] (from the `issue` module's constants).
    - After intent 0036: `/accounts` and `/accounts/{id}` include kind `end`.

## Design
- `web/src/features/issues/` (`api.ts` queries and mutations with the adjustments' invalidation
  pattern, `schema.ts` zod, `status.ts`, `components/IssueTable.tsx`, `NewIssueDialog.tsx`,
  `IssueDecisionButtons.tsx`, `KindBadge.tsx`); `features/accounts/` (`api.ts`,
  `components/AccountTable.tsx`, `SliceBar.tsx`); `features/campaigns/` (`api.ts`, `schema.ts`,
  `components/CampaignTable.tsx`, `NewCampaignDialog.tsx`, `EndCampaignDialog.tsx`);
  `features/statements/` (`api.ts`, `addsUp.ts`, `components/StatementCard.tsx`). Routes under
  `routes/_staff/{issues,accounts,campaigns}/` (`index.tsx`, `$id.tsx`) and `statements.tsx`.
  Shared pieces reused: `DataTable`, `MoneyCell`, `PageHeader`, `QueryState`, `ReasonDialog`,
  `RequirePermission`, `errorText`.
- Sidebar count: `useNavCounts` gains `issues` (pending issues, refetched every 60 s like the
  pending adjustments).
- Server: `internal/issue/handler/staff.go` (`Account`, `Campaign`), `internal/issue/issue.go`
  (`AccountSlices`, `CampaignWithRefunds`), `internal/issue/pgrepo/repo.go`, queries
  `AccountSlices`, `CampaignByID`, `CampaignRefunds` in `db/queries/issue.sql`;
  `internal/server/staff/router.go` (two routes, `/me` settings); `contracts/http/admin.openapi.json`
  → `make openapi`, `bun run types`. No migration, no new env, no kill-switch change.

## Money and security check
The screens move no points themselves: every write is an existing staff API call whose server
checks the money rules (second person with a CHECK, never below 0, one transaction, integers,
audit row). The dashboard must not weaken them: no optimistic updates (a refused approval never
looks approved), no client-side "approve" for the requester, amounts sent as integers, LAK only
displayed (the server computes `lak_paid`). Who: `bp.adjust` requests and runs campaigns;
`bp.approve` + fresh sign-in decides; `bp.read` reads; `bp.report` reads statements. The new
reads are behind the same guard, per-user read rate limit and request log.

## Areas of concern
- The statement add-up line duplicates a server invariant on screen; it is a check, not a source.
  Owner: Finance.
- Showing LAK from `settings.sponsor_point_lak` while the CHECK pins 12: one value, the server's.
  Owner: Finance (Decision #7, sponsor price still open).
- First-screen budget: four new route chunks must stay out of the first screen (code split);
  checked by `bun run budget`. Owner: web owner.
- `bp.report`-only staff cannot list sponsors (open question). Owner: Finance.

## Open questions carried from intent.md
Nav group; sponsor list for `bp.report`; step-up on campaign end; Lao wording review; defaults
(spend rule v1, hard-stop budgets, 12 LAK, sponsor take-backs not refunded).
