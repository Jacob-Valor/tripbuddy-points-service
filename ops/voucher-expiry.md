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
be smaller when a write-off took part), `skipped`, `failed`; and one `voucher expiry failed` error
line per failed voucher (`voucher_id`, `error`).

## Command (deployed image)

```bash
docker run --rm -e DATABASE_URL="$DATABASE_URL" <image> /expire-vouchers
```

From source: `DATABASE_URL=… go run ./cmd/expire-vouchers`. Compose:
`docker compose -f docker/compose.yaml run --rm expire-vouchers`.

## Schedule

CronJob `points-expire-vouchers` in UAT and production (`k8s/{uat,prod}/manifests.yaml`), hourly
at :15 (Asia/Vientiane), `concurrencyPolicy: Forbid`, `VOUCHER_EXPIRY_MAX` 5000. Production has it
because the production API mounts the issue routes: once reward snapshots arrive there, vouchers
can be issued and must be refunded when they expire.

## When it fails

A voucher whose transaction fails is rolled back and stays `issued`; the run logs it (`voucher
expiry failed`, its `voucher_id` and error), counts it in `failed` and goes on with the next one,
so one bad voucher never holds back the others. At the end the job exits 1 with `voucher expiry: N
voucher(s) failed, first <id>: …` (the CronJob shows a failed Job). Read the error lines: under
load it is usually `SERVICE_BUSY`, and the next hourly run retries it. A voucher that fails every
run: check `cmd/reconcile` for the user and read the error; do not close it by hand. A failure to
list the vouchers, or a stop (SIGTERM), ends the run at once with exit 1; every voucher before it
is fully closed.
