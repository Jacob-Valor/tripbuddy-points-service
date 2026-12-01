# Spec: Adjustment requests expire after 72 h; a requester can withdraw their own (from intent.md 2026-12-01)
Status: draft. Skills applied: ledger-money-rules.

## Requirements
1. **Expiry instant.** A request with status `pending` expires at `requested_at + [72 h]`
   (`adjust.RequestTTL`; Spec Appendix A "Approval request expiry 72 h"). At exactly 72 h it is
   expired; at 72 h − 1 µs it can still be decided.
2. **Stored expiry.** An expired request is stored as status `expired`, `decided_by = 'system'`,
   `decided_at = requested_at + 72 h` (the instant it expired, not when it was noticed),
   `decision_reason = 'not decided within 72 h'`, `entry_id` NULL, with one audit row
   `adjustment.expired` (actor `system`, before = the pending row, after = the expired row) in the
   same transaction as the status change. No ledger entry is ever written for it.
3. **Decision on a stale request.** Approve or reject of a pending request past its expiry stores
   the expiry (requirement 2), **commits it**, then answers 409 `ADJUSTMENT_EXPIRED`. Approve or
   reject of an already `expired` request answers 409 `ADJUSTMENT_EXPIRED` and writes nothing. The
   expiry check comes before the second-person check, so the requester's approve of a stale request
   also answers `ADJUSTMENT_EXPIRED`.
4. **Reads expire first.** `GET /api/v1/admin/adjustments` and `GET /api/v1/admin/adjustments/{id}`
   first expire every stale pending request in one short transaction (one UPDATE, then one audit row
   per expired request), then read. A request is expired once; a second read writes nothing.
5. **Withdraw.** Reject (`POST /api/v1/admin/adjustments/{id}/reject`) by the request's requester is
   a withdrawal: status `withdrawn`, `decided_by` = requester, `decided_at` = now,
   `decision_reason` = the given reason (≥ 5 characters, trimmed), audit `adjustment.withdrawn`,
   200 with message "Adjustment withdrawn". It is never 403. Reject by anyone else is a normal
   rejection (`rejected`, audit `adjustment.rejected`). Decisions #19 / T23 option (a).
6. **Approve stays a second person's.** Approve by the requester of a request that needs a second
   person stays 403 `SAME_APPROVER`.
7. **Closed stays closed.** A `withdrawn` or `rejected` request answers 409 `ALREADY_DECIDED` to
   approve, reject and withdraw; an `approved` one answers `ALREADY_DECIDED` to reject and withdraw
   (approve returns it unchanged, as today).
8. **Sums.** The threshold sums (per user rolling 24 h, per requester Lao day, Spec §6) count only
   `pending` and `approved` requests; `rejected`, `withdrawn` and `expired` are excluded.
9. **Database backstop** (migration 00017): status in (`pending`, `approved`, `rejected`, `expired`,
   `withdrawn`); `adjustment_second_person` becomes `NOT needs_approval OR decided_by IS NULL OR
   decided_by <> requested_by OR status = 'withdrawn'`; a `withdrawn` row has `decided_by =
   requested_by`; an `expired` row has `decided_by = 'system'`. The existing `adjustment_decided`
   and `adjustment_entry` CHECKs keep an expired or withdrawn row decided and without an entry.
10. **Dashboard.** The status tabs, badges and labels (en + lo) show Expired and Withdrawn; the
    requester's Withdraw says "Withdrawn"; a pending request's page shows when it will expire; a
    refused decision refreshes the lists and the request.

## Design
- **Endpoints** (admin contract `contracts/http/admin.openapi.json`, `docs/openapi.json`):
  - `AdjustmentStatus` enum adds `expired`, `withdrawn` (the dashboard's tabs come from it).
  - `POST …/{id}/approve`: 409 `ALREADY_DECIDED`, `ADJUSTMENT_EXPIRED`; 403 `SAME_APPROVER` as today.
  - `POST …/{id}/reject`: unchanged path, permission (`bp.approve`), step-up and body
    (`{"reason"}`); by the requester it withdraws. 409 `ALREADY_DECIDED`, `ADJUSTMENT_EXPIRED`.
    No separate `/withdraw` route: the dashboard already calls reject for Withdraw, the guards
    (permission, step-up, rate limit) and body are identical, and the actor already tells the two
    apart; a second route would duplicate the contract and still need reject to handle the
    requester.
  - `GET …/adjustments`, `GET …/adjustments/{id}`: expire stale requests first (requirement 4).
  - `GET /api/v1/admin/me` `settings.approval_expiry_hours` = 72 (from `adjust.RequestTTL`): the
    settings block is where the dashboard already reads the adjust constants (`max_amount`,
    `min_reason_len`). No env variable: Spec Appendix A gives one value and none existed.
- **Tables:** migration `00017_adjustment_expiry_withdraw.sql` replaces the status and
  second-person CHECKs and adds two (requirement 9). No new table; `points_admin` already has
  SELECT, INSERT, UPDATE on `adjustment_requests` and INSERT on `audit_log` (`db/roles.sql`).
- **Queries** (`db/queries/adjust.sql`): `ExpireAdjustments` (UPDATE … WHERE status = 'pending'
  AND requested_at <= cutoff RETURNING *; decided_at = requested_at + ttl); `AdjustTotals` filters
  `status IN ('pending', 'approved')`.
- **Rules** (`internal/adjust`): `StatusExpired`, `StatusWithdrawn`, `RequestTTL`, `SystemActor`,
  `ExpiredReason`, `Request.ExpiresAt`; `Tx.Expire`; one `decide` helper for Approve and Reject that
  locks the row, applies requirements 3 and 7, and returns `ADJUSTMENT_EXPIRED` only after the
  transaction committed the expiry.
- **Events, jobs:** none. The expiry is lazy (no job, no binary): a request nobody reads or decides
  stays `pending` in the table past 72 h, but no path can act on it before it is expired.

## Money and security check
- Ledger append-only: neither change writes, updates or deletes `point_entries`; the expiry and the
  withdrawal only update `adjustment_requests` (whose CHECK `adjustment_entry` keeps their `entry_id`
  NULL) and append `audit_log`.
- Balance never below 0, unique `rule_key`: unaffected (no entry). An approval racing an expiry is
  serialised by the row lock (`FOR UPDATE` in Approve; the expiry UPDATE re-checks `status =
  'pending'` after a concurrent decision commits), so a request is either approved or expired, never
  both.
- One transaction per write: each expiry, withdrawal and rejection is one transaction with its
  audit row. The "expire then refuse" path commits the expiry and returns the error afterwards.
- Second approver: the requester still cannot approve (service check + CHECK); a withdrawal moves no
  points, so it is not an approval. Only the requester can withdraw (CHECK `decided_by =
  requested_by`).
- Who triggers it: any staff read with `bp.read` may store expiries (as `system`, audited); a
  withdrawal needs `bp.approve` and step-up, like reject. Logged: the audit rows; no new log fields.
- Sums: excluding expired and withdrawn requests cannot let a correction skip the second person:
  they moved no points. An expired request is 72 h old, outside both sum windows anyway.

## Areas of concern
- T23 / Decisions #19 is `open`; this implements option (a). Owners: Product + Finance + Engineering
  lead (see Open questions).
- Reads now write (expiry UPDATE + audit). A read that hits a lock or a failing audit write fails
  as a write would (503 `SERVICE_BUSY`). Accepted: it keeps one mechanism without a job. Tech lead.
- Audit row time for an expiry is when it was stored, while `decided_at` is the expiry instant
  (requirement 2). Finance reads `decided_at` for "when"; the audit row records when the system
  noticed. Tech lead.
- Lao labels ("ໝົດອາຍຸ", "ຖອນແລ້ວ", and the two sentences) need a native speaker's check.

## Open questions carried from intent.md
- T23 / Decisions #19 option (a) must be confirmed by Product, Finance and the Engineering lead
  before merge.
- Withdraw with only `bp.adjust`: not in this change (Product).
