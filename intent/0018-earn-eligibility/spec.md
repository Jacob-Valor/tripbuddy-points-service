# Spec: Only users and creators earn Buddy Points (from intent.md 2026-11-27)
Status: draft. Skills applied: none.

## Requirements
1. `POST /internal/v1/events` accepts `user.earning_changed`, signed and enveloped like
   `user.banned` (`docs/events.md` §3). Body
   `{"event_id","type","occurred_at","data":{"user_id","can_earn","reason","version"}}`: `user_id`
   non-empty, `can_earn` a boolean, `reason` one of `vendor_member`, `sponsor_member`,
   `staff_account`, `none`, `version` an integer ≥ 1 (int64). Anything else → 422
   `VALIDATION_ERROR`. Same `occurred_at` window as `post.created`.
2. Dedupe by `event_id` exactly like `user.banned`: same id and body replays the stored result
   (`duplicate: true`); same id, different body → 422, nothing changed.
3. Version guard (T37): the eligibility of a user changes only when the event's `version` is higher
   than the stored one; equal or lower → 200 `stale_version`, nothing changes; higher → 200
   `applied`. No row = can earn.
4. Refuse earn: while the author's latest `can_earn` is false, `post.created` answers
   `not_eligible`, amount 0, no ledger entry, decided (not qualified) in `post_decisions` with that
   outcome; **never paid later**, no daily bracket slot used.
5. After a newer `can_earn: true`, later posts earn under the normal rule.
6. No ledger entry and no wallet change from the event, so the pull feed shows nothing.
7. Spend does not exist yet: the 1a voucher spend must refuse a user whose latest `can_earn` is
   false, from the same `earn_eligibility` (recorded in `plan.md` and `docs/events.md` §6).
8. Contract: `contracts/events/user.earning_changed.v1.schema.json`, vectors
   `contracts/events/vectors/user.earning_changed.*.json` checked against the real validation;
   `contracts/http/api.openapi.json` lists the request schema and the `EventResult.outcome` enum
   (with `not_eligible`); `docs/events.md` lists the type as live.

Order of checks for a post (intent 0017 order; step 6 is new):

1. Event time window, else 422.
2. Lock the user's wallet row.
3. Post already decided → `already_processed`.
4. Kill switch off → `paused`.
5. Author banned → `user_banned` (wins over step 6).
6. **Author may not earn (`earn_eligibility.can_earn = false`) → `not_eligible`** (decided, not
   qualified, never paid later).
7. The earn rule, brackets, daily cap and ledger entry as before.

## Design
- Migration `00016_earn_eligibility.sql` (00014 is the 1a money tables, 00015 is reserved by
  `feature/creator-points`): `earn_eligibility (user_id text PRIMARY KEY, can_earn boolean NOT NULL,
  reason text NOT NULL CHECK (reason IN (...)), version bigint NOT NULL CHECK (version > 0),
  event_id text NOT NULL, updated_at timestamptz NOT NULL)`. `db/roles.sql`: `points_app` SELECT,
  INSERT, UPDATE (no DELETE).
- Queries (`ledgerdb`): `UpsertEarnEligibility` (`ON CONFLICT … WHERE earn_eligibility.version <
  EXCLUDED.version`, `:execrows`) and `UserCanEarn` (`NOT EXISTS … AND NOT can_earn`).
- `internal/ledger`: `EventUserEarningChanged`, `EarningEvent`, `EarnReasons`,
  `prepareEarnEligibility` / `applyEarnEligibility` in the event type table; `Tx.UserCanEarn`,
  `Tx.ApplyEarnEligibility`; `refusal` reads `UserCanEarn` after `UserBanned`.
  `internal/earn`: `OutcomeNotEligible = "not_eligible"`.
- `user_status` and `earn_eligibility` keep separate stored versions; both come from the same
  identity counter, so each table's guard sees only increasing values.

## Money and security check
- Ledger append-only, balance ≥ 0, unique `rule_key`, one transaction per write: unchanged. The
  event writes no entry and no wallet.
- Retries and duplicates: `event_id` + hash dedupe; the version guard makes the state
  order-independent.
- Who can trigger it: only the holder of `EVENTS_SECRET`, signed with a single-use nonce. No PII:
  only the user id and a reason code.

## Areas of concern
- A post in flight while the change commits may still earn (no wallet lock), as with a ban. Owner:
  tech lead.
- Points earned before the change stay in the wallet; a take-back is a staff adjustment. Owner:
  product owner.
- Identity must bump `accounts.status_version` in the same transaction as every membership or role
  change it reports. Owner: identity lead.

## Open questions carried from intent.md
None.
