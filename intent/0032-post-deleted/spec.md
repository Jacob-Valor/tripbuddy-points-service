# Spec: `post.deleted` take-back (from intent.md 2026-12-08)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §3.1), write-intent.

## Requirements
1. `POST /internal/v1/events` accepts type `post.deleted` with `data.post_id`, `data.user_id`
   (both required, non-empty); envelope, HMAC (`EVENTS_SECRET`), `occurred_at` window [5 min] /
   [7 days], `event_id` dedupe and responses as `post.created` (`docs/events.md` §3–§5). Bad data
   → 422 `VALIDATION_ERROR`, nothing stored.
2. Under the wallet lock the service finds the post's earn entry (`rule_key`
   `post:{post_id}:earn:{user_id}:1`).
3. No entry → outcome `not_earned`, amount 0. If no `post_decisions` row exists for (user, post),
   one is written (`qualified = false`, outcome `post_deleted`, this `event_id`), so a later
   `post.created` gets `already_processed` and earns nothing. An existing decision is kept.
4. Entry already taken back (a `take_back` entry with `reverses_entry_id` = it, or a
   `fraud_write_offs` row whose source is this post's take-back `rule_key`) → `already_processed`,
   nothing moves (money rule 3).
5. `occurred_at` at or after the entry's `spendable_after` (deleted after [7 × 24 h] lock) →
   `unlocked`, nothing moves (Spec §3.1 "within [7] days").
6. Otherwise `Service.PostEntry` writes one `take_back`: amount −(earned amount), `rule_key`
   `post:{post_id}:take_back:{user_id}:1` (Spec B.1 format), `reverses_entry_id` = the earn entry,
   `funded_by` = the earn entry's, `source_type` `post`, `source_id` the post, `reason`
   `PostDeleted`, `action_day` the Lao day of `occurred_at`, no category, no lock. The balance
   never goes below 0: the part it no longer holds becomes one `fraud_write_offs` row (source =
   the take-back `rule_key`); clamped to nothing → no entry (money rule 2). The take-back does not
   move `last_activity_at` (rule 9).
7. Outcome `taken_back`: `amount` = what was taken (≤ 0, signed), `written_off` = the write-off
   (omitted when 0), `entry_id` when an entry was written, `rule_key`, `action_day`.
8. A ban, `can_earn = false` or an earn kill switch does not stop the take-back.
9. With `ledger.funder_shadow` on, the shadow takes the amount from the reversed entry's own
   (funder, Lao day) account first, then that funder's other days oldest first, then the other
   funders in spend order; locked points included, clamped at what exists, a shortfall to
   `funder_shadow_gaps` (`applyShadow` via `PostEntry`, `TakeFirst` with the entry's day; intent
   0028 req. 5). Off: no funder account is written.
10. None of the reversed entry's points count as locked any more: locked = earn/refund amount −
    take_backs reversing it − the write-off of its take-back (source = its take-back `rule_key`,
    `{source_type}:{source_id}:take_back:{user_id}:1`), floored at 0, in both the wallet view
    (`WalletWithLocked`) and the monthly report (`ReportMovement` closing locked). Example: earn
    10, staff −7, take-back −3 + write-off 7, staff +20 → balance 20, locked 0, spendable 20. A
    partial take-back without a write-off (a later edit) still leaves the rest locked.

## Design
- Event: `post.deleted` v1, schema `contracts/events/post.deleted.v1.schema.json`, vectors
  `contracts/events/vectors/post.deleted.*.json`; `docs/events.md` §4–§6. `EventResult` gains
  `written_off` (optional integer); outcomes `taken_back`, `not_earned`, `unlocked` added to the
  OpenAPI enum (`contracts/http/api.openapi.json`, `make openapi`). Additive: no version bump.
- `internal/ledger/post_deleted.go`: `PostDeleted`, `preparePostDeleted`, `applyPostDeleted`,
  `decideDeleted`; registered in `eventTypes`. `earn.PostTakeBackRuleKey`.
- Port: `Tx.EarnToTakeBack(earnKey, takeBackKey) (Earned, ok, err)` (with the entry's
  `action_day`); `NewEntry.ReversesEntryID`, `NewEntry.ReversesDay`; `RuleVersion.TakeFirst`
  gains the day account to take first.
- Queries: `db/queries/ledger.sql` `InsertEntry` also writes `reverses_entry_id`; new
  `EarnToTakeBack`; `WalletWithLocked` and `db/queries/report.sql` `ReportMovement` subtract the
  take-back's write-off from locked. No migration, no new kill-switch key, no new staff route.
  Grants: `points_app` and `points_report` already read `fraud_write_offs`; `points_admin` gains
  SELECT on it for the staff wallet view (read only).

## Money and security check
- Rule 1 append-only: a new `take_back` row referencing the original; nothing updated.
- Rule 2 never below 0: `PostEntry` clamps at the locked wallet balance; rest to
  `fraud_write_offs` once (a retry finds it by source). Wallet CHECK `balance >= 0` stays.
- Rule 3 unique `rule_key`: one take-back key per post; `event_id` dedupe first; then
  `EarnToTakeBack` (entry or write-off) under the wallet lock; `PostEntry`'s `PriorPosting` too.
- Rule 4 one transaction: event row, wallet lock, lookup, entry or write-off, wallet, shadow,
  decision, stored result.
- Rule 5 integers; rule 6 Lao day of `occurred_at` for `action_day`, times stored UTC.
- Who can trigger it: only the backend relay holding `EVENTS_SECRET` (signed, nonce, timestamp).
  Logged as every event (`event` line with outcome and amount); the raw body kept in
  `inbound_events` until retention.

## Areas of concern
- Deleted after unlock keeps points (owner, Spec §3.1).
- Out-of-order delete decides the post as not qualified, so it does not count toward the day's
  brackets (owner, Business §3 "deleted posts still count").
- Partial (edit) take-back and its `seq` (tech lead; out of scope).

## Open questions carried from intent.md
See intent.md "Open questions" (unlock rule, out-of-order bracket count, sponsor refund default,
spend rule default, partial take-back).
