# Founding Creator guarantee lines

`/guarantee` (`cmd/guarantee`, intent 0044 Part 2) decides, once per creator and month, whether a
Founding Creator's month is topped up to [150,000] LAK. It runs after the creator cash month close
(`ops/creator-close.md`) and writes one `guarantee_lines` row per creator for whom the month is a
guarantee month. It writes no money: a `pending` line becomes a `guarantee_topup` row only when
staff approve it.

## Who gets a line

A creator's guarantee months are the first [6] full Lao calendar months inside the founding window
(`founding_from` to `founding_until`) of the eligibility snapshot in force on the month's last day.
The half launch month does not count: a creator invited by the 17 December 2026 launch has January
to June 2027. A creator whose invite was revoked before the month's last day has no line for it.

Each line gets the first outcome that applies (all final except `pending`):

| Outcome | When |
|---|---|
| `guarantee_off` | kill switch `creator.guarantee` is off when the job runs |
| `not_eligible` | the basis was not `founding` on some Lao day of the month, or the creator is banned when the job runs |
| `too_few_posts` | fewer than [8] eligible posts: posted on a Lao day of the month, with a `counted` day whose latest count is > 0 |
| `earned_enough` | earned ≥ [150,000] LAK: the month's F (`creator_month_lines.final_lak`, 0 without a line) plus the `hold_release` rows already written for that month's hold |
| `pending` | `topup_lak` = 150,000 − earned, waiting for a staff approve or exclude |

`payout_ready` is not read: the payout batch holds the top-up until the identity check passes.

**Turn `creator.guarantee` on before the run of the first month that should pay.** A run while it is
off writes `guarantee_off` lines, and those months are never topped up later.

## Schedule

| What | Value |
|---|---|
| When | the 15th of each month, hourly 03:00-06:00 Lao time, after `points-creator-close` (02:00) |
| Runs as | `points_app` (`DATABASE_URL`) |
| Month | previous Lao month; `GUARANTEE_MONTH=YYYY-MM` for another one |
| Settings | `CREATOR_LAUNCH_DAY` (required, the same date as `points-api`) |
| Again | a re-run writes only the lines that are missing and exits 0; `existing` in the log counts the others |
| Exit 1 | the month is not closed yet (`not yet`, the next hour runs it again); the month ends before `CREATOR_LAUNCH_DAY`; a setting is missing; the database failed. A failure stops the run: the lines already committed stay, the next run writes the rest |

Each creator's line is its own transaction: the job locks the creator's `creators` row (in
`user_id` byte order), then reads the snapshots, the ban, the posts and the earnings, then inserts.
A hold release (intent 0045) takes the same lock, so either the release sees the line and is netted
or the line counts the release in earned: the creator never gets both the top-up and the full hold.

The image carries `/guarantee`. CronJob `points-guarantee` (`k8s/uat/manifests.yaml`, UAT only)
ships with `suspend: true`, like `points-creator-close`; the lead unsuspends both together. The
lead adds it to `k8s/prod` after UAT has run a month.

Run by hand from source:

```sh
DATABASE_URL=… CREATOR_LAUNCH_DAY=2026-12-17 GUARANTEE_MONTH=2027-01 go run ./cmd/guarantee
```

The log line `guarantee lines` shows the month, whether the switch was on, the lines written per
outcome and `existing`.

## Hold releases while a line is pending

A hold release for a creator and month with a `pending` line is refused with 409
`GUARANTEE_PENDING` and writes nothing. Approve or exclude the line first. After an approval with
top-up T, a release of hold H pays H − min(H, T); when that is 0 no row is written and the approved
request is the record.

## A failed or missed run

Fix the cause and run again with `GUARANTEE_MONTH=<month>`. Until a month's lines exist, its hold
releases are paid in full (no line), as intent 0042 says.
