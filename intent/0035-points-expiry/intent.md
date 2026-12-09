# Intent: Points expiry after 12 months without activity
Author: points service (Paper Plane). Origin: idea (Spec B.2 rule not yet built; option C producers
list, `tripbuddy-point/draft_16/option-c-design.md` §9). Record: none. Status: draft.

## Problem
The product promises users and finance that points do not live forever. Business §2: "**All of a
user's points expire together after [12 months] with no activity.** Activity = earning or spending
points (any earn, spend, refund or admin credit) … Reminder [30] days before (push + in-app) and
again [7] days before. Active users never lose points." Spec §8 (terms, item 5) says the same to the
user, and Spec B.2 specifies a daily job. Today nothing writes an `expiry` entry: the ledger
vocabulary, the report line (Spec D.9a `expired`), the pull feed (`points.expired`) and the funder
account `end:expired` (intent 0028) all exist, but no producer. Points of users who left keep
growing the liability finance reports every month (Business §9 risk "Unspent points grow faster
than planned").

## Proposed outcome
A daily job expires the whole balance of every user inactive for [12] Lao months, as Spec B.2 says:
one `expiry` entry per user, never touching an active user, never twice, and with the funder
accounts emptied in the same transaction when the shadow is on. It starts as a dry run that tells
finance how many users and points are due, and writes only when ops turn it on.

## Affected users and systems
App users who have not earned or spent for 12 months (balance goes to 0; history shows the entry).
Finance (monthly report `expired` line and expiry outlook, Spec D.9a/c). tripbuddy-backend (reads
`points.expired` from the pull feed; sends the reminders). This service: ledger module, new
`cmd/expire`, UAT CronJob.

## Constraints
Money rules (AGENTS.md, skill `ledger-money-rules`): append-only, never below 0, unique `rule_key`
(Spec B.1 `wallet:{user}:expiry:{user}:{seq}`), one transaction per user, integers, Lao date for the
window; rule 9 (activity). Spec B.2: lock the wallet, re-read `last_activity_at` and locked points,
skip a user whose activity changed or who holds locked points. No new migration and no new kill
switch. Production only after the reminders exist and the open questions are answered; launch
freeze 17 Dec.

## Out of scope
Reminders [30] and [7] days before (push + in-app): the backend owns push; this intent only exposes
what is due. The analytics event `points_expired` (Spec Appendix C). Sponsor statements (`expired`
per sponsor, design §7). Production CronJob.

## Open questions
1. Window length: Spec Appendix A says 12 months; is it counted by Lao calendar date (built: activity
   on Lao date D expires on Lao date D + 12 months) or to the hour? (Product owner)
2. Notice before expiry: Spec B.2 and Business §2 require push + in-app reminders [30] and [7] days
   before. Who sends them (backend from a points feed/query, or a points event), and must the job
   refuse to expire a user who was never reminded? (Product owner, backend lead)
3. Sponsor points: are expired sponsor-funded points refunded or credited back to the sponsor's
   budget, or simply not billed (pay-on-redemption)? The shadow books them to `end:expired` per
   funder; the money flow is a contract question. (Finance lead, BD)
4. Banned users: do their points expire like anyone else's (built: yes, no exception in Spec B.2),
   or freeze while banned? (Product owner)
5. Launch: migrated points (Spec B.0) count as activity on the migration date, so nothing expires
   before [12] months after launch; is a production CronJob wanted before then? (Tech lead)
