# Spec: Inbound payload retention and the history index (from intent.md 2026-11-26)
Status: draft. Skills applied: none.

## Requirements
1. `inbound_events.payload` may be NULL. Rolling the migration back refuses while any payload is
   NULL (the bodies cannot be restored), instead of deleting rows.
2. A job sets `payload` to NULL for events with `received_at` older than
   `INBOUND_PAYLOAD_RETENTION` (default `2160h` = [90 days]; must be > 0). It keeps `event_id`,
   `type`, `payload_sha256`, `result`, `received_at`.
3. The job works in batches of [5,000] rows, each its own transaction, until none is left, and is
   idempotent.
4. A duplicate delivery whose payload was pruned gets its stored result (`Duplicate = true`), and
   a reused `event_id` with a different body is still refused.
5. `UserEntries` has an index on `(user_id, id DESC)`.

## Design
- Migration `00011_inbound_retention_history_index.sql`: `payload DROP NOT NULL`;
  `point_entries_user_id_desc_idx (user_id, id DESC)`; `inbound_events_payload_kept_idx
  (received_at) WHERE payload IS NOT NULL`. The existing `inbound_events_received_idx` (00005,
  for the monitor) also covers pruned rows, so each daily batch would step over every row already
  pruned, a scan that grows forever; the partial index holds only rows still to prune.
- Query `PruneInboundPayloads` (`db/queries/ledger.sql`): `UPDATE … SET payload = NULL WHERE
  event_id IN (SELECT … WHERE payload IS NOT NULL AND received_at < $before ORDER BY received_at
  LIMIT $n FOR UPDATE SKIP LOCKED)`.
- `internal/ledger.PruneInboundPayloads` loops batches through a narrow `PayloadPruner` port;
  `pgrepo.Repo` implements it.
- `cmd/retention`, config `config.LoadRetention` (`DATABASE_URL`, `INBOUND_PAYLOAD_RETENTION`),
  pool profile `pgutil.Retention` (1 connection, 60 s statement timeout).
- CronJob `points-retention` in `k8s/uat` and `k8s/prod`, daily 04:00 Asia/Vientiane. Runbook
  `ops/retention.md`.

## Money and security check
- Duplicates: dedupe reads only `result` and `payload_sha256` (`GetInboundEvent`); rows are never
  deleted, so `ON CONFLICT (event_id) DO NOTHING` still catches every retry. Proven by
  `TestDuplicateAfterPruneReplaysStoredResult`.
- `post_decisions` and the per-day post count never read the payload.
- Role: `points_app` already has UPDATE on `inbound_events` (`db/roles.sql`); no new grant.
- The ledger and wallets are untouched.

## Areas of concern
Events received before migration 00003 have no `payload_sha256`; after pruning, a reused id with a
different body is answered as a duplicate (same as before pruning, since the hash check is skipped
when the hash is NULL).

## Open questions carried from intent.md
None.
