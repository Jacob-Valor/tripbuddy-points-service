# Spec: Voucher staff side (Phase 1a) (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules, write-intent. Source of truth: draft 16
(`docs/spec-source.md`): Spec §2.2, §4.3, §6, B.1; SLA_SOP §3.5.2. Bracketed values are draft 16's.

Every line marked **assumed, to confirm** is a choice draft 16 does not fix; the owner named confirms
it in review or names the change.

## Requirements
1. **Request** (`POST /api/v1/admin/voucher-refunds`, `bp.adjust`; body `voucher_id`, `reason` ≥ 5
   characters trimmed). The voucher must exist (404 `VOUCHER_NOT_FOUND`) and be `issued` (409
   `VOUCHER_CLOSED`); a voucher with a `pending` or `approved` request is refused (409
   `REFUND_ALREADY_REQUESTED`, unique partial index). The request copies `user_id`, `vendor_id`,
   `cost_points` for the queue; nothing moves. Audit `voucher_refund.requested`.
2. **Approve** (`POST …/{id}/approve`, `bp.approve` + step-up): never by the requester (403
   `SAME_APPROVER`; CHECK `voucher_refusal_second_person`), whatever the amount (Spec §6), and never
   by the voucher's owner, whose wallet the refund credits: approver `sub` or the pass's `app_sub`
   equal to the voucher's `user_id` is 403 `SELF_ADJUSTMENT`, as for adjustments (intent 0029). In one
   transaction: lock the request, then the voucher's wallet, then the voucher (wallet → voucher, as
   every voucher write); the voucher must still be `issued` (else 409 `VOUCHER_CLOSED`, nothing
   written, the request stays pending for a reject); the voucher becomes `refused`
   (`closed_at` = approval time) and `Service.refundVoucher` writes its one refund: open fraud
   write-off paid down first (`write_off_recoveries`), the rest one `refund` entry, rule_key
   `voucher:{id}:refund:{user}:1`, reason "Voucher refunded: the shop refused it", **spendable at
   once**; the request stores `refund_entry_id` (null when the write-off took it all). Audit
   `voucher_refund.approved`. A retried approval returns the approved request (no second refund).
3. **Reject / withdraw** (`POST …/{id}/reject`, `bp.approve` + step-up, reason): the voucher stays as
   it is. By its own requester the request is `withdrawn` (T23 option (a), as adjustments).
4. **Expiry [72 h]** (Spec §6, Appendix A): a request still pending 72 h after `requested_at` is
   stored `expired` by `system` at that instant when read or decided; deciding it then answers 409
   `ADJUSTMENT_EXPIRED`. Rejected, withdrawn and expired requests free the voucher for a new request.
5. **Reads** (`bp.read`): `GET /vouchers?user_id=&before=` (a user's vouchers, newest first, 50 a
   page), `GET /vouchers/{id}` and `GET /vouchers/by-code/{code}` (code read as a scan reads it;
   with every stored scan, oldest first, including staff id, device and bill; voucher and scan
   codes whole only with `bp.adjust`, otherwise all but the last 4 characters are `*`), `GET
   /rewards?vendor_id=&after=` (snapshots by `reward_id`, 50 a page), `GET
   /vendors/{vendorID}/staff` (active first), `GET /voucher-refunds?status=&user_id=&voucher_id=
   &limit=` and `GET /voucher-refunds/{id}` (expire stale requests first, as adjustments).
6. **Dashboard** (`web/`, lazy routes, Lao + English): Vouchers page (code/id lookup, a user's
   vouchers, the refund queue with status tabs, Pending first), voucher page (facts, scans, its
   refund requests with Approve / Reject / Withdraw, "Request refund" for `bp.adjust` while issued
   and no open request), Rewards page (vendor filter, paging), vendor page (staff list + rewards).

### Assumed, to confirm
- **Spendable at once** (product owner): Spec §2.2 step 2 locks [24 h] only cancelled and expired
  vouchers' points (to match a late offline scan); a refused voucher was presented and refused, and
  its code is closed by the same transaction, so no late scan can be paid. Step 1 (write-off first)
  applies to every refund.
- **Own table, not an `adjustment_requests` row** (tech lead + product owner): Spec §6/B.1 says each
  request is an `adjustment_requests` row, but that table has no `kind` (B.1 gap), its threshold
  sums would count refunds, its `entry_id` must be set when approved (a refund fully absorbed by a
  write-off has none) and `v_admin_entries` / `unapproved_admin_change` read it. Migration 00064
  adds `voucher_refusal_requests` with the same lifecycle and CHECKs; it can fold into a `kind`
  column later.
- **Permissions as adjustments** (product owner): request `bp.adjust`; approve and reject (also the
  requester's withdraw) `bp.approve` + step-up.
- **Error codes reused** (tech lead): `NOT_FOUND`, `ALREADY_DECIDED`, `ADJUSTMENT_EXPIRED`,
  `SAME_APPROVER` as adjustments (clients already branch on them); new `REFUND_ALREADY_REQUESTED`.
- **A voucher past `expires_at` the expiry job has not closed yet can still be requested and
  approved** (product owner): the shop refused it while valid; whichever of expiry and approval
  runs first refunds it, once.
- **History text** "Voucher refunded: the shop refused it" (product owner; the app translates).
- **[proposal] Voucher codes masked without `bp.adjust`** (tech lead, security; replaces "staff see
  open vouchers' codes with `bp.read`"): a live code works like cash at the shop, so `bp.read` alone
  sees `******` + the last 4 characters (enough to match a code a user or vendor reads out) on the
  voucher, its scans and a user's list; `bp.adjust` (support, who ask for refunds and talk to the
  vendor) sees the whole code. The conservative choice; the owners may widen or narrow it.

## Design
- **Where:** request lifecycle in `adjust` (`refusal.go`, `handler/refusals.go`,
  `pgrepo/refusal.go`; edge adjust → ledger exists); voucher refusal and reads in `ledger`
  (`voucher_staff.go`: `Service.RefuseVoucher`, `RefusableVoucher`, `VoucherDesk`;
  `pgrepo/voucher_staff.go`: `WithVoucherTx`, read queries; `handler/staff_vouchers.go`). Routes
  mounted in `internal/server/staff`. No new import edge.
- **Migration 00064** `voucher_refusal_requests`: CHECKs second person, withdrawn by requester,
  expired by system, decided ⇔ decision fields, `refund_entry_id` only when approved; unique
  partial index on `voucher_id` where pending or approved. `db/roles.sql`: `points_admin` SELECT,
  INSERT, UPDATE (no DELETE).
- **Contract:** `contracts/http/admin.openapi.json` (+ `docs/openapi.json`): 9 operations, schemas
  `Voucher`, `VoucherStatus`, `VoucherScan`, `VoucherDetail`, `StaffVoucherPage`, `Reward`,
  `RewardPage`, `VendorStaff`, `VoucherRefund`; every operation documents its 429.

## Money and security check
- Append-only ledger: the refund is a new entry; the voucher closes once (00014 trigger) and the
  rule key is unique, so a second refund (expiry, cancel, another approval) cannot be written.
- Never below 0: a refund is a credit; the write-off pay-down never moves a balance down.
- Idempotent: retried approval returns the stored decision; a second request is refused by the
  partial unique index (insert `ON CONFLICT DO NOTHING`).
- One transaction: request decision, audit row, voucher close, recovery and refund entry (and the
  funder shadow's moves when on) commit together (`ledger/pgrepo.WithVoucherTx` in adjust's tx).
- Who: the actor is the staff token's `sub`; two people; step-up on decisions; per-user rate limit.

## Areas of concern
- Request lock is taken before wallet → voucher; no other path locks a refusal request, so no cycle.
- A request can stay pending after the voucher closed by another path; approval then answers
  `VOUCHER_CLOSED` and staff reject it (the screen says so).

## Open questions carried from intent.md
Both answered above as **assumed, to confirm**.
