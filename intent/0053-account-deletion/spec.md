# Spec: Account deletion with a 30-day grace (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules, write-intent (repo, as files).

## Requirements
1. `POST /internal/v1/events` accepts `user.deletion_requested` and `user.deletion_cancelled`,
   shaped like `user.banned` (`user_id`, `version` ≥ 1); same dedupe and `occurred_at` window.
2. Version guard (T37) on one row per user in `account_deletions`; a request stores
   `requested_at = occurred_at`; a cancel clears it. Lower or equal version → `stale_version`.
3. While pending, every earn answers `deletion_pending` (after `not_eligible`, before the age
   check): decided, no entry, never paid later. The voucher spend refuses through
   `ledger.Service.SpendRefusal`.
4. `cmd/deletion`: for each pending request with `requested_at` before now − `DELETION_GRACE_DAYS`
   [30] whose wallet holds points: one transaction, wallet lock, re-read the request (skip when
   cancelled, replaced or not yet due), post `-balance` (locked points included) with type `expiry`,
   `source_type` `deletion`, `source_id` = request version, `rule_key`
   `deletion:{version}:expiry:{user}:{seq}`, funded `tripbuddy`. `last_activity_at` unchanged.
5. Dry run unless `DELETION_APPLY=true`; refuses while wallets disagree with the ledger;
   `DELETION_MAX_USERS` [5000] per run; one summary log line; rerunning is a no-op.
6. With `ledger.funder_shadow` on, the forfeit empties the user's funder accounts into
   `end:expired` and both reconciles stay clean.
7. Expose for the voucher branch: `ledger.DeletionCutoff(now, grace)` and the table
   `account_deletions (pending, requested_at)`.

## Design
- Migration `00058_deletion_test_group.sql` (shared with intent 0054): `account_deletions`
  (CHECK `pending = (requested_at IS NOT NULL)`, partial index on `requested_at WHERE pending`), the
  `campaign_decisions` outcome CHECK with `deletion_pending` and `test_group`. Grants to `points_app`.
- Queries `UpsertAccountDeletion`, `AccountDeletion`, `DeletionsDue`, `CountDeletionForfeits`;
  `CountUserExpiries` now counts only `source_type = 'wallet'` so a forfeit never shifts the expiry seq.
- `internal/ledger/deletion.go` (`Deleter`, `DeletionRun`), `cmd/deletion`, config
  `LoadDeletion`, pool profile `pgutil.Deletion`, CronJob `points-deletion` (UAT, dry run, 04:45).

## Money and security check
Append-only (one `expiry` entry), unique `rule_key` per request and seq, one transaction per user
with the wallet lock, balance to exactly 0, never below. `TakeFirst` draws the funder accounts
including locked slices, so the shadow matches the wallet. Only the signed relay sends the events;
the job runs as `points_app`.

## Areas of concern
- **Entry type `expiry` with `source_type` `deletion`** (no new type, no CHECK change; reports and
  the month close count it as expired) — assumed, to confirm (Finance).
- **Feed type of the forfeit** — **[proposal]**: it stays `points.expired` in the pull feed, told
  apart by `source_type` `deletion` (`docs/events.md` §6, §8), so the backend must not tell a
  deleted user their points "expired". A distinct `points.forfeited` is deferred: a new value in
  the `points.feed-item.v1` type enum is a contract change that a consumer pinned to v1 may reject,
  so it needs the tripbuddy-backend reader to accept it first (or a `v2`) — to confirm (backend lead).
- **Spend refused during the grace** — assumed, to confirm (Product).
- **Grace = 30 × 24 h from `occurred_at`** — assumed, to confirm (Product).
- **Locked points are forfeited too** (nothing unlocks for a deleted account) — assumed, to confirm (Product).
- **A cancel after the forfeit gives nothing back** (staff adjustment if needed) — assumed, to confirm (Product).
- **Creator earnings ≥ 20,000 LAK paid on deletion**: out of scope, creator cash module (owner: Finance).
- **Open vouchers cancelled after 30 days**: voucher branch (owner: voucher branch engineer).

## Open questions carried from intent.md
See Areas of concern.
