# Spec: Campaign earns with a per-user daily quota (from intent.md 2026-12-08)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §6); intents 0028, 0030, 0033;
`option-c-design.md` §5, §6; `docs/events.md` §3–§6.

## Requirements
1. New event (contract **planned** until the code PR; listed under "Planned" in `docs/events.md`):
   `campaign.activity_completed` v1, sent by tripbuddy-backend through its outbox when a user
   completes one sponsor activity (game round, quest step, kiosk check-in), in the same
   transaction as the completion row.
   ```json
   {
     "event_id": "3b0d6c1e-8a1f-4d2e-9c55-1e2f4f3b8a77",
     "type": "campaign.activity_completed",
     "occurred_at": "2026-12-20T09:41:00Z",
     "data": {
       "campaign_id": "6f1c2b7e-2d1a-4c55-8f0e-5b8f1d2a9c10",
       "activity": "kiosk_checkin",
       "activity_id": "chk_8812",
       "user_id": "u_42",
       "phone_id": "ph_9",
       "device_id": "inst_77"
     }
   }
   ```
   `campaign_id` (uuid, the points service's campaign id, required), `activity` (required, must
   equal the campaign's `activity`), `activity_id` (required, 1–128 bytes, the backend's id of
   this completion, unique per completed action), `user_id` (required), `phone_id`, `device_id`
   (optional, 1–128 bytes, stored on the entry as for `post.created`). `occurred_at`: the usual
   window ([5 min] ahead, [7 days] back); its Lao day is the quota day.
2. 422 `VALIDATION_ERROR`, nothing stored (dead-letter, fix and re-send the same `event_id`):
   malformed data, unknown `campaign_id`, `activity` ≠ the campaign's, a campaign without
   `points_per_action` (created before this change). These are configuration bugs, not user
   outcomes.
3. Checks, in this order, each answering 200 with its `outcome` (amount 0, no entry) except
   `awarded`; every outcome after the first is **decided** for (user, `activity_id`) and never paid
   later, even under a new `event_id`, after a top-up or after the switch is on again:
   1. `already_processed`: a decision for (user, `activity_id`) exists.
   2. `paused`: `earn.rule.sponsor_activity`, `earn.category.play` or `game.sponsor.{sid}` is off
      (read before the transaction, as for posts: a switch applies to events received after its
      change commits).
   3. `user_banned`, then `not_eligible` (T41, intents 0017 / 0018, read after the wallet lock).
   4. `campaign_ended`: the campaign's status is `ended` when the event is processed.
   5. `outside_window`: `occurred_at` < `starts_at` or ≥ `ends_at`.
   6. `daily_quota_reached`: the user already received `quota_per_user_day` from this campaign on
      the Lao day of `occurred_at`.
   7. `sponsor_empty`: the sponsor account cannot pay the amount (req. 5).
   8. `awarded`.
4. Amount = min(`points_per_action`, `quota_per_user_day` − points this user received from this
   campaign on that Lao day) (a partial last action, like the [150] daily cap; open question).
   `points_per_action` is a new campaign field, 1 to `quota_per_user_day`, required on create.
5. Sponsor draw (the hard stop), always, whatever `ledger.funder_shadow` says: take the amount from
   one slice of `sponsor:{sid}`, chosen by `PickSlice(user_id)`, by a conditional UPDATE (re-pick up
   to [16] times when another earn emptied it, as #57's budget draw). When no single slice holds it
   but the 16 together do: lock the 16 in slice order and take fullest first (`TakeSlices`). When
   the 16 together hold less: `sponsor_empty`, nothing moves (no partial pay; open question). A
   slice never goes below 0.
6. Entry (A): `type earn`, `category play` (not a counting category: not in the [150]/day sum),
   `funded_by sponsor:{sid}`, `spendable_after` null (Business §3 "Right away"), `action_day` = Lao
   day of `occurred_at`, `source_type campaign`, `source_id` = `activity_id`, `reason` "Sponsor
   campaign", `rule_key` `campaign:{activity_id}:earn:{user_id}:1` (B.1 format). Wallet updated and
   `last_activity_at` set (an earn is activity). Then the shadow (intent 0028) as for any entry:
   with the switch on, `user:{u}:sponsor:{sid}` is credited on that Lao day and the move
   `sponsor:{sid} → user:{u}:sponsor:{sid}` is stored (#53's `creditSource` already does this);
   #57's budget draw skips it (not TripBuddy-funded). With the switch off, only A and the sponsor
   draw are written.
7. Decision row: every decided outcome of req. 3 (from `paused` on) writes one `campaign_decisions`
   row: campaign, user, `activity_id`, Lao day, outcome, amount (0 unless awarded), entry id, the
   slice drawn (null when none or several). The quota (req. 4) sums its amounts.
8. Campaign end vs earn: an earn reads the campaign row `FOR SHARE` after the wallet lock; ending
   locks it `FOR UPDATE` (#57) before it sizes the refund. An earn in flight finishes first (its
   draw is in the refund's balance); an earn after the end sees `campaign_ended`. The refund is
   always exactly the unused points.
9. Reconcile (`v_account_mismatch`, every run): a sponsor account's slices = approved issue log in
   − out − awarded `campaign_decisions` amounts. A difference exits 1 (as intent 0030 req. 9).
10. Staff API: `POST /api/v1/admin/campaigns` takes `points_per_action` (required, 1 to
    `quota_per_user_day`, else 422 `VALIDATION_ERROR`); `Campaign` gains `points_per_action`.
    `GET /api/v1/admin/campaigns/{id}` (`bp.read`; added by intent 0038 if it lands first, else
    here) gains `summary`: `paid_points`, `paid_users`, `refused` (count per outcome), and the
    sponsor account's current balance.
11. Kill switch row `earn.rule.sponsor_activity` is seeded **off** by the migration (a key with no
    row is on; intent 0002), with its `kill_switch_changes` line, so nothing pays until a person
    turns it on after the Legal check. The key fits the existing grammar (`earn.rule.[a-z…]`), so
    the key CHECK is not redefined; `game.sponsor.{sid}` and `earn.category.play` exist already.

## Design
- Contract: `contracts/events/campaign.activity_completed.v1.schema.json` + vectors (valid,
  missing campaign, missing activity_id), `docs/events.md` §6 entry moved from "Planned" to live,
  outcome list in §4 and `contracts/http/api.openapi.json` (EventResult outcome enum) →
  `make openapi`. The backend PR adds the outbox producer and the campaign id per activity.
- Migration (expected **00028**; 00027 if intent 0036's migration has not merged; whichever merges
  second renumbers and keeps both `v_account_mismatch` changes):
  - `ALTER TABLE campaigns ADD COLUMN points_per_action integer NULL CHECK (points_per_action > 0
    AND points_per_action <= quota_per_user_day)` (null only for campaigns made before it).
  - `campaign_decisions (user_id text, activity_id text CHECK length 1–128, campaign_id uuid
    REFERENCES campaigns, lao_day date, outcome text CHECK (outcome IN ('paused', 'user_banned',
    'not_eligible', 'campaign_ended', 'outside_window', 'daily_quota_reached', 'sponsor_empty',
    'awarded')), amount integer CHECK (amount >= 0), entry_id bigint NULL REFERENCES point_entries,
    slice smallint NULL CHECK 0–15, event_id text, created_at timestamptz)`; PK (user_id,
    activity_id); CHECK `(outcome = 'awarded') = (entry_id IS NOT NULL AND amount > 0)`; index
    (campaign_id, user_id, lao_day) INCLUDE (amount); append-only trigger (UPDATE, DELETE,
    TRUNCATE).
  - `v_account_mismatch` redefined: the `moves` CTE adds `SELECT c.sponsor_account, -d.amount FROM
    campaign_decisions d JOIN campaigns c ON c.id = d.campaign_id WHERE d.outcome = 'awarded'`.
  - Kill switch seed (req. 11).
- Grants: `points_app` SELECT on `campaigns`, SELECT, INSERT on `campaign_decisions` (it already
  SELECTs and UPDATEs `account_slices`); `points_admin` SELECT on `campaign_decisions` (summary).
- Earn (pure, `internal/earn`): `CampaignActivity` payload, `RuleSponsorActivity`, outcome
  constants, `CampaignRuleKey`, `DecideCampaign(c CampaignRule, occurred, paidToday) Decision`
  (window, quota clamp) with table tests.
- Ledger: `EventCampaignActivity` in `eventTypes`; `prepareCampaign` (validation, the three
  switches), `applyCampaign` (wallet lock → decision lookup → ban/eligibility → campaign `FOR
  SHARE` → quota → `drawSponsor` → entry, wallet, shadow → decision → `complete`). Port `Tx` gains
  `CampaignForShare`, `CampaignDecision`, `CampaignPaidOnDay`, `InsertCampaignDecision`,
  `SponsorSlices`, `DrawSponsorSlice`, `LockSponsorSlices`, `TakeSponsorSlices`. The ledger reads
  `campaigns` through its own sqlc query (ledger may not import `issue`; `internal/arch_test.go`
  keeps issue → ledger only).
- Issue: `NewCampaign`/`Campaign.PointsPerAction` + validation; `CampaignSummary` (query over
  `campaign_decisions`); handler and route (req. 10), `contracts/http/admin.openapi.json`.
- Lock order: wallet → campaign row (share) → sponsor slice(s) → that user's funder accounts →
  end slice (intent 0036). The sponsor slice comes before the funder accounts here because the
  draw decides the amount; no cycle: sponsor slices are locked otherwise only by staff moves and
  campaign ends (campaign row → slices, same order), neither of which locks funder accounts.

## Money and security check
- 1 Append-only: `point_entries`, `campaign_decisions` (trigger); slices are balances checked by
  reconcile every night. 2 Never below 0: conditional slice UPDATE, CHECK ≥ 0, all-or-nothing draw;
  the wallet only grows. 3 Unique `rule_key` + decision PK (user, `activity_id`) + `event_id`
  idempotency: a retry or a new event for the same action pays once. 4 One transaction: inbound
  event, wallet, decision, sponsor draw, entry, shadow. 5 Integers. 6 Lao day: the quota day is
  `earn.LaoDay(occurred_at)`, stored UTC. 7 Locks: not locked (Business §3). 9 Activity: an earn
  sets `last_activity_at`.
- Who: tripbuddy-backend only (HMAC `EVENTS_SECRET`, nonce, `RequireSigned`); campaigns by staff
  with `bp.adjust`; summaries `bp.read`. Every event is stored in `inbound_events`.

## Areas of concern
- A C table gates an A earn: `campaigns` and the sponsor slices decide whether A pays, while reads
  are still on A. Needed for the hard stop (Spec §2.4: the sponsor prepaid a fixed number of
  points). The sponsor slices are not shadow data (the issue log fills them whatever the switch
  says), so this is consistent; but the shadow restart must never touch `account_slices` of
  sponsors. Owner: tech lead.
- With the switch off, sponsor statements (#56, built from `entry_moves`) miss campaign earns;
  `campaign_decisions` is the exact record of what was given until the shadow is on. Owner: Finance.
- Sponsor points paid while the shadow is off are later counted as TripBuddy's. On its first
  write after the shadow turns on (first time, or after the restart in `ops/kill-switches.md`),
  `applyShadow` opens the user's whole wallet balance as one `FundedTripbuddy` account at
  `OpeningDay` (move from `budget:opening`). Sponsor points the user still holds then sit in a
  TripBuddy account: spend rule v1 no longer spends them first, and the sponsor statement never
  shows them as given. Default chosen: `ledger.funder_shadow` is on, and its 14-night proof
  (`ops/funder-shadow.md`) has started, before `earn.rule.sponsor_activity` is turned on; the
  runbook step for turning the sponsor rule on (`ops/kill-switches.md`, code PR) checks it. Open:
  the sponsor rule while a stop rule has the shadow off. Owner: tech lead.
- 18+ for sponsor games is enforced by the backend (it does not send the event for a minor); this
  service holds no date of birth. Owner: backend lead + Legal.
- Fraud on kiosk check-ins (shared accounts, repeated `activity_id`s): bounded by the quota per day
  and the decision PK; device and phone ids are stored for later checks. Owner: product owner.
- Monitor spike rules count campaign earns (open question). Owner: product owner.

## Open questions carried from intent.md
Event name and payload, campaign id in the backend (backend lead); fixed points per action; partial
last action on quota; all-or-nothing on an almost empty sponsor; spike rules; C gating A (tech
lead); shadow on before the sponsor rule (tech lead; default chosen, off-period case open); Legal
§11.1; spend rule v1, hard-stop budgets, 12 LAK, sponsor take-backs not refunded (defaults).
