# Voucher expiry

`/expire-vouchers` (`cmd/expire-vouchers`, intent 0034) closes every `issued` voucher whose
`expires_at` ([30 days] after issue) has passed, and gives its points back (Spec §2.2):

- one transaction per voucher: wallet lock, then voucher lock, then the refund and the close (the
  lock order every voucher write keeps);
- the refund first pays down the user's open fraud write-off (`write_off_recoveries`), the rest is
  one `refund` entry with `rule_key` `voucher:{id}:refund:{user}:1`, **locked [24 h]** (so a late
  offline scan can still be matched in Phase 1b), reversing the voucher's spend entry;
- the voucher becomes `expired` with `closed_at` and `refund_entry_id`;
- a voucher redeemed or cancelled between the list and the lock is skipped.

There is **no dry run**: the job only gives points back. A scan of an expired voucher is already
refused (`voucher_closed`) before the job runs, so a late run never lets an expired voucher through;
it only delays the refund. At most `VOUCHER_EXPIRY_MAX` [5000] vouchers per run; the next run
continues. A rerun writes nothing for a closed voucher.

Logs one `voucher expiry` line: `expired`, `voucher_points` (the closed vouchers' cost; refunds may
be smaller when a write-off took part), `skipped`.

## Command (deployed image)

```bash
docker run --rm -e DATABASE_URL="$DATABASE_URL" <image> /expire-vouchers
```

From source: `DATABASE_URL=… go run ./cmd/expire-vouchers`. Compose:
`docker compose -f docker/compose.yaml run --rm expire-vouchers`.

## Schedule

UAT CronJob `points-expire-vouchers`, hourly at :15 (Asia/Vientiane), `concurrencyPolicy: Forbid`.
Production: not scheduled yet (the release adds it with the other CronJobs).

## When it fails

Exit 1 with `voucher expiry: voucher <id>: …`. Every voucher before it is fully closed; the failed
one is untouched (its transaction rolled back). Fix the cause (usually `SERVICE_BUSY` under load:
rerun) and run it again. A voucher that fails every run: check `cmd/reconcile` for the user and
read the error; do not close it by hand.
