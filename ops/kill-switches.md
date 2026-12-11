# Kill switches

A kill switch stops one kind of earning, redeeming or paying out (later: games) without a deploy.
It never moves points or cash: it only stops new movements. Design:
`intent/0002-kill-switches-monitor/spec.md`.

A key with no row in `kill_switches` is **on**. Turning a switch off writes the row and one
append-only `kill_switch_changes` row (who, when, why) in one transaction.

## Keys

| Key | Effect today | Stops |
|---|---|---|
| `earn.rule.post` | **live** | post and reel points (`post.created`, any `kind` → outcome `paused`) |
| `earn.rule.review` | **live**, seeded **off** (migration 00054, intent 0050) | review points (`review.created` → outcome `paused`); while off, staff cannot approve a flagged review (409 `EARN_PAUSED`, it stays queued); rejections and take-backs still work. Turn it on only after the product owner accepts intent 0050 (below, "Turning on review earning") |
| `earn.category.create` | **live** | every earn rule in the `create` category (today: posts, reels, reviews) |
| `earn.rule.sponsor_activity` | **live**, seeded **off** (migration 00028) | sponsor campaign earns (`campaign.activity_completed` → outcome `paused`, intent 0037); turn it on only after the Legal check and with `ledger.funder_shadow` on (below, "Turning on sponsor campaign earns") |
| `earn.category.play` | **live** | every earn rule in the `play` category (today: sponsor campaign earns) |
| `redeem.all`, `redeem.vendor.<id>` | **live** (intent 0034) | voucher redeems (all / one vendor): a scan received while off answers `redeem_off` and the voucher stays open. They do not stop issue: use `redeem.issue` for that |
| `redeem.issue` | **live**, seeded **on** (migration 00051, intent 0034) | voucher issue, the spend path (`POST /api/v1/buddy-points/vouchers`): a new request received while off gets 409 `ISSUE_PAUSED`, no points move and no voucher is made; a retry of a request already answered still returns its voucher. Redeems, cancels, expiry refunds and `vendor.closed` refunds keep working. Named under `redeem.` because issue is the first half of a redemption (points out, voucher in), so every spend stop sits under one prefix |
| `earn.rule.streak` | **live**, seeded **off** (migration 00056) | daily streak points (`app.opened` → outcome `paused`, intent 0051) |
| `earn.category.daily` | **live** | every earn rule in the `daily` category (today: the streak) |
| `earn.category.visit` | stored only | earn rules of that category, when they ship |
| `payout.all` | **live** (intents 0026, 0043) | vendor payments: while off, recording a payment answers 409 `PAYOUT_PAUSED` and approving one does too (it stays pending, and still expires after [72 h]); a retried approval of an approved payment and refunds (money that came back) still go through. Creator payout batches: building, approving and exporting one answer 409 `PAYOUTS_PAUSED` (a pending batch stays pending and still expires); recording a transfer already made still works, and so do holds and reads. Not seeded: no row = on. It does not stop the bank transfer itself, which staff make by hand |
| `game.sponsor.<id>` | **live** | one sponsor's campaign earns (`<id>` is the `sid` of `sponsor:<sid>`); its games, when they ship |
| `game.wheel` | stored only | lucky wheel, when it ships |
| `creator.earn` | **live**, seeded **off** (migration 00030) | new creator cash earning: a `creator.views_qualified` that decides a new post day gets `paused`, never paid later (intent 0042). It does not stop revisions of decided days, the month close (`cmd/creatorclose`), hold decisions or payouts. Not a points earn key, so the points playbooks below never turn it off. Turn it on only after Legal answers Decisions #10 and #11 and intent 0041 is live |
| `creator.guarantee` | **live**, seeded **off** (migration 00030) | the Founding Creator guarantee (intent 0044): while off, `cmd/guarantee` writes every line of the month it computes as `guarantee_off`, final (that month is never topped up). It is read once per job run. Turn it on after decision #6 and before the run of the first month that should pay (`ops/guarantee.md`) |
| `ledger.funder_shadow` | **live**, seeded **off** (migration 00021) | the funder-accounts shadow (intents 0028, 0033). Inverted: **on** writes `funder_accounts` and `entry_moves` next to every ledger entry and makes `cmd/reconcile` check them, and each TripBuddy earn draws one slice of its category budget (`budget_draws`, intent 0030; an empty budget is recorded as a gap, never refused), and every entry whose moves reach an end account moves that account's home slice (intent 0036; what the slices cannot give is a gap); off writes nothing. Turning it on again after an off period: the schema owner clears the shadow first (below, "Restarting the funder shadow"); until `funder_accounts` is empty the switch refuses to turn on with 409 `SHADOW_ACCOUNTS_STALE` (migration 00022). Budget draws need nothing: earns while off simply drew nothing |

Any other key is rejected with 422 `VALIDATION_ERROR`.

## Which switch for which alert

Alerts come from the monitor ([ops/monitor.md](monitor.md)); each names its full playbook there
("Playbook per alert", T38). First stop the bleeding, then diagnose.

| Alert | First action | Switch |
|---|---|---|
| `points_spike` (P1) | Look at the top earners of the last hour; if it is abuse or a bug | `earn.rule.post` off |
| `wallet_ledger_mismatch` (P1) | Money bug: stop all writes that can make it worse | `earn.category.create` off (and every live earn key), then `ops/reconcile.md` |
| `points_day_high` (P2) | Check whether a campaign or holiday explains it; if not, as `points_spike` | `earn.rule.post` off if abuse |
| `cap_streak` (P2) | Review the user(s) named in the alert; suspend the account in tripbuddy-backend | none (per-user, not a switch) |
| `events_stalled` (P2) | Check the Python relay and `points_outbox` dead letters in tripbuddy-backend | none |
| `unapproved_admin_change` (P1) | Look at the entry and its request; if the staff member or the staff API is not trusted, the tech lead takes `bp.adjust` / `bp.approve` away or scales `points-admin` to 0 | none (no switch for staff adjustments) |
| `admin_adjust_day_high` (P2) | Ask the admin whether it was planned | none |
| `review_queue_old` (P2) | Work the review queue (dashboard Reviews); if a wave of flagged reviews is abuse | `earn.rule.review` off |

## What the user sees

While `earn.rule.post` or `earn.category.create` is off, new posts and reels publish normally but
earn 0. The same holds for reviews while `earn.rule.review` or `earn.category.create` is off.
The event reply has outcome `paused`; the post is recorded as decided and is **never paid later**,
even after the switch is back on (spec, "Areas of concern": product owner confirms). Points already
earned, balances and the wallet screen are unchanged. Tell support and the product owner in the
incident channel when you turn a switch off.

While `earn.rule.streak` or `earn.category.daily` is off, the app opens normally and the streak
keeps counting, but the day pays 0: outcome `paused`, the user's Lao day is decided (a counted
streak day with no points, no Day 7 bonus) and **never paid later**. Streaks are not broken by a
switch. A banned or not-eligible user's day is decided without a streak day either way (and no
freeze saves it: the next open starts at Day 1).

While `earn.rule.sponsor_activity`, `earn.category.play` or a `game.sponsor.<id>` is off, sponsor
activities still complete in the app but earn 0: outcome `paused`, the action decided in
`campaign_decisions` and **never paid later**, and nothing leaves the sponsor's account.

While `redeem.issue` is off, the app's "get voucher" answers 409 `ISSUE_PAUSED`: no points leave
the wallet, vouchers already issued can still be redeemed or cancelled, and expired ones are still
refunded. Nothing is queued: the user taps again once the switch is back on. To stop all voucher
activity, turn `redeem.issue` and `redeem.all` off together.

## How to toggle

**Normal way: backend admin.** An admin turns the switch in the tripbuddy-backend admin screen;
the backend checks the admin role and calls this service with its own signed request. The
admin's user id lands in `changed_by` and the audit table.

**Points dashboard.** Staff with `bp.kill_switch` use the Kill switches screen (staff API
`PUT /api/v1/admin/kill-switches/{key}`). Turning a switch **off** never asks for more than the
sign-in, so an abuse wave can always be stopped. Turning it back **on** needs a sign-in at most
`STEP_UP_MAX_AGE` old (5 min, ID13); an older one answers 403 `STEP_UP_REQUIRED` and the screen
asks for the authenticator code (`ops/dashboard.md` "Sign-in strength").

**Fallback: `scripts/kill-switch.sh`** (actor defaults to `$USER`; use your admin id) (needs `ADMIN_SECRET`, from the vault; never paste it in chat):

```bash
export ADMIN_SECRET=…  API_URL=https://<points-host>   # API_URL defaults to http://localhost:8080
scripts/kill-switch.sh list
scripts/kill-switch.sh set earn.rule.post off "points spike, abuse suspected" <your-admin-id>
scripts/kill-switch.sh set earn.rule.post on  "abuse blocked in backend" <your-admin-id>
```

**Raw API** (what the backend admin screen and the script call): `GET /internal/v1/kill-switches` and
`PUT /internal/v1/kill-switches/{key}` with body `{"off": true, "reason": "…", "actor_id": "…"}`.
`reason` is at least 5 characters. Signed like events (`docs/events.md` §3/§7) with
`ADMIN_SECRET`: `X-Timestamp`, a fresh `X-Nonce` and `X-Signature` over method, path, timestamp,
nonce and body hash (`scripts/sign.sh`); a GET signs the empty body. Bad, stale or replayed
signature → 401 `INVALID_SIGNATURE`.

Step-up does not apply to this route: it is signed with `ADMIN_SECRET` and carries no user token,
so there is no `auth_time` to check. Whoever holds `ADMIN_SECRET` (the backend admin screen, the
script) can turn a switch on without TOTP; the backend admin screen must do its own step-up before
it calls (identity draft 3 §6.4, ID13).

## Turning back on

1. The cause is fixed or blocked (fix deployed, accounts suspended, relay restarted).
2. `/reconcile` passes if money was involved (`ops/reconcile.md`).
3. Turn on with a reason that says what fixed it; post in the incident channel. In the dashboard,
   confirm with your authenticator code if it asks (`STEP_UP_REQUIRED`).
4. Watch the next monitor run (5 min): the alert resolves and a "resolved" message is sent.

Posts made while the switch was off stay unpaid. A goodwill grant, if the product owner wants
one, is a separate decision (no tool for it yet).

### Turning on sponsor campaign earns

`earn.rule.sponsor_activity` is seeded off. Before you turn it on in an environment, check both:

1. Legal has answered Business §11.1 (sponsor promotions, VAT); write the ticket in the reason.
2. `scripts/kill-switch.sh list` shows `ledger.funder_shadow` on (`off: false`), and the
   14-night shadow proof has started (its UAT log ticket, `ops/funder-shadow.md`, #58). If the shadow
   is off, do not turn the sponsor rule on. The shadow opens a user's accounts from the wallet as
   one TripBuddy-funded account, so sponsor points paid while it is off are later counted as
   TripBuddy's: spend rule v1 stops spending them first and the sponsor statement never shows them
   as given (intent 0037, spec "Areas of concern"; tech-lead default).

Then turn it on with a reason naming both tickets, as any switch.

### Turning on review earning

`earn.rule.review` is seeded off (migration 00054), so reviews earn nothing until a person turns
it on. Turn it on only after the product owner has accepted intent 0050's rules and the backend
sends `review.created` with the hashes it describes; write that ticket in the reason. Moderators
must be ready to work the review queue (dashboard Reviews; `review_queue_old` pages after 36 h).

### Restarting the funder shadow

`ledger.funder_shadow` is inverted (on = write). Before turning it on again after an off period,
the schema owner (`MIGRATE_DATABASE_URL`) clears the shadow in one transaction; the next write of
each user reopens its accounts from the wallet. `entry_moves` and `end_slice_gaps` are append-only
for every role, so their TRUNCATE triggers are disabled for this one statement; the end-account
slices (intent 0036) go back to 0 with them, so reconcile's end check (slices = moves + gaps)
restarts from zero:

```sql
BEGIN;
ALTER TABLE entry_moves DISABLE TRIGGER entry_moves_no_truncate;
ALTER TABLE end_slice_gaps DISABLE TRIGGER end_slice_gaps_no_truncate;
TRUNCATE funder_accounts, entry_moves, end_slice_gaps;
ALTER TABLE end_slice_gaps ENABLE TRIGGER end_slice_gaps_no_truncate;
ALTER TABLE entry_moves ENABLE TRIGGER entry_moves_no_truncate;
UPDATE account_slices SET balance = 0, updated_at = now() WHERE account_id LIKE 'end:%';
COMMIT;
```

Shadow data only (A's ledger and wallets are untouched); sponsor statements built from the moves
and the end-account balances start again from that point. Run all of it: clearing the moves
without the end slices (or the reverse) fails reconcile with `end account mismatch`.

### Deploying migration 00023 (entry moves, intent 0033)

Funder accounts opened before 00023 have no entry moves, so with `ledger.funder_shadow` on every
such user fails reconcile's moves check (exit 1). Seeded off, nothing to do. If it is **on**:

1. Turn `ledger.funder_shadow` off (reason "deploy 00023") before `make migrate`.
2. Apply 00023 and roll out the release that writes moves; wait until no old pod runs (an old pod
   would write funder accounts without moves).
3. Run the restart SQL above as the schema owner.
4. Turn the switch on again; the next reconcile checks the reopened accounts against their moves.

### Deploying migration 00027 (end-account slices, intent 0036)

00027 fills the end slices from the moves already stored; that is exact only when no move lands
while it runs. Seeded off, nothing to do. If `ledger.funder_shadow` is **on**:

1. Turn it off (reason "deploy 00027") before `make migrate`.
2. Apply 00027 and roll out the release that moves end slices; wait until no old pod runs (an old
   pod would write moves without their end slice).
3. Run the restart SQL above as the schema owner.
4. Turn the switch on again; the next reconcile checks the end accounts from zero.

## Audit

Every change: one `kill_switch_changes` row (append-only; triggers reject UPDATE, DELETE and TRUNCATE) and
one log line with key, off, actor_id and reason.

```sql
SELECT * FROM kill_switch_changes ORDER BY changed_at DESC LIMIT 50;
```

Add each use to `docs/lessons.md` ("Kill switch used").

`ledger.funder_shadow`: turning it on in UAT, the stop rules and the clear before a restart are in
`ops/funder-shadow.md`.
