# Spec: Points expiry after 12 months without activity (from intent.md 2026-12-08)
Status: draft. Skills applied: ledger-money-rules, write-intent.

## Requirements
1. **Who expires.** A user expires when `wallets.balance > 0` and the Lao date of
   `wallets.last_activity_at` is on or before the run's Lao date minus [12] months
   (`EXPIRY_INACTIVE_MONTHS`, Spec Appendix A; Spec B.2 "≥ [12] months ago"; money rule 6). In UTC:
   `last_activity_at < cutoff`, cutoff = Lao midnight starting (window end + 1 day); window end = the
   run's Lao day N months back, clamped to that month's last day (29 Feb 2028 → 28 Feb 2027;
   activity 29 Feb 2028 expires 1 Mar 2029), so expiry is never early.
2. **What expires.** The whole balance, read under the wallet lock (Spec B.2), as one `expiry` entry
   with amount `-balance`, `category` NULL, `funded_by` `tripbuddy`, `source_type` `wallet`,
   `source_id` the user, `rule_key` `wallet:{user}:expiry:{user}:{seq}` where `seq` = the user's
   earlier expiry entries + 1 (Spec B.1 example `wallet:42:expiry:42:1`).
3. **Re-check under the lock** (Spec B.2): skip the user when the balance is already 0, when
   `last_activity_at` differs from the value read when listing, or when locked points (earn/refund
   entries inside `spendable_after`, as `GET /wallet`) are > 0.
4. **Not activity** (money rule 9): the expiry entry does not move `last_activity_at`.
5. **Funder shadow** (intent 0028): with `ledger.funder_shadow` on, the same transaction takes the
   balance from every funder account of the user (each funder's points to `end:expired`, design §6),
   so `cmd/reconcile` stays clean.
6. **Dry run by default**: `EXPIRY_APPLY` must be `true` to write. A dry run logs `due_users` and
   `due_points` and writes nothing.
7. **Refuse on a bad cache**: before reading candidates, the wallet-vs-ledger check (Spec B.2,
   `v_wallet_ledger_mismatch`) must be empty, else exit 1 and write nothing.
8. **Cap**: at most `EXPIRY_MAX_USERS` [5000] users per run; when more are due, `capped=true` and a
   warning; the next run continues.
9. **Idempotent**: a rerun (same day or after a crash) writes nothing more for an expired user.

## Design
- Job `cmd/expire` (wiring only), image entrypoint `/expire`, no arguments. Env: `DATABASE_URL`
  (role `points_app`), `EXPIRY_APPLY` (false), `EXPIRY_INACTIVE_MONTHS` (12, 1..120),
  `EXPIRY_MAX_USERS` (5000, > 0); `config.LoadExpiry`. Pool profile `pgutil.Expire` (one
  connection). Exit 1 on refusal, config error or a stopped run.
- Rules in `internal/ledger/expiry.go`: `ExpiryCutoff`, `ExpiryRuleKey`, `Expirer.Run`; ports
  `ExpiryRepo` (`Repo` + `ExpiryCandidates` + `InExpiryTx`) and `ExpiryTx` (`Tx` + `LockedPoints` +
  `ExpiryCount`). The entry is posted through `Service.PostEntry` (wallet lock, rule_key check,
  balance check, insert, wallet update, shadow).
- Adapter `internal/ledger/pgrepo/expiry.go`; queries `ExpiryCandidates` (keyset by `user_id`,
  batches of 500) and `CountUserExpiries` in `db/queries/ledger.sql`; `LockedPoints` reuses
  `WalletWithLocked` inside the transaction. No migration, no new table, no new switch.
- Events: none sent; the pull feed already maps `expiry` to `points.expired`.
- Deploy: UAT CronJob `points-expire` 04:30 Lao, dry run; compose tool service `expire`; no
  production CronJob. Runbook `ops/expiry.md`.

## Money and security check
- Append only: one new `point_entries` row; nothing updated but the wallet cache and funder accounts.
- Never below 0: amount = −balance read under `FOR UPDATE`; `PostEntry` refuses a debit below 0.
- Unique `rule_key`: `seq` is counted under the wallet lock; the unique index refuses a repeat; a
  zero balance is skipped, so a rerun writes nothing.
- One transaction per user: lock, re-check, entry, wallet, funder accounts.
- Integers only; Lao date for the window; UTC stored.
- Who can trigger: the CronJob or an operator with the `points_app` secret. Logged: one summary line
  (counts and totals, no personal data).

## Areas of concern
- Reminders [30]/[7] days before are required by Spec B.2 and Business §2 but not built here; the
  job must not run with `EXPIRY_APPLY=true` in production until they exist (Product owner).
- Sponsor-funded points that expire: refund or not billed (Finance lead, BD).
- A user banned for a long time expires too (Product owner).
- No index on `wallets.last_activity_at`: the candidate read scans `wallets` once per batch;
  acceptable at today's size (Tech lead; add an index migration if it grows).

## Open questions carried from intent.md
1. Calendar-date window vs to-the-hour. 2. Who sends the reminders and whether expiry waits for them.
3. Sponsor points on expiry. 4. Banned users. 5. Production schedule before launch + 12 months.
