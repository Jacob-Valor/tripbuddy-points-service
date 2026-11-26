# Inbound payload retention

`/retention` (`cmd/retention`, intent 0014) sets `inbound_events.payload` to NULL for events received
more than `INBOUND_PAYLOAD_RETENTION` ago (default `2160h` = [90 days], TechStack §11). It keeps
`event_id`, `type`, `payload_sha256`, `result` and `received_at`, so a late duplicate delivery is
still answered with its stored result, and a reused `event_id` with a different body is still
refused (the hash comparison does not need the body). Nothing in the ledger, wallets or
`post_decisions` reads the payload.

It works in batches of 5,000 rows, each its own short transaction (`FOR UPDATE SKIP LOCKED`), and
loops until a batch comes back short. Then it deletes `request_nonces` rows whose `expires_at` has
passed (signed-call nonces, intent 0015; each lives 10 minutes, so this is at most a day of calls).
Running it again the same day changes nothing. It takes no arguments and exits 0 on success; it
logs one `retention` line with the cutoff and `payloads_pruned`, then one `nonce cleanup` line with
`nonces_deleted`.

## Command (deployed image)

```bash
docker run --rm \
  -e DATABASE_URL="postgres://points_app:<password>@<host>:5432/points?sslmode=require" \
  -e INBOUND_PAYLOAD_RETENTION=2160h \
  --entrypoint /retention registry.digitalocean.com/paperplane/tripbuddy-points-service:<tag>
```

Locally: `docker compose -f docker/compose.yaml run --rm retention`, or `go run ./cmd/retention`.

## Schedule

| What | Value |
|---|---|
| When | daily 04:00 Lao time (21:00 UTC), one hour after reconcile; CronJob `points-retention` in `k8s/uat` and `k8s/prod` |
| Runs as | `points_app` (`DATABASE_URL`): UPDATE on `inbound_events`, DELETE on `request_nonces` (`db/roles.sql`) |
| Setting | `INBOUND_PAYLOAD_RETENTION`, a Go duration > 0 (`2160h`); there is no `d` unit |
| On failure | not a money bug: the CronJob retries twice; if it still fails, look at the error line next working day |
| Owner | backend on-call |

## Disk space

Setting the payload to NULL frees its TOAST space for reuse after autovacuum; the table file does not
shrink. The rows themselves stay (about [100 bytes] each without the body). Deleting old rows would
let an old duplicate pay twice, so this job never deletes. If disk is tight after the first run on a
large table, ask the database owner about `pg_repack`; never `VACUUM FULL` in business hours (it
locks the table against new events).

## When it fails

1. `statement_timeout` or lock timeout: another long transaction holds rows; it is safe to rerun.
2. `config:` error: fix `INBOUND_PAYLOAD_RETENTION` in the CronJob (for example `2160h`, not `90d`).
3. Rolling back migration 00011 refuses while pruned payloads exist. That is on purpose: the bodies
   are gone and NOT NULL cannot come back without losing rows. Roll forward instead.
