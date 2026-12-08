# Spec: Issue log, budgets, reserve, campaigns and reclass (from intent.md 2026-12-08)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6).

## Requirements
1. Accounts (migration 00024): `point_accounts` gets `budget:reserve` and the seven category
   budgets `budget:{welcome,habit,content,visits,social,games,system}` (no balance). A sponsor
   account `sponsor:{sid}` is added on its first issue request.
2. Issue log kinds; `amount` in the request is the points moved, 1 to [10,000,000]:
   - `issue`: new points into a budget (reserve included) or a sponsor account; `lak_paid` =
     points × [12] for a sponsor (a purchase), 0 for a budget.
   - `refund`: points out of a sponsor account, stored negative; `lak_paid` = points × [12] back.
   - `reserve_topup`: `budget:reserve` → a category budget.
   - `reclass`: a category budget → another budget (the reserve included); users untouched.
3. Every request is `pending` until a second person decides it. Approve by the requester is
   refused (403 `SAME_APPROVER`; CHECK `decided_by <> requested_by` for approved and rejected rows).
   Reject by the requester is a withdrawal. A request still pending [72 h] after it was made
   expires (`decided_by = system`), like adjustments (Spec Appendix A).
4. Approval moves the balances in the same transaction as the decision and its audit row. A move
   out of an account that holds less is refused (422 `INSUFFICIENT_BALANCE`), the request stays
   pending, nothing moves (never below 0). A retried approval returns the approved row and moves
   nothing again.
5. `issue_log` rows are never deleted; an UPDATE may only move a pending row to its decision
   without changing what was requested (trigger `issue_log_guard`).
6. (PR b) Each budget and sponsor account is held in 16 slices (`account_slices`, balance ≥ 0);
   the account balance is the sum of its slices. An approved credit is spread evenly over the 16
   slices (the remainder on the lowest slices); an approved debit takes from the fullest slices
   first, clamped at what each holds.
7. (PR b) With `ledger.funder_shadow` on, a TripBuddy-funded earn of a category with a budget
   (create → content; daily → habit, visit → visits, play → games when they get producers) draws
   its amount from one slice of that budget, chosen by `PickSlice` (user id as key), in the earn's
   transaction after the funder accounts. When no slice holds the amount (hard stop), nothing is
   drawn, A's earn is unchanged and a gap is recorded (`budget_draws.slice` null). Switch off:
   nothing is read or written.
8. (PR b) Campaigns: staff create one (`sponsor_account`, `activity`, `quota_per_user_day` > 0,
   `starts_at` < `ends_at`); at most one active campaign per sponsor account. Ending it records a
   pending `refund` requests of exactly the points the sponsor account holds at that moment, at
   most [10,000,000] each (more is split, so every campaign can end; none when it holds 0), linked
   in `campaign_refunds`; a second person approves each like any refund. A campaign is not created
   while a refund of its sponsor account is pending (409 `REFUND_PENDING`).
9. (PR b) `cmd/reconcile`, on every run: for every budget and sponsor account, sum of slices =
   approved issue log in − out − points drawn by earns (`budget_draws`); any difference exits 1.
   Budget gaps of the last [24 h] are logged.

## Design
- Module `internal/issue` (pure: `Prepare`, `Service`, `Deltas`; campaigns in PR b), `handler/`
  (staff routes), `pgrepo/` with sqlc `issuedb` from `db/queries/issue.sql`. Edges: issue → ledger
  (account keys, slice rules), audit. Earn draws stay in `internal/ledger` (shadow).
- Staff API (cmd/admin, EdDSA staff token, actor = `sub`):
  - `GET /api/v1/admin/issues?status&account_id&limit` (`bp.read`), `GET /issues/{id}` (`bp.read`).
  - `POST /api/v1/admin/issues` (`bp.adjust`) `{kind, account_id, from_account?, amount, reason}` →
    201 IssueRequest; 422 `VALIDATION_ERROR`, `REASON_REQUIRED`.
  - `POST /issues/{id}/approve`, `/reject` (`bp.approve`, step-up): 403 `SAME_APPROVER`, 409
    `ALREADY_DECIDED`, `ISSUE_EXPIRED`, 422 `INSUFFICIENT_BALANCE`.
  - `GET /api/v1/admin/accounts` (`bp.read`): budgets and sponsor accounts with their balance.
  - (PR b) `GET /campaigns`, `POST /campaigns` (`bp.adjust`), `POST /campaigns/{id}/end`
    (`bp.adjust`, `{reason}` → campaign + refund requests; 409 `CAMPAIGN_ENDED`, `REFUND_PENDING`,
    `CAMPAIGN_RUNNING` for a second active campaign on one sponsor account).
- Tables: 00024 `issue_log`, `account_balances` (one row per account, PR a); 00025
  `account_slices` replaces it (rows spread from the old balances; `account_balances` becomes a
  view of the slice sums), `budget_draws` (entry_id, account, slice or null, amount; append-only),
  `campaigns`, view `v_account_mismatch`.
- Grants: `points_admin` reads/writes the issue log, balances/slices, campaigns, adds sponsor
  accounts; `points_app` (earn shadow, reconcile) reads and updates slices, appends draws, reads
  the mismatch view. No DELETE.
- No event, no app API, no new env, no new kill-switch key.

## Money and security check
- 1 Append-only: `issue_log` trigger (only pending → decision), `budget_draws` trigger;
  `point_entries` untouched. 2 Never below 0: CHECK on `account_balances`/`account_slices`;
  conditional debits; staff moves refused, shadow draws recorded as gaps. 3 Unique keys: an
  approval moves once (status transition `WHERE status = 'pending'` under `FOR UPDATE`); one draw
  per entry (`budget_draws` PK entry_id, written only when A inserted the entry). 4 One
  transaction: decision + audit + balances; earn + funder accounts + draw. 5 Integers: points
  int, LAK bigint. 6 Lao day: campaign quota per Lao day (enforced by the campaign earn producer,
  later). 8 Second approver: every issue log request, no threshold.
- Who: staff with `bp.adjust` request and create campaigns; `bp.approve` with a fresh sign-in
  decides. Every request, decision, expiry and campaign change has an `audit_log` row.

## Areas of concern
- Category names and mapping (product owner); hard stop vs reserve overflow (Finance); LAK per
  point (Finance).
- A budget gap in shadow means A paid an earn C would have refused: logged, not paged; Finance
  tops up. Owner: Finance.
- Sliced debits for staff moves take from several slices (rare writes); earns never do.

## Open questions carried from intent.md
Category budgets and mapping; empty-budget policy; LAK per sponsor point; spend-rule default;
sponsor take-back refunds; one or several campaigns per sponsor account.
