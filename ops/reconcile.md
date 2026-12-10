# Wallet reconcile

`/reconcile` (`cmd/reconcile`) compares every wallet with its ledger in one read-only snapshot,
through the view `v_wallet_ledger_mismatch` (migration 00006): the balance must equal the sum of
the user's `point_entries`, and `last_activity_at` must equal the latest `created_at` of an
activity entry. It takes no arguments, exits 0 when everything matches and 1 on any mismatch (one
`wallet mismatch` warning line per wallet, then a `reconcile` count line). Any mismatch is a money
bug: page, don't wait. The monitor runs the same check every 5 minutes (`wallet_ledger_mismatch`,
P1, `ops/monitor.md`); this job is the daily record and the post-deploy check.

## Command (deployed image)

The image has no Go toolchain; the binary is `/reconcile`. Read-only, so the runtime role is
enough:

```bash
docker run --rm \
  -e DATABASE_URL="postgres://points_app:<password>@<host>:5432/points?sslmode=require" \
  --entrypoint /reconcile ghcr.io/paperplanehq/tripbuddy-points-service:<tag>
```

Locally: `docker compose -f docker/compose.yaml run --rm --no-deps --entrypoint /reconcile migrate`
(also the last step of `make smoke` and CI), or `go run ./cmd/reconcile` from source.

## Schedule

| What | Value |
|---|---|
| When | daily [03:00] Lao time (20:00 UTC), and after every deploy |
| Runs as | `points_app` (`DATABASE_URL`; SELECT on `v_wallet_ledger_mismatch`, `v_account_mismatch`, `v_end_account_mismatch`, `v_creator_cash_unapproved` and the funder tables, all granted in `db/roles.sql`) |
| On exit 1 | P1 page: Telegram on-call group, SMS after 15 min (Spec §6, `docs/spec-source.md`), and a new `intent.md`. Playbook: Playbooks §4.4 (the `reconcile failed` line logs `"playbook":"§4.4 reconcile exit 1"`) |
| Owner | backend on-call (rota in Spec §6) |

Deployment manifests (`k8s/`) are the CTO's under the org guide, so this repo doesn't ship one. When
the deploy repo exists, add a CronJob like this one and link it here:

```yaml
apiVersion: batch/v1
kind: CronJob
metadata: { name: points-reconcile }
spec:
  schedule: "0 20 * * *"            # 03:00 Asia/Vientiane
  concurrencyPolicy: Forbid
  jobTemplate:
    spec:
      backoffLimit: 0                # a mismatch is not retried; it pages
      template:
        spec:
          restartPolicy: Never
          containers:
            - name: reconcile
              image: ghcr.io/paperplanehq/tripbuddy-points-service:<tag>
              command: ["/reconcile"]
              envFrom: [{ secretRef: { name: points-reconcile-db } }]   # DATABASE_URL as points_app
```

Until then, run the command above by hand after every production deploy and paste the count line
in the release PR.

## When it fails

The on-call playbook is Playbooks §4.4 (`docs/spec-source.md`; after a deploy, roll back the image
first). In short:

1. Turn off the earn rules that write points (kill switches, Spec §6) if the count is growing.
2. Read the warning lines: which wallets, balance vs ledger, last activity vs ledger.
3. The ledger is the truth; the wallet is a cache. Fix the cause in code, then rebuild the affected
   wallets from the ledger through a reviewed migration or admin tool. Never edit `point_entries`.
4. Add a lesson to `docs/lessons.md` and an eval case.

### Funder accounts (intent 0028)

While `ledger.funder_shadow` is on, reconcile also checks that each user's `funder_accounts` add up
to `wallets.balance` (`funder accounts mismatch` lines; exit 1 `funder accounts disagree with the
wallet`) and logs `funder shadow gap` lines from the last 24 h (`short`: the shadow held less than
the ledger debited; `locked`: a spend of points the shadow still held locked). The wallet and
ledger stay the truth: the first action is turning `ledger.funder_shadow` off (no money moves),
then finding why the shadow fell behind. With the switch off the check is skipped; reconcile reads
the switch in the same snapshot as the accounts, so a switch changed during the run cannot mix the two.

It also checks each user funder account (user and funder, its Lao days together) against its
entry moves (intent 0033): moves into the account minus moves out of it must equal its balance
(`funder account moves mismatch` lines with `funder`, `account_balance`, `moves_net`; same exit 1).
A mismatch here with none against the wallet means a funder account changed without its move (or
the reverse): sponsor statements read the moves, so treat it like a wallet mismatch for that
sponsor. The day split inside one funder is not in the moves and is not checked. Deploying 00023
while the switch is on: every user with funder accounts but no moves fails this check until the
shadow is restarted; follow "Deploying migration 00023" in `ops/kill-switches.md` (switch off, migrate
and roll out, restart SQL, switch on) before the next reconcile.

Every write reads the switch inside its own transaction after the user's wallet lock, so a write
that started before the switch turned on cannot leave a user's accounts short. A user whose
accounts were opened while the switch was on and who was written while it was off will disagree:
before turning it on again the schema owner clears `funder_accounts` and `entry_moves` together
(`ops/kill-switches.md`); the switch refuses to turn on while `funder_accounts` has rows (409
`SHADOW_ACCOUNTS_STALE`, migration 00022). Both are shadow data until reads move to C; clearing the
moves also clears the sponsor statements built from them.

Turning the shadow on in UAT, the nightly checks and the 14-night proof: `ops/funder-shadow.md`.

### Budget and sponsor accounts (intent 0030)

Every run (switch on or off) also checks, through the view `v_account_mismatch`, that each budget
and sponsor account's 16 `account_slices` hold what the approved `issue_log` moved in minus out,
minus the points earns drew (`budget_draws` with a slice) and, for a sponsor account, minus the
points awarded campaign earns drew (`campaign_decisions` with outcome `awarded`, intent 0037;
drawn whatever the switch says). A difference logs `account mismatch`
(account, expected, held) and exits 1 `budget and sponsor accounts disagree with the issue log`:
slices changed outside an approval or a draw. Nothing users hold depends on them yet; the first
action is turning `ledger.funder_shadow` off (earns stop drawing), then finding the write. A
sponsor account holding more than expected after campaign earns means an award without its draw:
turn `earn.rule.sponsor_activity` off first (users hold those points).

Every check (wallets, accounts, end accounts, and funder accounts and their moves while the switch
is on) runs on each run even when an earlier one fails; the exit-1 error lists every failing check.

`budget gap` lines (last 24 h) are earns no slice of their budget could pay (hard stop in C; A paid
them). They are not a mismatch: nothing was drawn. Finance tops the budget up with an approved
`reserve_topup` or `issue` request (staff API `/issues`).

### End accounts (intent 0036)

Every run (switch on or off) also checks, through the view `v_end_account_mismatch`, that each end
account (`end:redeemed`, `end:expired`, `end:taken_back`, `end:converted`) holds in its 16
`account_slices` what its entry moves put in minus what they took out, plus its `end_slice_gaps`.
A difference logs `end account mismatch` (account, slices, moves_net, gaps) and exits 1 `end
accounts disagree with their moves`. What to check:

1. Was the restart SQL (`ops/kill-switches.md`) run only in part? Clearing the moves without the
   end slices and gaps (or the reverse) gives exactly this finding; run the whole restart again
   with the switch off.
2. Otherwise a slice or a move was written outside the shadow's transaction: turn
   `ledger.funder_shadow` off (nothing moves), then find the write. Users' points are not affected:
   the wallet and ledger stay the truth.

`end slice gap` lines (last 24 h) are moves out of an end account its slices could not give: a
refund of a spend made before the shadow was on (or before 00027). Not a mismatch; Finance reads
them as points that finished before the shadow existed.

### Vendor payable (intent 0026)

Every run (switch on or off) also checks the vendors' LAK accounts (`vendor_payable_entries`,
`ops/vendor-payable.md`): the sum of owed lines equals the sum of redeemed vouchers'
`tripbuddy_share_lak`, less the vouchers redeemed in the last [2 h] still waiting for `cmd/payables`;
each owed line matches its voucher (vendor, share, Lao month of `received_at`); each approved payment
request has exactly its `paid`/`refunded` line and no other request has one; no vendor balance is
below 0. It logs one `reconcile vendor payable` line (owed total, redeemed share, unposted, each
count) and on any failure exits 1 `vendor payable disagrees with the redeemed vouchers`. A stale
unposted voucher means `cmd/payables` is not running (run it, it is safe); anything else is a money
bug: no vendor is paid until it is explained.

### Creator cash (intent 0045)

Every run (switch on or off) also reads the view `v_creator_cash_unapproved` (migrations 00032,
00065): every manual `creator_earnings` row (`adjustment`, `fraud_deduction`, `hold_release`) with no
approved, two-person creator cash request behind it and no approved correction naming it. A row
logs `creator cash row without an approved request` (entry_id, user_id, kind, amount_lak) and exits
1 `creator cash rows without an approved request`. A row means one of:

- a row written by hand (SQL, a script) instead of through the staff API, so `approval_id` names no
  request, or a request of another user, kind or amount;
- an approval that should not have passed: the request is not `approved`, not `creator_cash`, or
  was decided by its own requester;
- a `hold_release` whose amount is outside 1..H (H = the request's amount): the guarantee netting
  wrote more than the hold or a 0 row.

What to check:

1. The row's `approval_id` and `created_by`: `SELECT * FROM adjustment_requests WHERE id::text =
   '<approval_id>'` (schema owner or `points_admin`). No request, or one that does not match, means
   the write did not come through `adjust`: find who wrote it (`created_by`, deploy log, database
   log).
2. The audit rows for that request (`creator_dispute.*`, `adjustment.*`): who requested, who decided.
3. Creator cash is paid out from these rows: tell Finance before the next payout so the creator is
   not paid an unapproved amount.

What to do: never update or delete the row (`creator_earnings` is append-only, a trigger refuses
it). Correct it with a creator cash request that names it (migration 00065):

1. Request through the staff API (`POST /api/v1/admin/adjustments`, `target = creator_cash`,
   `creator_kind` `adjustment` or `fraud_deduction`, `corrects_entry_id` = the logged `entry_id`,
   the amount that puts the creator right, usually the row's opposite, and a reason naming the
   incident). On the dashboard, a dispute's "Propose correction" takes the row number too. The
   request is refused (422) unless the row is one reconcile lists, for the same `user_id`.
2. A second person approves it. The approval writes the correction's own `creator_earnings` row,
   and from then on the view no longer lists the bad row: the next reconcile passes for it.
3. A pending, rejected, withdrawn or expired correction clears nothing. One row takes one approved
   correction: approving a second one answers 409 `ENTRY_CORRECTED` and writes nothing (a unique
   index refuses it as well).
4. Record the entry id and the correcting request in the incident and, if the cause is new, in
   `docs/lessons.md`.

The bad row stays and still counts towards what the creator is owed, so the correction's amount
is what fixes the money; naming the row only tells reconcile that someone decided about it.

Grants: reconcile needs `GRANT SELECT ON v_creator_cash_unapproved TO points_app`, and the staff
API needs the same grant to `points_admin` to accept `corrects_entry_id` (`db/roles.sql`, applied
by `go run ./cmd/migrate roles`). Without the first, reconcile exits 1 with a permission error;
without the second, a request naming a row fails with 500. Run `roles` after deploying 00032 or
00065 and before the next reconcile.
