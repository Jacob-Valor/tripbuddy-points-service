# Month close

`/close` (`cmd/close`, intent 0031, ledger option C design §6 "Month close") writes the closing
balance of every account at the end of one Lao month to `period_closes`, once. Each row carries a
sha256 chained over every row before it, so a stored close cannot be changed without the chain
showing it, and every number is recomputed from `point_entries`, so a changed number shows even if
someone rewrote the whole chain. Nothing is ever updated or deleted (trigger on `period_closes`;
`points_report` has no UPDATE or DELETE grant).

## Schedule

| What | Value |
|---|---|
| When | the 1st of each month, [02:30] Lao time, after the report (`points-close` CronJob, uat only for now) |
| Runs as | `points_report` (`REPORT_DATABASE_URL`): reads `point_entries` and `wallets`; appends `period_closes` |
| Month | previous Lao month; `CLOSE_MONTH=YYYY-MM` for another finished month. Refused until [15 min] after the month ends in Lao time (an entry's `created_at` is taken before it commits) |
| Order | months close in order, no gaps: once a month is stored, only the month right after the last closed one can be closed. Before appending, the job re-checks the hash of every stored row; a rewritten earlier month stops it (exit 1) |
| Again | a month already closed is verified, never rewritten; `CLOSE_VERIFY=true` only verifies (exit 1 when the month is not closed) |
| Exit 1 | P1: a stored row differs from its chain hash or from the ledger; funder accounts do not add up to the wallets; month not finished; or the job could not run |

Production CronJob: for the lead to add to k8s/prod after UAT runs a close: the same `points-close` CronJob as in `k8s/uat/manifests.yaml` (snippet in PR #55). Agents do
not change production manifests (AGENTS.md).

A missed month (the job did not run, or exited 1 and was fixed): the next scheduled run is refused
(`2026-10 is the last closed month, the next to close is 2026-11`). Close the missed month by hand
with `CLOSE_MONTH=<missed month>`, then each month after it in order; the CronJob carries on from
there. The first close ever may be any finished month.

Run by hand: `docker compose -f docker/compose.yaml run --rm -e CLOSE_MONTH=2026-11 close` (add
`-e CLOSE_VERIFY=true` to verify), or from source `REPORT_DATABASE_URL=… go run ./cmd/close`.

## What is closed

Every line is computed from the entries with `created_at` before the month end (1st of the next
month, 00:00 Lao time), so it is the same whenever it is recomputed:

| Account | Closing |
|---|---|
| `entries:<type>` | sum of `amount` of every entry of that type since the start (A's end totals; debits negative); one line per type present |
| `wallets:total` | sum of all entries: every wallet at the month end (`wallets` is a cache with no history, so the ledger stands in for it; `cmd/reconcile` keeps the two equal) |
| `users:<funder>` | what every user's funder accounts held for that funder (`users:tripbuddy`, `users:sponsor:<sid>`): each user's entries replayed with the earn trail (below), spend rule v1; funders with nothing left have no line |

The close refuses (exit 1) when the `users:*` lines do not add up to `wallets:total` (M4/M5 at the
month end). `funder_accounts` (the live shadow, intent 0028) is not read: it holds today, not the
month end. Budget, sponsor and end accounts (`point_accounts`) join the close once they hold
balances (account slices, design step 3); the account CHECK already allows their keys.

## The hash (for an auditor)

Rows are chained in this order: `month` ascending, then `account` by bytes (`COLLATE "C"`). For each
row, with `prev` the `sha256` of the row before (64 zeros for the first row ever):

```
sha256 = lower-case hex sha256 of the bytes  <prev> SP <YYYY-MM> SP <account> SP <closing> LF
```

`closing` is a decimal integer with a leading `-` when negative. Recompute the whole chain (Linux
`sha256sum`; on macOS use `shasum -a 256` instead):

```sh
psql "$REPORT_DATABASE_URL" -At -F ' ' -c \
  "SELECT to_char(month, 'YYYY-MM'), account, closing, sha256 FROM period_closes ORDER BY month, account COLLATE \"C\"" |
while read -r month account closing stored; do
  prev=$(printf '%s %s %s %s\n' "${prev:-$(printf '%064d' 0)}" "$month" "$account" "$closing" | sha256sum | cut -d' ' -f1)
  [ "$prev" = "$stored" ] || echo "MISMATCH $month $account"
done
```

Example: the first row `2026-11 entries:earn 150` hashes to
`67f707515000e0830aa750ff0b6ca2754d505e6b06b85a62e963ec1cb04bc012`; a second row
`2026-11 entries:spend -60` to `6ac61b595b95b5ccb5b6ace5fc9be0966d4556825a04966e6732e85fe912027c`
(`TestChainHashIsTheDocumentedRecipe`). The month's hash to sign off is its last row's `sha256`
(logged as `sha256` by the job).

## Earn trail

`ledger.RuleVersion.EarnTrail` replays one user's entries in write order and says, for each debit,
which credit entries paid it: a spend takes spendable points in the spend rule's order (v1 sponsor
first, v2 oldest day first; all points in that order when the spendable ones fall short, because A
already decided), any other debit takes its own funder first; inside one funder and Lao day the
oldest entry pays first. A part no credit held is `Short` (never while the ledger keeps money rule
2). It is the same order as the funder-accounts shadow, per entry instead of per day. No endpoint
serves it yet (sponsor statements, design §7, are the first reader); the close sums what each credit
still holds.

## On exit 1

1. Read the error: it names each row (`YYYY-MM account`) and says `stored hash differs from the
   chain` or `stored X, ledger Y`.
2. A hash difference with matching numbers: a row was rewritten outside the job (the trigger was
   disabled). A number difference: either a stored row was changed, or an entry was written with a
   `created_at` inside the closed month after the close (a back-dated insert). Compare with the
   month's `report_runs` closing and `audit_log`. Escalate to the tech lead and Finance; never
   "fix" a close by editing it.
3. `months close in order with no gap`: a month was missed; see "A missed month" above.
4. `funder accounts hold X, wallets Y`: some user's debits exceeded what their credits held, or a
   user has entries but no wallet row. Run `cmd/reconcile`; it is a money bug.
5. `has not ended`: the job ran early or `CLOSE_MONTH` names the current month; re-run later.
