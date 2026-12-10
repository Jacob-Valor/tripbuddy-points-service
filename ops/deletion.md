# Account deletion forfeit

`/deletion` (`cmd/deletion`, intent 0053) applies Spec §3.2 "User deletes the account": a [30-day]
grace period to undo, then the points are lost. tripbuddy-backend sends `user.deletion_requested`
when the user asks (its `occurred_at` starts the grace) and `user.deletion_cancelled` when the user
undoes it (`docs/events.md` §6). While a request stands the user earns nothing (outcome
`deletion_pending`) and the voucher spend must refuse them (`ledger.Service.SpendRefusal`).

For each user whose request is still pending and older than `DELETION_GRACE_DAYS` and whose wallet
holds points (by `user_id`), the job opens one transaction, locks the wallet, re-reads the deletion
row and skips the user when it was cancelled or replaced by a newer request since the read. Otherwise
it posts `-balance` (the **whole** balance, locked points included: nothing unlocks for a deleted
account) through `Service.PostEntry`: entry type `expiry`, `source_type` `deletion`, `source_id` the
request's version, `rule_key` `deletion:{version}:expiry:{user}:{seq}` (`seq` = earlier forfeits of
the same request + 1, Spec B.1). The forfeit does not move `last_activity_at`. With
`ledger.funder_shadow` on, the same transaction empties the user's funder accounts into
`end:expired`. The report and the month close count it with expiry (same type). The pull feed
shows it as `points.expired` with `source_type` `deletion` (`docs/events.md` §8): the backend
words it by `source_type`, never as an inactivity expiry ([proposal] in intent 0053 spec.md).

**Dry run by default.** Without `DELETION_APPLY=true` it writes nothing and logs what an applied run
would do (`due_users`, `due_points`). Before reading candidates it runs the wallet-vs-ledger check;
any mismatch refuses the run (exit 1, `deletion refused`).

Running it again the same day changes nothing (forfeited balances are 0). It logs one `deletion`
line: `apply`, `cutoff` (requests before it are due), `due_users`, `due_points`,
`forfeited_users`, `forfeited_points`, `skipped_changed`, `skipped_empty`, `vouchers_cancelled`, `capped`.

**Open vouchers (intent 0058).** In the same transaction, before the forfeit, every `issued`
voucher of the user is cancelled (`cancel_reason` `user_deleted`) and refunded, spendable at once,
so the forfeit takes those points too and nothing stays redeemable. A user whose points are all in
vouchers (balance 0) is therefore still a candidate. A dry run cancels nothing; its `due_points`
adds the points in open vouchers to the balances (an upper bound: a refund pays down an open fraud
write-off first, so the applied run may forfeit less).

## Command (deployed image)

```bash
docker run --rm \
  -e DATABASE_URL="postgres://points_app:<password>@<host>:5432/points?sslmode=require" \
  -e DELETION_APPLY=false \
  --entrypoint /deletion registry.digitalocean.com/paperplane/tripbuddy-points-service:<tag>
```

Locally: `docker compose -f docker/compose.yaml run --rm deletion` (add `-e DELETION_APPLY=true` to
write), or `go run ./cmd/deletion`.

## Schedule and settings

| What | Value |
|---|---|
| When | daily 04:45 Lao time, after the 03:00 reconcile and the 04:30 expiry; CronJob `points-deletion` in `k8s/uat` only, dry run. Production waits for intent 0053's open items |
| Runs as | `points_app` (`DATABASE_URL`) |
| `DELETION_APPLY` | `false` (default): dry run. `true`: write |
| `DELETION_GRACE_DAYS` | [30] (Spec Appendix A), 1..365. The grace is counted in whole 24-hour days from the request instant |
| `DELETION_MAX_USERS` | 5000 per run, > 0. When reached, `capped=true` and a warning; the next run continues |
| On failure | `backoffLimit: 0`: no retry. One transaction per user; rerunning is safe |
| Owner | backend on-call; finance reads `forfeited_points` |

## Not done here

- **Open vouchers** are cancelled after the grace too (Spec §3.2); that belongs to the voucher
  spend (another 1a branch). It should use the same cutoff (`ledger.DeletionCutoff`) and run in this
  job's per-user transaction or its own job; see intent 0053 `plan.md`.
- **Creator earnings** of a deleted creator are paid by the creator payout (intent 0043,
  `ops/payout.md`), not by this job. Once the deletion is final (`DELETION_GRACE_DAYS` after the
  request), a batch pays a creator owed at least [20,000 LAK] (`PAYOUT_DELETION_MINIMUM_LAK`, Spec
  §3.2) even under the [100,000 LAK] minimum; below that the creator is left out
  (`deleted_below_minimum`).
- **Anonymising** the ledger rows (Spec §7, "Deleted accounts") is `user.deleted`, still planned.

## When it fails

1. `deletion refused: wallets disagree with the ledger`: follow `ops/reconcile.md` first.
2. `user <id>: ...` with a database error: earlier users are done. Timeout: rerun. Anything else:
   page the tech lead (money path).
3. `config:` error: fix the CronJob env.

## Undo

Nothing is deleted. A forfeit that should not have happened (a cancel that arrived late) is
corrected with a staff adjustment (`admin` credit, two approvers above [1,000] points).
