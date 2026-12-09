# Spec: Pay creators cash from qualified views and clicks (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (its rules applied to LAK in `creator_earnings`;
Spec Appendix B, §6); `docs/events.md` §3–§6; intents 0002, 0017, 0018, 0037. Sources: Business
§6 (`BuddyPoint_RewardMechanism_draft_16.md:214-248`), Spec §5.1 (`BuddyPoint_Spec_draft_16.md:238-251`),
Appendix A (`:423-428`), B.3 (`:510`), HowItWorks 1.5 (`BuddyPoint_HowItWorks_draft_16.md:59-69`),
Sequences (`BuddyPoint_Sequences_draft_16.md:2160-2210`), `Decisions.md` (C1 decided; #5, #10, #11
open).

Every value the spec doesn't give is marked **[proposal]** with its reason.

## Requirements

### Event `creator.views_qualified`
1. A new event, `creator.views_qualified` v1. Its contract stays **planned** until the code PR,
   listed under "Planned" in `docs/events.md`. tripbuddy-backend sends it through its outbox (§1),
   signed with `EVENTS_SECRET` like every event (§3). It sends one event per post per Lao day,
   after that day ends. During the check (req. 26) it may send more events for the same post and
   day with a higher `revision`. Fix the counts this way; never edit an outbox row.
   ```json
   {
     "event_id": "9a4e2c71-5b3d-4f8e-a1c6-7d2b8e0f3a95",
     "type": "creator.views_qualified",
     "occurred_at": "2027-01-05T17:30:00Z",
     "data": {
       "post_id": "p_123",
       "user_id": "u_42",
       "metric": "reel_views_40s",
       "quantity": 412,
       "earn_day": "2027-01-05",
       "posted_at": "2026-12-28T04:10:00Z",
       "revision": 1
     }
   }
   ```
2. The fields:

   | Field | Rule |
   |---|---|
   | `post_id` | required, 1–128 bytes; the backend's post or Reel id |
   | `user_id` | required, non-empty; the post's creator, the same value as the JWT `sub` |
   | `metric` | required; `reel_views_40s` for a Reel, `photo_clicks_10s` for a photo post. These are the 00014 values (`00014_spend_and_creator_cash.sql:220`) and are fixed per post |
   | `quantity` | required integer, 0 to [1,000,000] **[proposal: a sanity bound; at 10,000 monthly users the whole app makes about 300,000 qualified views a month (Business:225), so more per post per day is a producer bug]**. It is the number of views or clicks of this post that qualified on `earn_day` |
   | `earn_day` | required, `YYYY-MM-DD`: the Lao day (Asia/Vientiane) on which those views qualified. It must be before the Lao date of the moment points receives the event (a finished day). It must not be before the Lao day of `posted_at` |
   | `posted_at` | required, RFC 3339 with offset: when the post was published. It opens the 60-day window (req. 8) and is fixed per post |
   | `revision` | required integer ≥ 1, per (`post_id`, `earn_day`). 1 is the first count. Each correction is one higher |
   | `occurred_at` | when the backend computed this count. The usual window applies: [5 min] ahead and [7 days] back (§4) |

3. Points answers 422 `VALIDATION_ERROR` and stores nothing in these cases. The relay dead-letters
   the event; fix it, then re-send it.
   - Malformed data or a field outside its rule.
   - `user_id`, `metric` or `posted_at` differs from the first count stored for that `post_id`.
   - A stored (`post_id`, `earn_day`, `revision`) has a different `quantity`.

### Rule checks
4. Points reads the kill switch `creator.earn` before the transaction (req. 21), as for posts. Then
   it runs these checks in this order, in one transaction:
   1. `already_processed`: this (`post_id`, `earn_day`, `revision`) is stored with the same count.
      Nothing changes.
   2. `month_closed`: the close of the Lao month of `earn_day` has run (req. 13). Nothing is
      stored. A later fix goes through a dispute (intent 0045).
   3. The (`post_id`, `earn_day`) is already decided: points stores the revision and answers
      `revised` when it is the highest revision so far, else `stale_revision`. It writes no money
      row. The close reads the highest revision (req. 14).
   4. Otherwise this count decides the day. Points stores the revision and the decision (req. 10),
      with the first outcome that applies:
      - `paused`: `creator.earn` was off;
      - `user_banned`: the creator is banned in `user_status` (intent 0017);
      - `not_eligible`: the creator wasn't eligible on the Lao day of `posted_at` (req. 7);
      - `outside_window`: `earn_day` is outside the 60-day window (req. 8);
      - `counted`.
5. A day decided as `paused`, `user_banned`, `not_eligible` or `outside_window` is **never paid**:
   not by a later revision, an unban, a switch turned back on, or the close
   **[proposal: the same rule as points (`docs/events.md` §4: "never paid later"); one decision
   per post and day keeps the close a pure sum]**.
6. `counted` with `quantity` > 0 writes one `creator_earnings` row in the same transaction, in the
   00014 shape (`:237-244`):
   - `kind` `post_day`;
   - `user_id` and `post_id`;
   - `earn_day`, `metric` and `quantity`;
   - `rate_lak`, the rate per unit (req. 11);
   - `amount_lak` = floor(`quantity` × `rate_lak`);
   - `idempotency_key` `post_day:<post_id>:<YYYY-MM-DD>`;
   - `created_by` `creator.views_qualified`;
   - `created_at` = now.

   `counted` with `quantity` 0 writes the decision but no money row. 00014 requires
   `quantity` > 0 (`:221`). A later revision may still raise the count, and the close pays it.
7. Eligibility comes from intent 0041 (`creator.eligibility_changed`). It answers "was this user
   an eligible creator on this Lao day?" A post earns when its creator was eligible on the Lao
   day of `posted_at`. From there it earns to its day 60, even if the creator later stops
   meeting the target (Business:227: "content already earning continues to its day 60").
   Intent 0041 gives this: the append-only table `creator_eligibility` (PK `user_id` + `version`,
   `effective_on` = the Lao day of the event's `occurred_at`). The pure module `internal/creator`
   offers `creator.EligibleOn(snapshot, day)`, and its adapter picks the snapshot in force on that
   day: the highest version with `effective_on` ≤ day. With no row, the user is not eligible.
   Eligible means a basis (`founding` or `target`) and `payout_ready`. `creatorcash` calls it
   with the Lao day of `posted_at`. The edge `creatorcash` → `creator` goes into
   `TestForbiddenEdges`.
8. The 60-day window runs from the Lao day of `posted_at` (day 1) to day 60, inclusive
   **[proposal: Business:231 says "only the first 60 days after posting count" without naming day
   1]**. Points owns this check. The backend may send later days, and they get `outside_window`.
9. The answer is 200 with EventResult (§4). `outcome` is one of the values in req. 4. `amount` is
   0, because no points move. A new field, `amount_lak`, holds the `post_day` amount, or 0 when no
   row was written. `rule_key`, `entry_id` and `action_day` are absent. The points pull feed (§8)
   never shows creator cash (Spec §5.1: "never shown as points", `:244`).

### Stored records
10. Three new append-only tables hold what the money rows are built from. They hold counts and
    decisions, never money, and the triggers refuse UPDATE, DELETE and TRUNCATE.
    - `creator_posts`: one row per `post_id`, with `user_id`, `metric`, `posted_at`, `event_id` and
      `created_at`. These are the fixed post facts of req. 3.
    - `creator_post_days`: one row per (`post_id`, `earn_day`), with:
      - `user_id`;
      - `outcome`, one of the five in req. 4.4;
      - `rate_lak`, the rate at decision time;
      - `entry_id`, the `post_day` row, null unless counted with `quantity` > 0;
      - `event_id` and `created_at`.
    - `creator_view_counts`: one row per (`post_id`, `earn_day`, `revision`), with `quantity`,
      `event_id` and `created_at`.

### Rates
11. Rates are settings of `cmd/api`, read at start **[proposal: env like
    `ADJUST_APPROVAL_THRESHOLD`; the values are open in #5, `Decisions.md:54`]**:

    | Setting | Default (Business:241-242, Spec A:424-425) | `rate_lak` stored |
    |---|---|---|
    | `CREATOR_REEL_RATE_LAK_PER_1000` | 5000 | 5.0000 per view |
    | `CREATOR_REEL_FLOOR_LAK_PER_1000` | 3000 | (floor, req. 15) |
    | `CREATOR_PHOTO_RATE_LAK` | 1.25 | 1.2500 per click |
    | `CREATOR_PHOTO_FLOOR_LAK` | 0.75 | (floor, req. 15) |
    | `CREATOR_MONTHLY_CAP_LAK` | 2000000 | (cap, req. 15; also read by the close) |

    Config refuses a start when:
    - a rate is ≤ 0;
    - a floor is above its rate;
    - a per-unit rate needs more than 4 decimals (`numeric(12,4)`);
    - the two floor-to-rate ratios differ.

    With the defaults both ratios are 0.6. One ratio keeps "rates drop equally" (Business:244)
    and "the same pay per second" (Business:237) true. Each decided day keeps the rate stored on
    its `creator_post_days` row. A changed setting applies only to days decided after the deploy.
    Finance changes rates from the 1st of a month **[proposal: open question 11]**.
12. The dashboard estimate is the sum of the creator's `post_day` rows. Days are not capped or cut
    one by one. Cap and budget are known only at close (req. 15). The app and staff views show the
    month estimate as min(estimate, cap) and label it "estimate" (req. 19).

### Month close
13. A new job, `cmd/creatorclose`, closes month M **[proposal: its own binary; `cmd/close`
    (intent 0031) closes the points ledger on the 1st, while this one runs on the 15th]**.
    - Env:
      - `DATABASE_URL` (role `points_app`);
      - `CREATOR_CLOSE_MONTH=YYYY-MM`, by default the previous Lao month;
      - `CREATOR_MONTHLY_BUDGET_LAK`, **required, no default** (X is open, Business:244). Without
        it the job exits 2 and writes nothing;
      - `CREATOR_MONTHLY_CAP_LAK` (req. 11).
    - It refuses (exit 2, nothing written) before 02:00 Lao time on the 15th of M+1
      **[proposal: Spec §5.1 `:246`, "final amount on the 15th"; 02:00 leaves the backend all of
      the 14th for corrections, and creators see the final amount on the 15th]**.
    - A k8s CronJob runs it at that time. The whole close of a month is one transaction. A
      re-run after success writes nothing and exits 0 ("already closed").
    - It writes:
      - one `creator_month_closes` row;
      - one `creator_month_lines` row per creator with a `counted` day in M;
      - one `month_close` row per such creator (00014:246-249, key
        `month_close:<user>:<YYYY-MM>`, `period_month` = the 1st of M, any sign, zero allowed);
      - one `creator_budget_holds` row per creator whose held amount is > 0.
14. Final count: for every `counted` day of M, the highest revision's `quantity`. Its full amount
    is floor(`quantity` × the day's `rate_lak`). A creator's full month A = the sum over their
    counted days. This is "checked views and clicks of month M, minus invalid ones"
    (Sequences:2195).
15. Cap, budget and hold, in this order. All arithmetic is exact integer or `numeric`, never
    float; each step rounds down to whole LAK.
    1. Cap: K = min(A, cap). The part over the cap is not owed, not held and never paid
       **[proposal: Business:246 makes 2,000,000 the most a creator earns in a month; capping
       first keeps one creator's views from cutting everyone else's rate]**.
    2. Budget B (X): E = the sum of K over all creators. When E ≤ B the factor is 1. Otherwise
       the factor is max(floor ratio, B ÷ E), and P = floor(K × factor). This is HowItWorks'
       `rate' = max(floor, rate × B ÷ E)` (`:65`, "our reading") with one ratio for both metrics
       (req. 11). Applying it to K rather than to each day: **[proposal: the cap is per month,
       so the cut must come after it]**.
    3. Hold: when the sum of P is still > B (the factor hit the floor), each creator's
       H = P − floor(P × B ÷ sum of P), and the rest is held **[proposal: in proportion to P;
       Business:244 says only "held for finance to decide"]**. Owed final F = P − H, so the sum
       of F ≤ B.
    4. The `month_close` row = F − the sum of that creator's `post_day` rows with `earn_day` in
       M. The creator's `creator_earnings` sum then holds exactly F for month M.
    5. The Founding guarantee (intent 0044) is decided after this close, from F. Its top-up is
       outside B and the cap **[proposal; 0044 owns it]**.
16. Lines and run row: `creator_month_lines` stores per creator A, K, P, H, F, the estimate and
    the `month_close` row id, with CHECKs K ≤ A, P ≤ K, F = P − H and H ≥ 0. `creator_month_closes`
    stores the budget, cap, both floor ratios, the sums of A, K, P, H and F, the factor as a
    fraction (numerator and denominator), `started_at` and `finished_at`. Both tables are
    append-only. Intent 0043 checks this row to know that M is closed.
17. Race between counts and the close: an event for month M takes a shared transaction-level
    advisory lock on M before req. 4.2. The close takes the exclusive one first. A count in flight
    finishes before the close reads, and any later count sees `month_closed`. So no corrected
    count is half in a close.

### Held overage
18. `creator_budget_holds` is a new table, not a `creator_earnings` kind. Held money isn't owed,
    and the table's sum is "the amount owed" (00014:209-211). A hold row there would have to be
    skipped by every reader: payout (0043), the D.9c report (`db/roles.sql:147`) and the
    dashboard. One row per (`period_month`, `user_id`) holds `amount_lak` > 0 and `created_at`,
    append-only.
    - Finance decides each hold once, through the two-person creator cash change flow of intent
      0045: a requester and a different approver. The decision goes into the new append-only
      table `creator_budget_hold_decisions`, PK `hold_id`, with `decision` (`release` or
      `cancel`), `approval_id`, `requested_by`, `decided_by` (CHECK ≠ `requested_by`), a
      `reason` of ≥ 5 characters, and `entry_id`.
    - A release writes, in the same transaction, a `creator_earnings` row of a new kind,
      `hold_release`: amount = the whole hold, > 0; `approval_id` and `reason` required; key
      `hold_release:<hold_id>`. Payout pays it like any owed row. The unique key and the PK let
      one hold be released at most once **[proposal: a new kind rather than `adjustment`, whose
      key is free, so a second release can't happen]**.
    - A cancel writes no money row.
    - The whole hold is released or cancelled, never part of it **[proposal]**.

### Read routes
19. App route `GET /api/v1/creator-cash/months/{YYYY-MM}` (Bearer JWT, user = `sub`)
    **[proposal: path outside `/buddy-points/` because this is not points]**. It returns:
    - per post and day: `post_id`, `earn_day`, `metric`, the latest `quantity`, `outcome` and
      `amount_lak` (the estimate);
    - the month: `estimate_lak` and `estimate_capped_lak`;
    - after the close: `full_lak`, `final_lak`, `held_lak` and `over_cap_lak`.

    LAK only, never points (Spec §5.1). The backend or app screen that shows it is not in this
    intent.
20. Staff API (`cmd/admin`):
    - `GET /api/v1/admin/creator-cash/closes` and `/closes/{YYYY-MM}` (`bp.report`): the run row
      and its lines.
    - `GET /api/v1/admin/creator-cash/creators/{user_id}?month=YYYY-MM` (`bp.read`): req. 19's
      view plus that creator's holds.
    - `GET /api/v1/admin/creator-cash/holds?decided=false` (`bp.report`).

    Points dashboard: a "Creator cash" screen with the month close (budget, factor, totals, holds)
    and one creator's days. It is built on intent 0040's sign-in. The release and cancel buttons
    belong to 0045.

### Kill switch
21. A new key, `creator.earn`, stops new creator cash earning: new days get `paused` (req. 4.4).
    It doesn't stop revisions of decided days, the close, hold decisions or payouts (`payout.all`,
    intent 0043). The key gets its own name **[proposal: creator cash is not a points earn rule;
    `earn.rule.creator_views` fits the grammar but would sit with the points earn keys that the
    `wallet_ledger_mismatch` playbook turns off (`ops/kill-switches.md`), and a points incident
    must not stop creator pay]**. `earn.category.create` doesn't stop it.
    - The migration seeds it **off**, with its `kill_switch_changes` line. A key with no row is
      on (intent 0002). A person turns it on after Legal answers #10 and #11 (`Decisions.md:59-60`)
      and intent 0041 is live **[proposal, like `earn.rule.sponsor_activity`, intent 0037]**.
    - `ops/kill-switches.md` gets its row and the text for creators. Intent 0043 fixes the
      `payout.all` row.

### Backend obligations
22. The backend decides what qualifies and sends only that. A **backend PR** is needed. Each rule
    cites Business §6.2 (`:231-233`) or Spec 0a (`:67`):
    - **Content** (whether a post can count at all): public, original and place-tagged (place
      ID, not free text, Spec 1a `:66`). A Reel is at least 1 minute long. A paid deal is
      labelled "Paid partnership". The backend sends nothing for a post that fails these rules.
    - **Reel view:** a watch of 40 s or more in one viewing. The app sends the final watch time
      when the viewer leaves the item (Spec `:67`).
    - **Photo click:** 10 s or more on the post (`duration_ms` ≥ 10,000).
    - **Source:** Home feed or Discover, meaning `for-you`, `following` and a new `discover`
      **[proposal: Spec `:67` names Home feed = `for-you` / `following` and adds `discover` and
      `link`; Business:232 names only Home feed and Discover, so `link`, `profile`, `search`,
      `sound` and `other` don't count]**.
    - **Viewer:** logged in, with a verified phone at view time, and not the post's creator.
    - **Once per person per post, ever:** a durable record, unique on (post, viewer). The
      Redis 5-minute dedup (`reels_service.py:62`) is not enough.
    - **Excluded:**
      - paid views (a paid placement or boost);
      - bot views (backend signals, to be defined);
      - views by a viewer who marked the post "Not interested" or reported it, at any time before
        the check ends **[proposal]**.
    - **Day:** the Lao day of the moment the view reached 40 s, or the click reached 10 s.
    - **Send:** revision 1 per (post, Lao day) with `quantity` > 0, after that day ends. Then a
      higher revision when the check removes or adds views, until the end of the 14th of M+1,
      Lao time **[proposal: req. 13]**. Also send counts for posts of creators who aren't eligible
      yet; points decides who is paid.
    - **Store:** the counts the backend sent, so it can answer a dispute (intent 0045).

## Design
- **Contract.** `contracts/events/creator.views_qualified.v1.schema.json` with vectors (valid,
  revision 2, quantity 0, missing `posted_at`, bad metric). The `docs/events.md` entry moves from
  "Planned" to live. The §4 outcome list and `contracts/http/api.openapi.json` (EventResult
  outcomes and `amount_lak`) change, then `make openapi`. `admin.openapi.json` gets req. 20.
- **Migration** (the next free number at build time; 00028 is the highest on `develop`):
  - the tables of req. 10, 16 and 18, each with the `money_append_only` triggers (00014);
  - `creator_earnings`: drop and re-add the kind CHECK with `hold_release`, the sign CHECK
    (`hold_release` > 0), `creator_earnings_approval` and `creator_earnings_reason` (both now
    include `hold_release`). 00014 itself is not edited;
  - `kill_switches_key_check` re-added with `creator\.earn`, plus the seed (req. 21);
  - grants:
    - `points_app`: SELECT and INSERT on the req. 10, 16 and 18 tables (it already has
      `creator_earnings`, `roles.sql:139`);
    - `points_admin`: SELECT on all of them, INSERT on `creator_budget_hold_decisions`;
    - `points_report`: SELECT on closes, lines, holds and decisions.
- **Code** (module first, ARCHITECTURE.md). A new module, `internal/creatorcash`:
  - pure rules: rates and config check, the window, the outcome order and the close math
    (req. 14-15), with table tests;
  - `pgrepo` with its sqlc package `creatorcashdb` from `db/queries/creator_cash.sql`;
  - `handler` for req. 19-20.

  The event route's dispatcher hands the new type to it. `internal/arch_test.go` gets the edges
  the plan needs, and `cmd/creatorclose` does the wiring only. `internal/platform/config` gets
  `LoadCreatorClose` and the `cmd/api` rate settings.
- **Ops.** `ops/creator-close.md`: schedule, budget input, exit codes, re-run. `ops/report.md:34`
  wrongly says `creator_earnings` lives in tripbuddy-backend; it is in 00014, so fix it.

## Money and security check
- **Append-only:** `creator_earnings` (00014:285-292) and every new table (triggers).
- **Never below 0:** `post_day` rows are > 0. A `month_close` row may be negative, when
  corrections, the cap or the budget lower the estimate, but it brings the month to F, and F ≥ 0.
  So this intent never takes a creator's sum below 0. Payouts and deductions are intents 0043
  and 0045.
- **Unique keys:** `post_day:<post>:<day>`, `month_close:<user>:<YYYY-MM>` and
  `hold_release:<hold_id>`, plus the PKs on posts, days, revisions, closes, lines and holds, and
  `event_id` in `inbound_events`. A retry or re-run writes nothing twice.
- **One transaction:** one per event (inbound row, revision, decision, `post_day`), one per close,
  and one per hold decision.
- **Integers:** LAK is bigint, and rates and the factor are `numeric` or an integer fraction.
- **Lao day:** `earn_day`, the 60-day window and the month are Lao dates, stored UTC.
- **Who:**
  - events: tripbuddy-backend only (HMAC `EVENTS_SECRET`, nonce, `RequireSigned`);
  - the close: the CronJob (`points_app`);
  - reads: the creator (own `sub`) and staff (`bp.read`, `bp.report`);
  - hold decisions: two different staff (0045).

  Every event is stored in `inbound_events`. Every switch change goes in `kill_switch_changes`
  and the audit log.

## Areas of concern
- **The estimate can be higher than the final.** The cap, a rate cut down to 0.6, and
  corrections all lower it after the creator has seen it. Labelling it "estimate" is the only
  guard. Owner: product owner.
- **Late corrections are lost.** A count after the close gets `month_closed`. The only path is a
  dispute (0045). Owner: Finance.
- **Dead-letter beyond [7 days].** A backend outage longer than the `occurred_at` window
  dead-letters counts. A re-queued body stays too old, so the backend must emit a new event (new
  `event_id`, fresh `occurred_at`, same revision and count). Owner: backend lead.
- **Payout readiness gates earning.** Under 0041, a creator who isn't `payout_ready` on the
  posting day is not eligible, so that post never earns, even after the creator's KYC passes.
  Owner: product owner (intent 0041).
- **One transaction per close.** At hundreds of creators this is small [inference: Business:225
  sizes the app at 10,000 monthly users]. Owner: tech lead.
- **Bans.** Days decided `user_banned` never pay (req. 5). Spec §3.2 holds earnings already owed
  for [90 days] or until a timed ban ends (`BuddyPoint_Spec_draft_16.md:194-197`); that hold is on
  payout (0043), not here. Owner: product owner.
- **Qualification is a backend promise.** Points trusts the counts. Fraud found later goes
  through `fraud_deduction` (0045). Owner: backend lead and product owner.

## Open questions carried from intent.md
1. Budget X (Finance; no default, the close refuses without it).
2. The rate-drop formula (Finance; HowItWorks' reading, applied once at close).
3. Cap before budget, with the guarantee after both (Finance).
4. Proportional split of the hold (Finance).
5. No pay for days during a ban or a switch-off (product owner).
6. Sources `for-you`, `following` and `discover` (product owner and backend lead).
7. Meaning of "reported" and "Not interested" (product owner).
8. Views by other creators count (product owner).
9. Day 1 is the Lao posting day (product owner).
10. The check ends on the 14th and the close runs on the 15th at [02:00] Lao time (Finance and
    backend lead).
11. Rate changes only from the 1st (Finance).
12. Deleted or private posts keep their counted days (product owner).
13. The key `creator.earn` (tech lead).
