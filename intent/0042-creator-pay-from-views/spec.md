# Spec: Pay creators cash from qualified views and clicks (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (its rules applied to LAK in `creator_earnings`;
Spec Appendix B, §6); `docs/events.md` §3–§6; intents 0002, 0017, 0018, 0037.

Sources, all in `tripbuddy-point/draft_16/` at commit `ae8e7fc` (every spec-repo line number in
this file is at that commit):
- Business §6 (`BuddyPoint_RewardMechanism_draft_16.md:214-248`) and #22 (`:458`);
- Spec §5.1 (`BuddyPoint_Spec_draft_16.md:238-251`), Appendix A (`:423-428`) and B.3 (`:510`);
- HowItWorks 1.5 (`BuddyPoint_HowItWorks_draft_16.md:59-69`);
- Sequences (`BuddyPoint_Sequences_draft_16.md:2160-2210`);
- `Decisions.md` (C1 decided at `:151`; #5, #10 and #11 open at `:54`, `:59-60`).

Every value the sources don't give is marked **[proposal]** with its reason. Rules that the
creator cash intents 0041-0046 share are cited to the intent that owns them (for example
"0041 req. 6").

## Build order
0041 → 0042 → 0045 → 0043 → 0044 → 0046. Each code PR takes the next free migration number at
build time and renumbers on rebase. Run `make check` after every rebase.
- 0042 needs 0041's tables, its `creators` lock (`creator/pgrepo.LockCreator`, with 0041's
  `db/roles.sql` grant) and `creator.EligibleOn`.
- 0045, 0043, 0044 and 0046 build on 0042's tables, the `creatorcash` service (0044, 0045) and
  the "creator cash kinds and switches" migration (req. 22).

## Requirements

### Event `creator.views_qualified`
1. A new event, `creator.views_qualified` v1. Its contract stays **planned** until the code PR and
   is listed under "Planned" in `docs/events.md`. tripbuddy-backend sends it through its outbox
   (§1), signed with `EVENTS_SECRET` like every event (§3).
   - It sends one event per post per Lao day, after that day ends.
   - During the check (req. 13, 23) it may send more events for the same post and day, each with a
     higher `revision`. Counts are fixed this way, never by editing an outbox row.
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
   | `post_id` | required, 1–128 bytes **[proposal: `post.created` and `post.deleted` say only "non-empty" (`docs/events.md:201`, `:321`); the bound matches `activity_id` in intent 0037]**; the backend's post or Reel id |
   | `user_id` | required, non-empty; the post's creator, the same value as the JWT `sub` |
   | `metric` | required; `reel_views_40s` for a Reel, `photo_clicks_10s` for a photo post. These are the 00014 values (`00014_spend_and_creator_cash.sql:220`), fixed per post |
   | `quantity` | required integer, 0 to [1,000,000] **[proposal: a sanity bound. At 10,000 monthly users the whole app makes about 300,000 qualified views a month (Business:225), so more per post per day is a producer bug]**. It counts this post's views or clicks that qualified on `earn_day` |
   | `earn_day` | required, `YYYY-MM-DD`: the Lao day (Asia/Vientiane) on which those views qualified. It must be before the Lao date on which points receives the event, so the day is over. It must not be before the Lao day of `posted_at` |
   | `posted_at` | required, RFC 3339 with offset: when the post was published. It opens the 60-day window (req. 8) and is fixed per post |
   | `revision` | required integer ≥ 1, per (`post_id`, `earn_day`). The first count is 1, and each correction is one higher |
   | `occurred_at` | when the backend computed this count. The usual window applies: [5 min] ahead and [7 days] back (`docs/events.md:105`) |

3. Points answers 422 `VALIDATION_ERROR` and stores nothing in these cases. The relay dead-letters
   the event. Fix it, then re-send it.
   - Malformed data, or a field outside its rule.
   - `user_id`, `metric` or `posted_at` differs from what `creator_posts` stores for that
     `post_id`.
   - A stored (`post_id`, `earn_day`, `revision`) has a different `quantity`.

### Rule checks
4. Points reads the kill switch `creator.earn` before the transaction (req. 21), as it does for
   posts. Then it runs these checks in one transaction, in this order:
   1. `already_processed`: this (`post_id`, `earn_day`, `revision`) is stored with the same count.
      Nothing changes.
   2. `month_closed`: the close of the Lao month of `earn_day` has run (req. 13). Nothing is
      stored. A later fix goes through a dispute (intent 0045).
   3. The (`post_id`, `earn_day`) is already decided. Points stores the revision and writes no
      money row. It answers `revised` when this is the highest revision so far, otherwise
      `stale_revision`. The close reads the highest revision (req. 14).
   4. Otherwise this count decides the day. Points stores the revision and the decision (req. 10),
      with the first outcome that applies:
      - `paused`: `creator.earn` was off;
      - `user_banned`: the creator is banned in `user_status` (intent 0017);
      - `not_eligible`: `creator_posts.eligible` is false (req. 7);
      - `outside_window`: `earn_day` is outside the 60-day window (req. 8);
      - `counted`.
5. A day decided as `paused`, `user_banned`, `not_eligible` or `outside_window` is **never paid**.
   That holds for a later revision, an unban, a switch turned back on and the close
   **[proposal: the same rule as points ("never paid later", `docs/events.md:139`); one decision
   per post and day keeps the close a pure sum]**.
6. `counted` with `quantity` > 0 writes one `creator_earnings` row in the same transaction, in the
   00014 shape (`:237-244`):
   - `kind` `post_day`, `user_id`, `post_id`, `earn_day`, `metric` and `quantity`;
   - `rate_lak`, the rate per unit (req. 11);
   - `amount_lak` = floor(`quantity` × `rate_lak`);
   - `idempotency_key` `post_day:<post_id>:<YYYY-MM-DD>`;
   - `created_by` `creator.views_qualified`, and `created_at` = now.

   `counted` with `quantity` 0 writes the decision but no money row: 00014 requires `quantity` > 0
   (`:221`). A later revision may still raise the count, and the close pays it.
7. **Eligibility is decided once per post** (0041 req. 8).
   - On a post's first count, points calls intent 0041's `creator.EligibleOn(s *creator.Snapshot,
     day)` for the Lao day of `posted_at`. 0041's adapter picks the snapshot in force on that day
     from the append-only `creator_eligibility`: the highest `version` with `effective_on` ≤ day.
     With no row, the user is not eligible.
   - Points stores the answer on `creator_posts` with that first count: `eligible`,
     `eligibility_basis` (`founding`, `target` or `none`) and `eligibility_version`. `eligible` is
     true exactly when the basis is `founding` or `target`. Every later day and revision of the
     post reuses it.
   - So a late snapshot never flips a post's remaining days, and a dispute can show which snapshot
     applied. A post earns to its day 60, even if the creator later stops meeting the target
     (Business:227: "content already earning continues to its day 60").

   **`payout_ready` does not gate earning: Business #22**, decided by the owner 2026-12-09
   (`tripbuddy-point` ae8e7fc, `BuddyPoint_RewardMechanism_draft_16.md:458`; Business `:227` and
   Spec `:206`, `:247` now say the same). It was intent 0041 open question 3.
   It is a payout-only gate: "identity check before the first payout" (Spec `:247`).
   - A post earns from its first day if the creator has a basis (`founding` or `target`) on the
     Lao posting day, whether or not the identity check has passed.
   - `not_eligible` never means "not payout ready".
   - The cash is owed as usual. Intent 0043's `not_payout_ready` rule holds it from payout until
     the check passes.
8. The 60-day window runs from the Lao day of `posted_at` (day 1) to day 60, inclusive
   **[proposal: Business:231 says "only the first 60 days after posting count" without naming day
   1]**. Points owns this check. The backend may send later days, and they get `outside_window`.
9. The answer is 200 with EventResult (§4). `outcome` is one of the values in req. 4. `amount` is
   0, because no points move. A new field, `amount_lak`, holds the `post_day` amount, or 0 when no
   row was written. `rule_key`, `entry_id` and `action_day` are absent. The points pull feed (§8)
   never shows creator cash (Spec §5.1: "never shown as points", `:244`).

### Stored records
10. Three new append-only tables hold what the money rows are built from. They hold counts and
    decisions, never money. Their triggers refuse UPDATE, DELETE and TRUNCATE.
    - `creator_posts`: one row per `post_id`, with `user_id`, `metric`, `posted_at`, `eligible`,
      `eligibility_basis`, `eligibility_version` (null when no snapshot exists), `event_id` and
      `created_at`. These are the fixed post facts of req. 3 and req. 7.
    - `creator_post_days`: one row per (`post_id`, `earn_day`), with:
      - `user_id`;
      - `outcome`, one of the five in req. 4.4;
      - `rate_lak`, the rate when the day was decided;
      - `entry_id`, the `post_day` row, null unless counted with `quantity` > 0;
      - `event_id` and `created_at`.
    - `creator_view_counts`: one row per (`post_id`, `earn_day`, `revision`), with `quantity`,
      `event_id` and `created_at`.

### Rates
11. The rates and floors are settings, read by both `cmd/api` and `cmd/creatorclose`
    **[proposal: env like `ADJUST_APPROVAL_THRESHOLD`; the values are open in #5,
    `Decisions.md:54`]**:

    | Setting | Default (Business:241-242, Spec A:424-425) | Stored as |
    |---|---|---|
    | `CREATOR_REEL_RATE_LAK_PER_1000` | 5000 | `rate_lak` 5.0000 per view |
    | `CREATOR_REEL_FLOOR_LAK_PER_1000` | 3000 | the floor, req. 15 and 16 |
    | `CREATOR_PHOTO_RATE_LAK` | 1.25 | `rate_lak` 1.2500 per click |
    | `CREATOR_PHOTO_FLOOR_LAK` | 0.75 | the floor, req. 15 and 16 |
    | `CREATOR_MONTHLY_CAP_LAK` | 2000000 | the cap, req. 15 and 16 |

    One config check serves both binaries. It refuses to start when:
    - a rate is ≤ 0;
    - a floor is above its rate;
    - a per-unit rate needs more than 4 decimals (`numeric(12,4)`);
    - the two floor-to-rate ratios differ.

    With the defaults both ratios are 0.6. One ratio keeps "rates drop equally" (Business:244)
    and "the same pay per second" (Business:237) true. Each decided day keeps the rate stored on
    its `creator_post_days` row, so a changed setting applies only to days decided after the
    deploy. Finance changes rates from the 1st of a month **[proposal: open question 11]**.
12. The dashboard estimate is the sum of the creator's `post_day` rows. Days are not capped or cut
    one by one, because cap and budget are known only at close (req. 15). The app and staff views
    show the month estimate as min(estimate, cap) and label it "estimate" (req. 19).

### Month close
13. A new job, `cmd/creatorclose`, closes month M **[proposal: its own binary. `cmd/close`
    (intent 0031) closes the points ledger on the 1st; this one runs on the 15th]**.
    - Env:
      - `DATABASE_URL` (role `points_app`);
      - `CREATOR_CLOSE_MONTH=YYYY-MM`, by default the previous Lao month;
      - `CREATOR_MONTHLY_BUDGET_LAK`, **required, no default** (X is open, Business:244);
      - the five rate, floor and cap settings of req. 11, with the same config check.
    - It refuses and writes nothing (exit 1, as `cmd/close` does, `cmd/close/main.go:25,33`) when:
      - a setting is missing or invalid;
      - it is before 02:00 Lao time on the 15th of M+1 **[proposal: Spec §5.1 (`:246`) gives
        "final amount on the 15th"; 02:00 leaves the backend all of the 14th for corrections, and
        creators see the final amount on the 15th]**.
    - A k8s CronJob runs it at that time. The whole close of a month is one transaction.
    - It writes:
      - one `creator_month_closes` row;
      - one `creator_month_lines` row per creator with a `counted` day in M;
      - one `month_close` row per such creator (00014:246-249, key `month_close:<user>:<YYYY-MM>`,
        `period_month` = the 1st of M, any sign, zero allowed);
      - one `creator_budget_holds` row per creator whose held amount is > 0.
    - A re-run after success writes nothing and exits 0 ("already closed").
    - It does **not** run the Founding guarantee. Intent 0044's own job, `cmd/guarantee`,
      runs after this close and refuses while `creator_month_closes` has no row for M.
14. Final count: for every `counted` day of M, the `quantity` of the highest revision. A day's full
    amount is floor(`quantity` × the day's `rate_lak`). A creator's full month A is the sum over
    their counted days. This is "checked views and clicks of month M, minus invalid ones"
    (Sequences:2195).
15. Cap, budget and hold, in this order. All arithmetic is exact integer or `numeric`, never float.
    Each step rounds down to whole LAK.
    1. Cap: K = min(A, cap). The part over the cap is not owed, not held and never paid
       **[proposal: Business:246 makes 2,000,000 the most a creator earns in a month. Capping
       first keeps one creator's views from cutting everyone else's rate]**.
    2. Budget B (X): E = the sum of K over all creators. When E ≤ B, the factor is 1. Otherwise the
       factor is max(floor ratio, B ÷ E), and P = floor(K × factor). The floor ratio comes from the
       floor settings the close reads (req. 11) and is stored on the run row (req. 16). This is
       HowItWorks' `rate' = max(floor, rate × B ÷ E)` (`:65`, "our reading"), with one ratio for
       both metrics **[proposal: applied to K, not to each day, because the cap is per month and
       the cut must come after it]**.
    3. Hold: when the sum of P is still > B (the factor hit the floor), each creator's held amount
       is H = P − floor(P × B ÷ sum of P) **[proposal: in proportion to P. Business:244 says only
       "held for finance to decide"]**. The owed final is F = P − H, so the sum of F ≤ B.
    4. The `month_close` row = F − the sum of that creator's `post_day` rows with `earn_day` in M.
       The creator's `creator_earnings` rows for month M then add up to exactly F.
    5. The cost of capping first (for Finance, open question 3): at the floor, a capped
       creator gets floor(2,000,000 × 0.6) = 1,200,000. Under HowItWorks' order (`:65`, then the
       cap at `:66`), the same creator gets up to 2,000,000 whenever their views at the cut rate
       still exceed the cap. Which order to use is a Finance choice.
    6. The guarantee (intent 0044) comes after this close, from F, outside B and the cap. 0044
       owns it.
16. Lines and run row.
    - `creator_month_lines` stores, per creator: A, K, P, H, F, the estimate, and the id of the
      `month_close` row. Its CHECKs are K ≤ A, P ≤ K, H ≥ 0 and F = P − H.
    - `creator_month_closes` (PK `period_month`) stores:
      - the budget and the cap;
      - the four rates and floors, and the floor ratio;
      - the sums of A, K, P, H and F;
      - the factor as a fraction (numerator and denominator);
      - `started_at` and `finished_at`.
    - Both tables are append-only. Intent 0043 checks the run row to know M is closed, and intent
      0044's job checks it before it runs.
17. Locks (0041 req. 6).
    - A count for month M runs in the event transaction. The `inbound_events` row comes first,
      as for every event (`internal/ledger/service.go:149`). The count then takes a shared
      transaction-level advisory lock on M. After that it takes the creator's `creators` row
      `FOR UPDATE` through `creator/pgrepo.LockCreator`. 0041's `db/roles.sql` change grants
      `points_app` `UPDATE (updated_at)` for it. With no `creators`
      row, `EligibleOn` already says "not eligible", so nothing owed is written and no row is
      inserted.
    - The close takes the exclusive advisory lock on M first, then every creator's `creators` row
      of M, in `user_id` order.
    - The order matches 0041 req. 6. In the event transaction the `inbound_events` row comes
      first. The month advisory lock comes before the `creators` row. Intents 0043, 0044, 0045
      and 0046 never take the month lock, so there is no cycle.
    - A count in flight finishes before the close reads. A later count sees `month_closed`. So no
      correction is ever half in a close.

### Held overage
18. Held money is recorded in a new table, `creator_budget_holds`, not as a `creator_earnings`
    kind.
    - Why: held money isn't owed, and the sum of `creator_earnings` is "the amount owed"
      (00014:209-211). A hold row there would have to be skipped by every reader: payout (0043),
      the D.9c report (`db/roles.sql:147`) and the dashboard.
    - Shape: `id` bigserial PK, `period_month`, `user_id`, `amount_lak` > 0, `created_at`; UNIQUE
      (`period_month`, `user_id`). It is append-only and never updated.
    - Finance decides each hold once, through intent 0045's creator cash request, as 0045
      specifies (0045 req. 8-10):
      - `adjustment_requests.hold_id` references the hold. It is set only when `creator_kind` is
        `hold_release` or `cancel_hold`.
      - A unique index on `hold_id`, over `pending` and `approved` requests, means a hold has at
        most one live request and is decided once. A rejected, withdrawn or expired request frees
        it again.
      - The request's amount is set by the server to the hold's `amount_lak`. The request is
        refused with 409 `HOLD_DECIDED` or `HOLD_PENDING` when it can't proceed.
      - The rules are those of every creator cash request: a `bp.adjust` requester and a
        different `bp.approve` approver, step-up, [72 h] expiry, withdraw, `SAME_APPROVER` and
        `SELF_ADJUSTMENT`. The `creators` row is locked first (0041 req. 6, 0045 req. 10).
    - A hold is **open** while no approved request with its `hold_id` exists.
    - An approved `hold_release` writes at most one `creator_earnings` row. The writer is the
      `creatorcash` service, run inside 0045's approval transaction through
      `creatorcash/pgrepo.WithTx` (edge `adjust → creatorcash`):
      - kind `hold_release`, `amount_lak` = the netted amount below (> 0 when written);
      - `approval_id` = the request id, a reason of ≥ 5 characters;
      - key `hold_release:<hold_id>`.

      Payout pays it like any owed row. The unique key lets a hold be released at most once
      **[proposal: a new kind rather than `adjustment`, whose key is free]**.
    - The netting comes from intent 0044 (req. 13) and lives in the same writer, so a creator is
      not paid twice for one month:
      - The writer works from the hold H of month M and an approved guarantee line for M with
        top-up T.
      - With such a line, the release pays H − min(H, T).
      - Without a line, it pays H.
      - When the netted amount is 0, no money row is written. The request is still approved as
        the release decision, with no entry. 0045 allows this as it does for `cancel_hold`.
      - While M's guarantee line is pending, the release is refused with 409
        `GUARANTEE_PENDING`.

      This order is 0044's **[proposal]**.
    - The hold-release writer reads the guarantee line under the creator's `creators` lock
      (`LockCreator`), and 0044's `cmd/guarantee` takes the same lock before it reads F and the
      hold releases (0044, "Job `cmd/guarantee`"). So either the release sees the line, or the
      job sees the release.
    - An approved `cancel_hold` writes no money row.
    - A hold is released or cancelled whole, never in part **[proposal]**. Only the netting
      above lowers what a release pays.

### Read routes
19. App route `GET /api/v1/creator-cash/months/{YYYY-MM}` (Bearer JWT, user = `sub`)
    **[proposal: the path sits outside `/buddy-points/` because this is not points]**. It returns:
    - per post and day: `post_id`, `earn_day`, `metric`, the latest `quantity`, `outcome` and
      `amount_lak` (the estimate);
    - for the month: `estimate_lak` and `estimate_capped_lak`;
    - after the close: `full_lak`, `final_lak`, `held_lak` and `over_cap_lak`.

    The route shows LAK only, never points (Spec §5.1). The backend or app screen that shows it is
    not in this intent.
20. Staff API (`cmd/admin`), with permissions **[proposal: `bp.report` for money totals across
    creators, as for the monthly report; `bp.read` for one creator, as for one wallet]**:
    - `GET /api/v1/admin/creator-cash/closes` and `/closes/{YYYY-MM}` (`bp.report`): the run row
      and its lines;
    - `GET /api/v1/admin/creator-cash/creators/{user_id}?month=YYYY-MM` (`bp.read`): the view of
      req. 19, plus that creator's holds and their state;
    - `GET /api/v1/admin/creator-cash/holds?state=open` (`bp.report`).

    The points dashboard gets a "Creator cash" screen, built on intent 0040's sign-in. It shows
    the month close (budget, factor, totals, holds) and one creator's days. The holds list has
    Release and Cancel buttons. They call 0045's `POST /api/v1/admin/adjustments` with target
    `creator_cash`.

### Kill switch
21. A new key, `creator.earn`, stops new creator cash earning: new days get `paused` (req. 4.4).
    - It doesn't stop revisions of decided days, the close, hold decisions or payouts
      (`payout.all`, intent 0043). `earn.category.create` doesn't stop it.
    - The key gets its own name **[proposal]**. Creator cash is not a points earn rule.
      `earn.rule.creator_views` would fit the grammar, but it would sit with the points earn keys
      that the `wallet_ledger_mismatch` playbook turns off (`ops/kill-switches.md:34`). A points
      incident must not stop creator pay.
    - The migration seeds it **off** (req. 22), with its `kill_switch_changes` line. A key with no
      row is on (intent 0002). A person turns it on after Legal answers #10 and #11
      (`Decisions.md:59-60`) and intent 0041 is live **[proposal: as `earn.rule.sponsor_activity`
      in intent 0037]**.
    - `ops/kill-switches.md` gets its row. Intent 0043 fixes the `payout.all` row.

### Migration "creator cash kinds and switches"
22. 0042 owns **one** migration that sets every new `creator_earnings` kind of the 0b intents and
    both creator switch keys. 0044 and 0046 state the rules they need and refer to it; they never
    redefine these CHECKs or keys. 00014 is never edited. The CHECKs are dropped and re-added, as
    00021 did for `kill_switches_key_check` (`00021_funder_accounts.sql:45-46`).
    - `creator_earnings_kind_check`: `post_day`, `migration`, `month_close`, `payout`,
      `fraud_deduction`, `adjustment`, `hold_release` (0042), `guarantee_topup` (0044) and
      `to_points` (0046).
    - `creator_earnings_sign_by_kind`:
      - `post_day`, `migration`, `hold_release` and `guarantee_topup` are > 0;
      - `payout`, `fraud_deduction` and `to_points` are < 0;
      - `adjustment` is ≠ 0;
      - `month_close` takes any sign.
    - `creator_earnings_approval`: `approval_id` is set exactly for `payout`, `fraud_deduction`,
      `adjustment`, `hold_release` and `guarantee_topup`. So `to_points` has none.
    - `creator_earnings_reason`: a reason of ≥ 5 characters for `fraud_deduction`, `adjustment`,
      `migration`, `hold_release`, `guarantee_topup` and `to_points`.
    - `creator_earnings_month_close`: `(kind IN ('month_close', 'guarantee_topup')) =
      (period_month IS NOT NULL)`. The key is `month_close:<user>:<YYYY-MM>` or
      `guarantee_topup:<user>:<YYYY-MM>`.
    - New `creator_earnings_guarantee_topup`: `kind <> 'guarantee_topup' OR approval_id =
      idempotency_key` (0044 req. 11: the line is the approval record).
    - New `creator_earnings_to_points`: `kind <> 'to_points' OR (idempotency_key = 'to_points:' ||
      user_id AND created_by = 'system')` (0046 req. 7).
    - `hold_release` keeps the existing prefix rule (`idempotency_key LIKE kind || ':%'`), and
      0045's request carries the `hold_id`.
    - `kill_switches_key_check` re-added with `creator\.earn` and `creator\.guarantee` (on top of
      00021:46). `internal/killswitch/killswitch.go` `KeyPattern` (`:21-23`) changes in the same PR,
      because the vocabulary test compares it with the CHECK (`:18`). Both keys are seeded **off**,
      each with its `kill_switch_changes` row.

### Backend obligations
23. The backend decides what qualifies and sends only that. A **backend PR** is needed.
    - **Content** (whether a post can count at all, Business:231): public, original and
      place-tagged (a place ID, not free text, Spec 1a `:66`). A Reel is at least 1 minute long.
      A paid deal is labelled "Paid partnership". The backend sends nothing for a post that fails
      these rules.
    - **Reel view** (Business:232): a watch of 40 s or more in one viewing. The app sends the final
      watch time when the viewer leaves the item (Spec `:67`).
    - **Photo click** (Business:233): 10 s or more on the post (`duration_ms` ≥ 10,000).
    - **Source:** Home feed or Discover, meaning `for-you`, `following` and a new `discover`
      **[proposal: Spec `:67` names Home feed = `for-you` / `following` and adds `discover` and
      `link`; Business:232 names only Home feed and Discover, so `link`, `profile`, `search`,
      `sound` and `other` don't count]**. Today the Reel call stores only `for-you`, `profile`,
      `search`, `following`, `sound` and `other`; any other source is stored as `other`
      (`reels_service.py:789-792`, `feed.py:33`).
    - **Viewer:** logged in, with a verified phone at view time (Spec `:67`), and not the post's
      creator (Business:232).
    - **Once per person per post, ever** (Business:232, "once per person per Reel ever"): a durable
      record, unique on (post, viewer). The Redis 5-minute dedup (`reels_service.py:62`) is not
      enough.
    - **Excluded** (Business:232):
      - paid views (a paid placement or boost);
      - bot views (backend signals, still to be defined);
      - views by a viewer who marked the post "Not interested" or reported it, at any time before
        the check ends **[proposal]**.
    - **Day:** the Lao day of the moment the view reached 40 s or the click reached 10 s.
    - **Send:**
      - revision 1 per (post, Lao day) with `quantity` > 0, after that day ends;
      - a higher revision when the check removes or adds views, until the end of the 14th of M+1,
        Lao time **[proposal: req. 13]**;
      - counts for posts of creators who aren't eligible yet too, because points decides who is
        paid.
    - **Store:** the counts the backend sent, so it can answer a dispute (intent 0045).

## Design
- **Contract.** `contracts/events/creator.views_qualified.v1.schema.json`, with vectors: valid,
  revision 2, quantity 0, missing `posted_at`, bad metric.
  - The `docs/events.md` entry moves from "Planned" to live.
  - The §4 outcome list and `contracts/http/api.openapi.json` (EventResult outcomes and
    `amount_lak`) change, then `make openapi`.
  - `admin.openapi.json` gets req. 20.
- **Migrations** (the next free numbers at build time; 00028 is the highest on `develop`):
  - "creator cash kinds and switches" (req. 22);
  - the tables of req. 10, 16 and 18, each with the `money_append_only` triggers (00014);
  - grants, all as changes to `db/roles.sql`. It revokes everything and is re-run after every
    migrate, so no migration holds a GRANT:
    - `points_app`: SELECT and INSERT on the req. 10, 16 and 18 tables (it already has
      `creator_earnings`, `roles.sql:139`);
    - `points_admin`: SELECT on all of them;
    - `points_report`: SELECT on closes, lines and holds.
- **Modules, shared by intents 0041-0046 (0041 spec, "Module edges").** These are service
  packages, checked by `internal/arch_test.go` `TestForbiddenEdges`:

  | Module | May import (new edges in bold) |
  |---|---|
  | `creator` (0041) | nothing |
  | `creatorcash` (0042, 0044) | **creator**, **earn**, **audit** |
  | `adjust` (0045) | ledger, audit, earn (existing), **creatorcash**, **creator** |
  | `payout` (0043) | **creator**, **audit** |
  | `ledger` (0046) | earn (existing), **creator** |

  - `internal/creatorcash` owns pay from views, the month close, holds and intent 0044's
    guarantee. Its pure package holds the rates and config check, the window, the outcome order
    and the close math (req. 14-15), with table tests. `internal/creatorcash/handler` serves
    req. 19-20.
  - **Creator events reach their module through ports, not imports.** The ledger's event handler
    gets `creator.eligibility_changed` and `creator.views_qualified` through a narrow port called
    inside the event transaction, wired in `cmd/api`. `Switches` is different, because it is read
    before the transaction. There is no `ledger → creatorcash` edge.
  - **The writer rule.** Each adapter inserts only the `creator_earnings` kinds its module owns,
    with its own sqlc queries:
    - `creatorcash/pgrepo` (sqlc package `creatorcashdb` from `db/queries/creator_cash.sql`):
      `post_day`, `month_close`, `guarantee_topup`, `hold_release`, `adjustment` and
      `fraud_deduction`. 0045's approval runs `creatorcash` service calls inside
      `adjust/pgrepo`'s transaction through `creatorcash/pgrepo.WithTx`. This is the pattern of
      `ledger/pgrepo.WithTx` + `ApplyAdjustment`.
    - `payout/pgrepo`: `payout`.
    - `ledger/pgrepo`: `migration` (it exists) and `to_points`.
  - **The `creators` row lock** lives in `creator/pgrepo` (`EnsureCreator`, `LockCreator`).
    `creatorcash/pgrepo` calls `LockCreator`; an adapter may call another adapter. 0042 never
    inserts a missing `creators` row. Only three callers use `EnsureCreator`: 0041's handler,
    0045's approval and 0046's return. An old creator-points holder usually has no row, and their
    cash must not be forfeited.
  - `cmd/creatorclose` and `cmd/api` do the wiring only. `internal/platform/config` gets
    `LoadCreatorClose` and the shared rate settings.
- **Ops.** `ops/creator-close.md` covers the schedule, the budget input, the exit codes and the
  re-run. `ops/report.md:34` wrongly says `creator_earnings` lives in tripbuddy-backend; it is in
  00014, so fix that line.

## Money and security check
- **Append-only:** `creator_earnings` (00014:285-291) and every new table (triggers).
- **Never below 0:** `post_day` rows are > 0. A `month_close` row may be negative when
  corrections, the cap or the budget lower the estimate, but it brings the month to F, and F ≥ 0.
  So this intent never takes a creator's sum below 0. Payouts and deductions are intents 0043 and
  0045, under the same `creators` lock (0041 req. 6).
- **Unique keys:** `post_day:<post>:<day>`, `month_close:<user>:<YYYY-MM>` and
  `hold_release:<hold_id>`; the PKs on posts, days, revisions, closes, lines and holds; and
  `event_id` in `inbound_events`. A retry or a re-run writes nothing twice.
- **One transaction:** one per event (inbound row, revision, decision and `post_day`), one per
  close, and one per hold decision (0045).
- **Integers:** LAK is bigint. Rates and the factor are `numeric` or an integer fraction.
- **Lao day:** `earn_day`, the 60-day window and the month are Lao dates, stored as UTC.
- **Who:**
  - events: tripbuddy-backend only (HMAC `EVENTS_SECRET`, nonce, `RequireSigned`);
  - the close: the CronJob (`points_app`);
  - reads: the creator (own `sub`) and staff (`bp.read`, `bp.report`);
  - hold decisions: two different staff (0045).

  Every event is stored in `inbound_events`. Every switch change goes into
  `kill_switch_changes` and the audit log.

## Areas of concern
- **The estimate can be higher than the final.** The cap, a rate cut down to 0.6 and corrections
  all lower it after the creator has seen it. The "estimate" label is the only guard. Owner:
  product owner.
- **Late corrections are lost.** A count after the close gets `month_closed`. The only path is a
  dispute (0045). Owner: Finance.
- **Dead-letter beyond [7 days].** A backend outage longer than the `occurred_at` window
  dead-letters counts. A re-queued body stays too old, so the backend must emit a new event: a new
  `event_id`, a fresh `occurred_at`, the same revision and count. Owner: backend lead.
- **Owed cash before the identity check.** Under the payout-only gate (Business #22), a creator
  can be owed cash for months before the identity check passes. 0043's `not_payout_ready` rule
  holds it, and the carry-over and 6-month rules are 0043's. Owner: Finance (intent 0043).
- **One transaction per close.** At hundreds of creators this is small [inference: Business:225
  sizes the app at 10,000 monthly users]. Owner: tech lead.
- **Bans.** Days decided `user_banned` never pay (req. 5). Spec §3.2 holds earnings already owed
  for [90 days], or until a timed ban ends (`BuddyPoint_Spec_draft_16.md:194-198`). That hold is
  on payout (0043), not here. Owner: product owner.
- **Qualification is a backend promise.** Points trusts the counts. Fraud found later goes through
  `fraud_deduction` (0045). Owner: backend lead and product owner.

## Open questions carried from intent.md
1. Budget X (Finance). No default: the close refuses to run without it.
2. The rate-drop formula (Finance). Default: HowItWorks' reading, applied once at close.
3. Cap before budget (Finance). It costs a capped creator up to 800,000 LAK at the floor (req.
   15.5).
4. A proportional split of the hold (Finance).
5. No pay for days during a ban or a switch-off (product owner).
6. Sources `for-you`, `following` and `discover` (product owner and backend lead).
7. The meaning of "reported" and "Not interested" (product owner).
8. Views by other creators count (product owner).
9. Day 1 is the Lao posting day (product owner).
10. The check ends on the 14th, and the close runs on the 15th at [02:00] Lao time (Finance and
    backend lead).
11. Rate changes only from the 1st (Finance).
12. Deleted or private posts keep their counted days (product owner).
13. The key `creator.earn` (tech lead).
14. Does `payout_ready` gate earning? **Decided as Business #22 (owner, 2026-12-09;
    RewardMechanism `:458`): no, it gates payout only** (req. 7). This is no longer open.
