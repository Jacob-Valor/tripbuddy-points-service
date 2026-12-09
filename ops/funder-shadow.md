# Funder-accounts shadow: UAT switch-on and the 14-night proof

Option C (intent 0028, design `option-c-design.md` §9 in the product folder named by
`docs/spec-source.md`) runs funder accounts **next to** the ledger. The wallet and `point_entries`
stay the truth; the shadow moves no money. This runbook turns the shadow on in **UAT**, proves it
for 14 clean nights, and lists the gates before reads may move to C.

**Production is for the lead only.** Every step below is written for UAT. Turning
`ledger.funder_shadow` on in production, clearing `funder_accounts` there or moving reads to C is
done by the tech lead under a written ticket, never by an engineer or an AI agent from this page.
No secrets on this page: `ADMIN_SECRET` and database passwords come from the team vault and are
never pasted in chat, tickets or the log below.

## 1. Preconditions

1. **Code merged into `develop` and deployed to UAT** (merge order from the design, §11):
   - intent 0028 and migration 00021 (merged);
   - #46 (migration 00022, funder accounts kept in step on import and re-enable; merged);
   - #53 → #56 (intent 0033, migration 00023: entry moves, sponsor statement; merged);
   - #54 → #57 (intent 0030, migrations 00024/00025: issue log, budgets, account reconcile);
   - #55 (intent 0031, migration 00026: month close, earn trail);
   - #52 (intent 0032, `post.deleted` take-back) if it is meant to be in the proof.

   Start once the set above is in. Every later merge that changes a write path or reconcile
   **restarts the 14-night count** (§5).
2. **Migrations up to date** in UAT (schema owner, `MIGRATE_DATABASE_URL`):
   `/migrate status` lists every migration of the merged set as applied, none pending.
3. **Switch is off:** `scripts/kill-switch.sh list` shows `ledger.funder_shadow` with `off: true`.
4. **Reconcile green with the switch off:** `/reconcile` (`ops/reconcile.md`) exits 0 on the UAT
   database the day you turn it on. A red reconcile here is an A bug: fix that first.
5. **Clean shadow tables:** as schema owner,
   `SELECT count(*) FROM funder_accounts;` is 0. If not (an earlier attempt), clear it (§5 restart).
6. **Backup:** a UAT database snapshot taken the same day, its name written in the log (§4).

## 2. Turning it on (UAT)

Who: the service owner or an engineer named by the tech lead, holding `bp.kill_switch` in UAT.

- **Points dashboard** (preferred, audited with your staff id): Kill switches → `ledger.funder_shadow`
  → on. Turning a switch on needs a sign-in no older than `STEP_UP_MAX_AGE` (5 min); on
  403 `STEP_UP_REQUIRED` enter your authenticator code (`ops/kill-switches.md`).
- **Fallback** `scripts/kill-switch.sh` against the UAT host (`ADMIN_SECRET` from the vault; this
  route has no step-up, see `ops/kill-switches.md`):

  ```bash
  export API_URL=https://<uat-points-host>   # ADMIN_SECRET already exported from the vault
  scripts/kill-switch.sh set ledger.funder_shadow on \
    "UAT 14-night shadow proof, night 1 (intent 0028); backup <snapshot-name>" <your-admin-id>
  ```

Reason text says: UAT, the proof, the night number it starts, the backup name. Post the change in
the team channel. Check: `SELECT * FROM kill_switch_changes WHERE key = 'ledger.funder_shadow'
ORDER BY changed_at DESC LIMIT 1;` shows your actor and reason.

A user's funder accounts open on that user's first write after the switch (opening balance = wallet
balance, all TripBuddy, spendable). Users with no activity have no rows yet; that is expected.

## 3. What to watch each night

`/reconcile` runs daily at 03:00 Lao time and after every deploy (`ops/reconcile.md`).

| Check | Clean | Where |
|---|---|---|
| `/reconcile` exit code | 0 | job status; exit 1 = P1 page |
| Wallet vs ledger | no `wallet mismatch` lines | reconcile log |
| Funder accounts vs wallet (M4) | no `funder accounts mismatch` lines | reconcile log |
| Entry moves and account checks | no `funder account moves mismatch` lines (#53), nor mismatch lines from the checks #57 / #55 add once merged | reconcile log |
| `short` gaps, last 24 h | 0 | query below and `funder shadow gap` log lines |
| `locked` gaps, last 24 h | counted, not a failure (lock granularity, intent 0028 spec) | query below |
| Monitor alerts | no new open alert from the ledger or reconcile | dashboard Alerts, Telegram channel |
| Switch still on | `ledger.funder_shadow` on, no unexpected `kill_switch_changes` row | `scripts/kill-switch.sh list` |

Gap counts (read-only, runtime role or schema owner):

```sql
SELECT reason, count(*), sum(missing)
FROM funder_shadow_gaps
WHERE created_at >= now() - interval '24 hours'
GROUP BY reason;
```

A clean night = exit 0, zero `short` gaps, no new money alert, switch on the whole night.

## 4. 14-night log

Keep this table in the UAT proof ticket (not in the repo). One row per night, filled the morning after.

| Night | Date (Lao) | Reconcile exit | Mismatch lines | `short` gaps | `locked` gaps | Alerts | Clean? | Action / who |
|---|---|---|---|---|---|---|---|---|
| 1 | | | | | | | | |
| 2 | | | | | | | | |
| … | | | | | | | | |
| 14 | | | | | | | | |

Header of the ticket: start date, backup name, `develop` commit deployed to UAT, list of merged PRs.

## 5. Stop rules

Stop on any of: reconcile exit 1 (any check), a `short` gap, a negative or failed write the shadow
caused, or an unexplained switch change.

1. **Switch off** (no step-up needed for off, no money moves):
   `scripts/kill-switch.sh set ledger.funder_shadow off "UAT shadow proof stopped: <finding>" <your-admin-id>`
   or the dashboard. A keeps working.
2. **Investigate:** reconcile lines, `funder_shadow_gaps` rows for the users named, their
   `point_entries`. Ledger and wallet are the truth. If the wallet vs ledger check failed too, that
   is an A bug: follow `ops/reconcile.md` "When it fails" (Playbooks §4.4).
3. **Fix in code** with its own PR and intent; deploy to UAT.
4. **Restart:** the accounts miss what happened while off, so the schema owner clears the shadow
   before turning on again. In UAT, as schema owner, note `SELECT count(*) FROM funder_accounts;`
   in the ticket, then run the full "Restarting the funder shadow" SQL in `ops/kill-switches.md`.
   Always run all of it: on `develop` it clears `funder_accounts` and `entry_moves`; once #65
   (intent 0036, migration 00027) merges it also clears `end_slice_gaps` and sets the end-account
   slices back to 0. Clearing `funder_accounts` alone leaves the old `entry_moves`, and the next
   reconcile fails the moves check for every user written before the stop.

   `funder_shadow_gaps` is append-only history; leave it. Then repeat §1 steps 3–6 and §2.
   Until `funder_accounts` is empty the switch refuses to turn on (409 `SHADOW_ACCOUNTS_STALE`,
   migration 00022).
5. **Restart the count at night 1** in a new log table; link the stopped one. Add a lesson to
   `docs/lessons.md` ("Kill switch used").

A merge to UAT that touches a write path, a migration or reconcile also restarts the count. If it
adds a shadow table or a reconcile check over existing shadow data, follow that migration's own
deploy note in `ops/kill-switches.md` ("Deploying migration …": switch off, migrate, full restart
SQL, switch on) and log the clear. Any other such merge needs no clear if the switch stayed on and
reconcile stayed clean; say so in the log.

## 6. Gates before reads move to C

All four, written in the proof ticket, before anyone plans the switch of reads (design §9):

1. **14 consecutive clean nights** in UAT (§4), on the code that will ship.
2. **R16:** tripbuddy-backend's outbox delivers events in order, merged and live in UAT (owner and
   date in the design's open decisions, §10).
3. **T13:** the production database host is chosen.
4. **Tech-lead sign-off** on the log and the gates.

Then the tech lead schedules production: the same steps against production, run by the lead only,
with its own 14 nights before reads move. Moving reads is its own intent and PR; this runbook does
not cover it.

## 7. Rollback

Switch `ledger.funder_shadow` off. Nothing else: A never read the shadow, so users, wallets,
vouchers and reports are unchanged. Keep `funder_accounts` for the investigation; clear it (§5.4)
only before the next switch-on. Rolling back migrations 00021+ is not part of this runbook (the
lead decides, with a backup).
