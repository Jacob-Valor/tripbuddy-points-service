# Spec: Vouchers meet the account lifecycle (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules. Builds on intents 0034 and 0052-0054.

## Requirements
1. **Issue refusals.** `Vouchers.Issue` reads `SpendRefusal(user, reward.min_age, LaoDay(now))`
   under the wallet lock (replacing its own ban and eligibility reads). Order and codes:
   `user_banned` → 403 `USER_BANNED`, `not_eligible` → 403 `NOT_ELIGIBLE`, `deletion_pending` →
   403 `DELETION_PENDING`, `under_age` → 403 `UNDER_AGE`, `age_unknown` → 403 `AGE_UNKNOWN`. The
   user's own state wins over the reward's limits (stock, vendor limit, points). Nothing is written.
2. **`min_age` 13–18 only.** Points holds only the 13th and 18th birthdays (intent 0052), so
   `reward.upserted` with `min_age` > 18 is refused (422) instead of failing at spend. 14–18 is
   checked against the 18th birthday (intent 0052).
   - **Assumed, to confirm (product owner + backend lead):** no 1a reward needs an age above 18.
3. **Deletion cancels open vouchers.** In `cmd/deletion`'s per-user transaction, after the request
   is re-read under the wallet lock and before the forfeit: each `issued` voucher of the user is
   locked, cancelled with `cancel_reason` `user_deleted`, and refunded through `refundVoucher`
   (write-off pay-down first), spendable at once; the wallet is read again and the forfeit takes
   the whole balance. A dry run cancels nothing. The run log adds `vouchers_cancelled`.
   - **Assumed, to confirm (product owner):** a deleted account's open vouchers are refunded and
     then forfeited, not left usable until they expire.
4. **Candidates.** `DeletionsDue` lists pending deletions past the grace whose balance is > 0
   **or** who hold an open voucher.

## Design
- No new migration: 00014's `cancel_reason` CHECK already has `user_deleted`.
- The deletion transaction is the ledger adapter's `txRepo`, which also implements `VoucherTx`;
  `cancelOpenVouchers` type-asserts it (storage without vouchers has none to cancel).
- Lock order stays wallet → voucher (the forfeit already holds the wallet lock).

## Money and security check
Refunds and the forfeit are one transaction per user, idempotent by rule keys (`voucher:{id}:refund`
and `deletion:{version}:expiry:{user}:{seq}`); a rerun finds no open voucher and an empty wallet.
The funder shadow follows both entries (tested with the shadow on, reconcile clean).

## Areas of concern
- With `EARN_AGE_UNKNOWN=refuse` (production default), a user with no age on file cannot get a
  voucher either (403 `AGE_UNKNOWN`) until the backend has sent `user.age_changed`.
