# Points expiry

`/expire` (`cmd/expire`, intent 0035) applies Spec B.2 "Expiry": every user whose
`wallets.last_activity_at` is [12] months ago or more loses the **whole balance** in one `expiry`
entry. Activity is earn, spend, refund and admin credit (money rule 9); take-backs, admin debits and
expiry itself do not move `last_activity_at`. Months count by **Lao date**: activity on Lao date D
expires on the run of Lao date D + 12 months (`EXPIRY_INACTIVE_MONTHS`); the window end is the same day N months back, clamped to that month's last day (a 29 Feb 2028 run ends at 28 Feb 2027; activity on 29 Feb 2028 expires on 1 Mar 2029), so expiry is never early.

For each candidate (`balance > 0`, `last_activity_at` before the cutoff, by `user_id`) the job opens
one transaction, locks the wallet, re-reads `last_activity_at` and the locked points, and skips the
user when the activity moved since the read or any points are still locked (Spec B.2). Otherwise it
posts `-balance` through `Service.PostEntry` with `rule_key` `wallet:{user}:expiry:{user}:{seq}`
(`seq` = the user's earlier expiries + 1, Spec B.1), `source_type` `wallet`. With the
`ledger.funder_shadow` switch on, the same transaction empties every funder account of the user
(design §6: each funder's points go to `end:expired`). The pull feed shows the entry as
`points.expired`.

**Dry run by default.** Without `EXPIRY_APPLY=true` it writes nothing and logs what an applied run
would try (`due_users`, `due_points`). Before reading candidates it runs the wallet-vs-ledger check
(`cmd/reconcile`'s first check): any mismatch refuses the run (exit 1, `expiry refused`), because the
balance it would expire comes from the wallet.

Running it again the same day changes nothing (expired balances are 0). It logs one `expiry` line:
`apply`, `cutoff` (UTC instant), `window_end_lao`, `due_users`, `due_points`, `expired_users`,
`expired_points`, `skipped_active`, `skipped_locked`, `skipped_empty`, `capped`.

## Command (deployed image)

```bash
docker run --rm \
  -e DATABASE_URL="postgres://points_app:<password>@<host>:5432/points?sslmode=require" \
  -e EXPIRY_APPLY=false \
  --entrypoint /expire registry.digitalocean.com/paperplane/tripbuddy-points-service:<tag>
```

Locally: `docker compose -f docker/compose.yaml run --rm expire` (add `-e EXPIRY_APPLY=true` to
write), or `go run ./cmd/expire`.

## Schedule and settings

| What | Value |
|---|---|
| When | daily 04:30 Lao time (21:30 UTC), after the 03:00 reconcile; CronJob `points-expire` in `k8s/uat` only, dry run. Production waits for intent 0035's open questions and the reminders |
| Runs as | `points_app` (`DATABASE_URL`): it writes entries, wallets and funder accounts as the API does |
| `EXPIRY_APPLY` | `false` (default): dry run. `true`: write |
| `EXPIRY_INACTIVE_MONTHS` | [12] (Spec Appendix A), 1..120 |
| `EXPIRY_MAX_USERS` | 5000 users looked at per run, > 0. When reached, `capped=true` and a warning; the next run continues |
| On failure | `backoffLimit: 0`: no automatic retry. Each user is its own transaction, so a stop leaves earlier users expired and the rest untouched; rerunning is safe |
| Owner | backend on-call; finance reads `expired_points` |

## Before the first applied run

1. Run a dry run and send `due_users` / `due_points` to finance (Spec D.9c shows the outlook).
2. Check the reminders went out [30] and [7] days before (Spec B.2). This service does not send them
   (intent 0035, open question); do not apply until they exist.
3. Run `cmd/reconcile`: it must be clean (the job refuses otherwise).

## When it fails

1. `expiry refused: wallets disagree with the ledger`: follow `ops/reconcile.md` first. Do not
   expire until reconcile is clean.
2. `user <id>: ...` with a database error: the run stopped at that user; earlier users are done.
   Statement or lock timeout: rerun. Anything else: page the tech lead (money path).
3. `config:` error: fix the CronJob env (`EXPIRY_APPLY` must be `true` or `false`).

## Undo

Nothing is deleted. A wrong expiry is corrected with a staff adjustment (`admin` credit, two
approvers above [1,000] points), which also counts as activity.
