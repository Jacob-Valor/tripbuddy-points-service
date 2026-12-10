# Creator payout (Finance runbook)

Creators are paid their cash by manual bank transfer from a monthly file, BCEL One first. Every
batch needs two people. Design: `intent/0043-creator-payout/spec.md` and `plan.md`. Staff API routes
under `/api/v1/admin/payouts` (`contracts/http/admin.openapi.json`); the dashboard screens come with
part d of the intent.

| Who | Permission |
|---|---|
| Builder, exporter, recorder | `bp.payout` |
| Approver (never the builder) | `bp.payout` + `bp.approve`, signed in within `STEP_UP_MAX_AGE` |
| Confirmed record of a transfer already made | `bp.payout` + `bp.approve`, fresh sign-in |

## Calendar

Lao dates. The creator cash month M closes on the 15th of M+1 (`ops/creator-close.md`); disputes
close on the [20th]; the monthly batch can be built from the [21st] (`PAYOUT_BUILD_DAY`); creators
are paid by the [25th]. An extra batch can be built any day after the close, only for late
corrections (a creator already paid for M) and failed transfers.

## 1. Build

`GET /payouts/candidates?month=YYYY-MM&kind=monthly` shows the lines a build would write and why
everyone else is left out: `not_payout_ready` (identity check not passed: the cash stays owed),
`held`, `open_line`, `nothing_owed`, `deleted_below_minimum`, `below_minimum` (under [100,000] LAK,
paid anyway after [6] months), `no_bank_account`. `open_disputes` counts creator disputes still open
for M: a warning, not a block. Then `POST /payouts {"month","kind"}`. Answers: `MONTH_NOT_CLOSED`,
`PAYOUT_TOO_EARLY`, `MONTHLY_BATCH_EXISTS`, `NOTHING_TO_PAY`, `PAYOUTS_PAUSED` (kill switch
`payout.all` off), `IDENTITY_UNAVAILABLE` (retry later).

## 2. Approve

A second person reads the batch (`GET /payouts/{id}`) and approves it with the total they saw:
`POST /payouts/{id}/approve {"expected_total_lak": n}`. That number is stored as the approved
total. `BATCH_TOTAL_CHANGED` means the screen is stale. A batch nobody decides in [72 h] expires.
The builder can withdraw it, anyone else can reject it (`POST /payouts/{id}/reject {"reason"}`);
build again to change it. An approved batch is never edited.

## 3. Download the file

`GET /payouts/{id}/export.csv` (fresh sign-in). One file per batch: the first download fixes its
lines, later downloads repeat them, each row with the same `line_no` as in the first file. Each
download leaves out lines cancelled since (a hold or ban, or an account that changed at identity,
another bank or other last 4 digits: `bank_changed`) and lines recorded failed. Rows already
recorded paid carry no account and say "already paid: do not transfer again". Transfer `net_lak` of
each row to its account, with `transfer_note` as the bank reference text.

`EXPORT_TOTAL_MISMATCH`: the file did not add up to the approved total. No file is sent and on-call
is paged (`ops/monitor.md` payout_total_mismatch). Do not transfer anything from an older copy.

## 4. Record each transfer

- Done: `POST /payouts/{id}/lines/{user_id}/paid {"bank_reference"}`. It writes the creator's
  `payout` row. Sending the same reference again changes nothing; another reference answers
  `ALREADY_RECORDED`.
- Bounced or refused: `POST /payouts/{id}/lines/{user_id}/failed {"reason"}`. The amount stays
  owed; build an extra batch for it.
- A transfer that left the bank although the line is failed, cancelled by a hold or bank change, or
  the creator is now held (`CREATOR_HELD`): an approver records it with
  `{"bank_reference", "confirm_reason"}`. If the creator already has a later line in another batch
  that is not in a file yet, it is cancelled (`superseded`); if it is in a file, record that one
  failed first (`LATER_LINE_EXPORTED`).

A batch with no open line left is `closed`. `payout.all` off never blocks a record.

## Tax

`withholding_lak` is 0 and the file pays the gross until Legal and Finance decide Decision #10.
