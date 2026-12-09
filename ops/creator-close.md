# Creator cash month close

`/creatorclose` (`cmd/creatorclose`, intent 0042 req. 13-18) turns a Lao month's creator cash
estimate into the final amount, once. For every creator with a `counted` day in month M it reads
the highest revision of each day at the day's stored rate (A), caps it (K = min(A, cap)), cuts the
total down to the budget (P), holds what the floor still leaves above the budget (H) and owes the
rest (F = P − H). It writes, in **one** transaction:

| Row | Where |
|---|---|
| one line per creator: A, K, P, H, F, the estimate | `creator_month_lines` |
| one `month_close` row per creator: F − the month's `post_day` rows (any sign, zero allowed), key `month_close:<user>:<YYYY-MM>` | `creator_earnings` |
| one hold per creator with H > 0, for Finance to release or cancel once (intent 0045) | `creator_budget_holds` |
| the run row: budget, cap, rates and floors, floor ratio, factor, the sums, start and finish | `creator_month_closes` |

Nothing is ever updated or deleted (triggers on every table). The run row is "M is closed": a
`creator.views_qualified` for M after it is answered `month_closed` (a later fix is a dispute,
intent 0045), intent 0043 checks it before paying M and intent 0044's `cmd/guarantee` refuses to
run before it.

## Schedule

| What | Value |
|---|---|
| When | the 15th of each month, [02:00] Lao time (19:00 UTC on the 14th), closing the month before. The backend has all of the 14th for corrections |
| Runs as | `points_app` (`DATABASE_URL`) |
| Month | previous Lao month; `CREATOR_CLOSE_MONTH=YYYY-MM` for another one |
| Budget | `CREATOR_MONTHLY_BUDGET_LAK`, whole LAK > 0, **required, no default**: budget X is Finance's (Business:244, open question 1). Set it before each run |
| Rates | `CREATOR_REEL_RATE_LAK_PER_1000` (5000), `CREATOR_REEL_FLOOR_LAK_PER_1000` (3000), `CREATOR_PHOTO_RATE_LAK` (1.25), `CREATOR_PHOTO_FLOOR_LAK` (0.75), `CREATOR_MONTHLY_CAP_LAK` (2000000): the same values and the same check as `cmd/api`. The close uses the floor ratio and the cap; each day keeps the rate it was decided with |
| Again | a month already closed writes nothing and exits 0 (`creator cash month already closed` in the log) |
| Exit 1 | a setting missing or invalid (no budget, a rate ≤ 0, a floor above its rate, more than 4 decimals per unit, two different floor ratios); before 02:00 Lao time on the 15th of M+1; the database could not be reached or the transaction failed. Nothing is written |

The image carries `/creatorclose`. CronJob `points-creator-close` (`k8s/uat/manifests.yaml`, UAT
only, like `points-close`): `0 2 15 * *` Asia/Vientiane, `points_app`, `CREATOR_MONTHLY_BUDGET_LAK`
from `points-secrets`. It ships with `suspend: true` because budget X is not set yet. To start it:
Finance gives X, the lead seals `CREATOR_MONTHLY_BUDGET_LAK` into `points-secrets` and sets
`suspend: false`. The lead adds it to `k8s/prod` after UAT has run a close.

Run by hand from source:

```sh
DATABASE_URL=… CREATOR_MONTHLY_BUDGET_LAK=<X> CREATOR_CLOSE_MONTH=2027-01 go run ./cmd/creatorclose
```

## The math (for Finance)

All amounts are whole LAK, every step rounds down, no floats:

1. **Cap**: K = min(A, cap). The part over the cap (`over_cap_lak` in the app view) is not owed,
   not held and never paid.
2. **Budget**: E = the sum of K. When E ≤ B the factor is 1. Otherwise factor = max(floor ratio,
   B ÷ E), stored as a fraction (`factor_num` / `factor_den`), and P = floor(K × factor). The floor
   ratio is floor ÷ rate (0.6 with the defaults), the same for Reels and photos.
3. **Hold**: when the sum of P is still above B (the factor hit the floor), each creator's
   H = P − floor(P × B ÷ sum of P), so the sum of F never exceeds B.
4. **month_close** = F − the creator's `post_day` rows of M: the creator's rows for M then add up
   to exactly F.

Capping first costs a capped creator up to 800,000 LAK at the floor (floor(2,000,000 × 0.6) =
1,200,000), against HowItWorks' order (cut first, then cap). Which order to use is Finance's call
(open question 3).

## Reading a close

Staff API (`cmd/admin`): `GET /api/v1/admin/creator-cash/closes` and `/closes/{YYYY-MM}` (`bp.report`)
show the run row and its lines; `/creator-cash/holds?state=open` (`bp.report`) the holds;
`/creator-cash/creators/{user_id}?month=YYYY-MM` (`bp.read`) one creator's days, line and holds.

## A failed or missed run

Nothing was written (one transaction). Fix the cause (set the budget, fix a rate) and run again
with `CREATOR_CLOSE_MONTH=<month>`. Until the run row exists, counts for the month are still
accepted as revisions, and the app shows the estimate.
