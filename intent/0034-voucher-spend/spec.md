# Spec: Voucher spend (Phase 1a): issue, redeem, cancel, expire, refund (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules, write-intent. Source of truth: draft 16
(`docs/spec-source.md`); bracketed values are its proposals.

Every line marked **assumed, to confirm** is a product or tech-lead decision this spec takes from
draft 16's proposal so the build can start (T9 is still open). The owner named confirms it in
review of this PR or names the change; each is one constant, one check or one line of a contract.

## Requirements
1. **Snapshots in (T9, assumed, to confirm: tech lead + product owner).** tripbuddy-backend owns
   rewards, vendors and staff lists and sends them as signed events through the existing intake
   (`POST /internal/v1/events`, dedupe, version guard T37):
   - `reward.upserted` replaces the whole `reward_snapshots` row when its `version` is higher. A
     withdrawn reward is the same event with `hidden_from` set (no `reward.withdrawn` event).
   - `vendor.staff_changed` sets one `vendor_staff` row (vendor, user, active, version).
   - `vendor.closed` cancels and refunds every open voucher of the vendor (req. 6).
   Contracts in `contracts/events/` with valid and invalid vectors; `docs/events.md` §6.
2. **Issue** (`POST /api/v1/buddy-points/vouchers`, user token; body `request_id` UUID,
   `reward_id`, optional `device_id`, Spec §0). One transaction, in this order:
   wallet lock → stored request (same `request_id` and same body: return the first voucher, 200;
   other body: 422 `REQUEST_ID_REUSED`) → `redeem.issue` off (read before the transaction): 409
   `ISSUE_PAUSED` → reward lock → refusals → spend entry → voucher → request row.
   - **[proposal] (review of #82; product owner):** kill switch `redeem.issue` is the emergency stop
     for issue, the spend path; migration 00051 seeds it **on**. Off refuses a new request with 409
     `ISSUE_PAUSED` and moves nothing; a replayed `request_id` still returns its voucher (a retry
     never pays twice and never loses its answer). It sits under `redeem.` because issue is the first
     half of a redemption; `redeem.all` keeps meaning scans only, so neither switch changes the other.
   Refusals, first match wins, nothing written:
   | Check | Code |
   |---|---|
   | no snapshot | 404 `REWARD_NOT_FOUND` |
   | `hidden_from` ≤ now | 409 `REWARD_UNAVAILABLE` |
   | `user_status` banned (read after the wallet lock) | 403 `USER_BANNED` |
   | `earn_eligibility.can_earn` false (after the lock) | 403 `NOT_ELIGIBLE` |
   | user is active staff of the vendor (Spec §4.1) | 403 `OWN_VENUE` |
   | issued + redeemed vouchers of the reward ≥ `stock_limit` | 409 `OUT_OF_STOCK` |
   | issued + redeemed vouchers of the user at the vendor, `issued_at` in the last [30 × 24 h], ≥ [2] (Business §4.2) | 409 `VENDOR_LIMIT_REACHED` |
   | spendable (balance − locked) < `cost_points` | 409 `INSUFFICIENT_POINTS` |
   On success: `spend` entry −cost, `rule_key` `voucher:{id}:spend:{user}:1`, `funded_by`
   `tripbuddy`, `source_type` `voucher`, the device id; voucher `issued` with the snapshot's
   values copied (Spec B.3), a 10-character Crockford base32 code from `crypto/rand`, expiring
   [30 days] after issue; 201.
   - **Assumed, to confirm (product owner):** the vendor limit counts at issue, rolling 30 × 24 h,
     cancelled/expired vouchers do not count.
   - **Assumed, to confirm (product owner + Legal):** `min_age` is not checked here; the backend's
     catalogue filter (Spec §2.1, §3.3) and the age check of intent 0052 hold it.
   - **Assumed, to confirm (product owner):** `vendor_split` and sponsor rewards are accepted as
     snapshots and issued like Tripbuddy ones; 1a catalogue sends Tripbuddy 100 % only.
3. **Redeem** (`POST /api/v1/buddy-points/vouchers/redeem`, staff's user token; body `scan_id`
   UUID, `vendor_id`, `code` (case, spaces, `-`, O/I/L forgiven), `bill_amount_lak` 1..1e9).
   The staff member is the token's `sub`, never the body. One answer per `scan_id`, stored in
   `voucher_scans` (a repeat with the same body gets the stored answer and `duplicate: true`, other
   body 422 `SCAN_ID_REUSED`). Results, first match wins: `redeem_off` (`redeem.all` or
   `redeem.vendor.<id>` off, read before the transaction) → `not_staff` → `unknown_code` →
   `wrong_vendor` → `already_redeemed` → `voucher_closed` (cancelled, expired, refused, or now ≥
   `expires_at` before the job ran) → `bill_too_low` (< `min_bill_lak`, [3×] face value) →
   `redeemed`. A redeem moves no points. Only a `redeemed` answer (and its replay) carries the
   voucher; every other result is `scan` alone, so staff never see another vendor's voucher, its
   owner or its code (review of #82).
   - **Assumed, to confirm (product owner):** `redeem.all` / `redeem.vendor.<id>` stop redeems
     only; issue has its own switch, `redeem.issue` (req. 2).
   - **Assumed, to confirm (product owner + tech lead):** a redeem does not check the ban
     (`docs/events.md` §6 corrected); a voucher issued before a timed ban stays usable (Spec §3.2).
4. **Cancel** (`POST /api/v1/buddy-points/vouchers/{id}/cancel`): owner only (else 404
   `VOUCHER_NOT_FOUND`), within [24 h] of issue (else 409 `CANCEL_WINDOW_EXPIRED`); cancelled with
   reason `user`; a second cancel returns the voucher; any other closed state → 409
   `VOUCHER_CLOSED`. Refund per req. 7, locked [24 h].
5. **Expire** (`cmd/expire-vouchers`, hourly in UAT and production): every `issued` voucher past
   `expires_at` → `expired`, refund per req. 7 locked [24 h]; one transaction per voucher; rerun is
   a no-op. A voucher whose transaction fails rolls back, stays `issued`, is logged and counted, and
   the run goes on; the job exits 1 at the end when any failed (review of #82).
6. **Vendor closed suddenly** (`vendor.closed`, Spec §5.2): in the event's transaction every
   `issued` voucher of the vendor → `cancelled`, reason `vendor_closed`, refund spendable at once.
7. **Refund** (Spec §2.2): once per voucher (`rule_key` `voucher:{id}:refund:{user}:1`, voucher
   `refund_entry_id`). It first pays down the user's open fraud write-off (Σ `fraud_write_offs` −
   Σ `write_off_recoveries`) into `write_off_recoveries` (source = the refund rule key, unique);
   the rest is one `refund` entry reversing the spend entry, `funded_by` `tripbuddy`.
   - **Assumed, to confirm (finance + tech lead):** one refund entry, `funded_by` tripbuddy; the
     shadow credits it to the TripBuddy account (a sponsor-funded part is not split back).
8. **Lists:** `GET /api/v1/buddy-points/vouchers` (the user's vouchers, newest first,
   `before`/`limit`) and `GET /api/v1/buddy-points/history` (the user's entries, newest first) for
   the app's Rewards and History screens.
9. **Manual refusal refund** (Spec §4.3, second approver): not in this PR; staff branch
   `feature/voucher-staff`, which also lists vouchers and rewards for the dashboard.

## Design
- **Where it lives (tech lead question, answered):** in the `ledger` module. The snapshots arrive
  through the ledger's deduplicated event intake and a spend must share its transaction with its
  entry, so a separate module would need the ledger's transaction anyway. Files `voucher.go`
  (rules, pure), `voucher_service.go` (ports + service), `voucher_events.go` (snapshot events),
  `handler/vouchers.go`, `pgrepo/voucher.go`.
- **Lock order** (every voucher write): wallet → reward or voucher. Cancel and expiry read the
  voucher's owner unlocked, lock the wallet, then lock and re-check the voucher, so no two paths
  take the locks in the other order.
- **Migration 00050:** `voucher_issue_requests` (request id → voucher, body hash),
  `write_off_recoveries`, index `vouchers_user_vendor_idx`; append-only triggers on both tables.
  00014 is unchanged; its triggers still hold every voucher write (issue only against its own
  spend entry, close once, redeem only with its own scan).
- **Migration 00051:** re-adds `kill_switches_key_check` with `redeem.issue` (`killswitch.KeyPattern`
  and its vocabulary test follow) and seeds the switch on with its audit row.
- **Funder shadow:** spend and refund go through `Service.PostEntry`, so with
  `ledger.funder_shadow` on the spend rule v1 (sponsor first, `end:redeemed`) and the refund
  credit apply unchanged; reconcile stays clean (tested).
- **Feed:** spend and refund are already `points.spent` / `points.refunded`. A redeem writes no
  entry, so `voucher.redeemed` is not in the feed yet (open question for intent 0026 / T20).
- **Rate limit:** the public API has no per-user limit today; issue is bounded by points and the
  vendor limit, redeem by staff membership. A limit comes with the TechStack §3.8 revisit.

## Money and security check
- Append-only: entries, issue requests, recoveries and scans are never updated (triggers); a
  voucher's status moves once (00014 trigger).
- Never below 0: spendable checked under the wallet lock; `PostEntry` refuses a debit below 0.
- Idempotent: rule keys per voucher; `request_id` and `scan_id` replay the first answer; the
  refund is looked up by its recovery source and rule key before anything is written.
- One transaction per write; integers only; times UTC; no Lao-day count is needed (the vendor
  limit is a rolling window).
- Who: the user is always the token's `sub`; a staff id in the body is rejected (422); only active
  staff of the vendor redeem; the voucher owner alone cancels.
- Codes: 10 Crockford symbols from `crypto/rand` (50 bits); a scan needs the vendor's staff token,
  so guessing is bounded by staff accounts.

## Areas of concern
- The per-vendor count and stock count read under the reward row lock: two users racing for the
  last voucher are serialised by that lock.
- A refund that pays down a write-off returns fewer points than the voucher cost; the app shows
  the refund entry's amount, not the voucher's cost.
- Expiry is hourly: a refund can arrive up to an hour after `expires_at`; the scan refusal at
  `expires_at` does not wait for the job.

## Open questions carried from intent.md
- T9 (assumed above); `vendor_split` in 1a; `redeem.*` scope; vendor-limit counting; `min_age`;
  ban at redeem; refund split by funder: each marked **assumed, to confirm** with its owner.
- Spec §3.2 ban for cheating with open vouchers: not built (needs a ban reason in `user.banned`).
- "Max 1 voucher per bill" (Business §4.2): staff training only; the server cannot see a bill.
- `voucher.redeemed` feed item for the backend hangout check (T20): with intent 0026.
