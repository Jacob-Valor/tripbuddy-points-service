# Spec: Reels and review earning, the review queue and its 36 h alert (from intent.md 2026-12-09)
Status: draft. Skills applied: ledger-money-rules (Spec Appendix B, §1.2, §1.3, §3.1, §4.4, §6),
write-intent.

## Requirements

### Reels
1. `post.created` gains an optional `data.kind`: `post` (default when absent) or `reel`; any other
   value → 422 `VALIDATION_ERROR`. A reel is decided by exactly the post rules (place tag, ≥ 1 new
   media, caption ≥ [10], brackets 1–3 → [10], 4–5 → [5], [150]/day cap, [7]-day lock, kill
   switches `earn.rule.post` / `earn.category.create`, refusal order). Same `post_id` namespace
   (the backend's reels are `SocialPost` rows), same `rule_key` `post:{post_id}:earn:{user_id}:1`,
   same `post.deleted` take-back. The only difference: the entry's `reason` is `Reel` (History
   shows "Reel") instead of `Post`.

### `review.created` (signed event, `EVENTS_SECRET`, same envelope, window and dedupe as posts)
2. Data: `review_id`, `user_id`, `place_id` (required, non-empty); `vendor_id` (optional: the
   vendor whose venue the place is); `phone_verified` (bool); `stars` (1–5); `text_length` (≥ 0,
   Unicode code points); `text_sha256` (optional, 64 lowercase hex: SHA-256 of the UTF-8 text with
   surrounding whitespace trimmed); `photo_sha256` and `video_sha256` (arrays of 64-hex file
   hashes, at most [20] each); `visited` (bool, computed by the backend: a confirmed hangout stay or
   a redeemed voucher at this place in the last [7] days); `phone_id`, `device_id` (optional,
   1–128). `occurred_at` = when the review was written (published). Bad data → 422, nothing stored.
3. Under the wallet lock, in order (first match wins):
   1. A review row for `review_id` exists → `already_processed` (a later `review.created` for an
      edited review earns nothing extra). A row of another user → 422.
   2. `earn.rule.review` or `earn.category.create` off (read before the transaction) → `paused`.
      `earn.rule.review` is seeded **off** (migration 00054, with its `kill_switch_changes` row, as
      `earn.rule.sponsor_activity` in 00028): nothing pays until a person turns it on after the
      product owner accepts the rules. **[proposal]**
   3. `user_banned`, then `not_eligible` (as posts).
   4. `phone_unverified`.
   5. `own_venue`: `vendor_id` set and the user is an **active** row of `vendor_staff`
      (vendor_id, user_id) (Spec §4.1).
   6. Points = [5] stars + [10] when `text_length` ≥ [30] + [15] when ≥ [4] photos or ≥ 1 video
      + [10] when `visited` (max [40]).
   7. `place_review_limit`: the user has a qualified review of the same `place_id` written in the
      [30 × 24 h] before (or after) `occurred_at`.
   8. `daily_review_limit`: [3] qualified reviews already on the Lao day of `occurred_at`.
   9. `daily_cap_reached`: no room under the [150] counting cap of that day (entries of categories
      daily, create, visit with that `action_day`); otherwise amount = min(points, room).
   A review that passes 1–9 is **qualified** (it holds a daily and a place slot from then on,
   whatever staff decide later; as deleted posts keep their bracket slot).
4. Automatic check of a qualified review (Spec §1.3; the backend sends hashes, this service never
   sees text or files):
   - `duplicate_text`: `text_sha256` set, `text_length` ≥ [30], and another review (any user) with
     the same hash written within [30 × 24 h] of `occurred_at`;
   - `photo_reused`: a photo or video hash of this review already stored for another review of the
     same user (any time).
   Flagged → outcome `held_for_review`, amount 0, status `flagged`, queued now; no entry.
   Not flagged → outcome `awarded`: one `earn` entry through `Service.PostEntry`: category
   `create`, `rule_key` `review:{review_id}:earn:{user_id}:1`, `action_day` the Lao day of
   `occurred_at`, `spendable_after` = `occurred_at` + [7 × 24 h] (Spec B.1 "reviews: written_at +
   7 × 24 h"), `funded_by` tripbuddy, `source_type` `review`, `reason` `Review`; status `approved`.
   An approved review is in the [10%] spot-check sample when the first 8 bytes of
   SHA-256(`"spot:" + review_id`) as an unsigned integer mod 100 < [10] (deterministic, so a retry
   never changes it); sampled ones are queued now.
5. Every `review.created` (any outcome) stores one `reviews` row and its media hashes
   (`review_media`), so duplicates and reuse are found whatever the earlier review earned.

### `review.deleted`
6. Data `review_id`, `user_id` (required). Under the wallet lock:
   - no review row → a tombstone row (status `deleted`), outcome `not_earned`; a late
     `review.created` then gets `already_processed`;
   - status `flagged` → status `deleted` (leaves the queue, never paid), `not_earned`;
   - status `approved` with an earn entry: already taken back → `already_processed`; deleted at or
     after `spendable_after` → `unlocked` (points stay); otherwise a `take_back` through
     `PostEntry` reversing the entry, `rule_key` `review:{review_id}:take_back:{user_id}:1`, reason
     `ReviewDeleted`, clamped at the balance, the rest to `fraud_write_offs` → `taken_back`
     (`amount` ≤ 0, `written_off`). Each sets status `deleted` (leaves the spot-check queue);
   - status `approved` without an entry, `refused` → `not_earned`; `deleted`, `rejected` →
     `already_processed`. Another user's review → 422.
   A ban, `can_earn = false` or a kill switch does not stop a take-back.

### Review queue (staff API, `cmd/admin`)
7. Queue = reviews with status `flagged` (kind `flagged`) plus approved, sampled, not yet checked
   ones (kind `spot_check`), earliest **due** first (then `review_id`). Each item has a due time
   (Spec §4.4; `earn.ReviewSettings`): flagged → `queued_at` + [48 h] (`FlaggedDueAfter`; past it
   the item is escalated, req. 10); spot-check → `written_at` + [5 days] (`SpotCheckDueAfter`, so a
   rejection still hits points locked until written_at + 7 days). Every review in a response carries
   `overdue` (true when the response time is strictly after the due time) and, while queued,
   `due_at`.
   - `GET /api/v1/admin/reviews?kind=flagged|spot_check&limit=1..200` (`bp.read`): the queue.
   - `GET /api/v1/admin/reviews/{id}` (`bp.read`): one review, any status; 404 `REVIEW_NOT_FOUND`.
   - Both decisions need `bp.adjust` and a fresh sign-in (step-up: `auth_time` within
     `STEP_UP_MAX_AGE`, else 403 `STEP_UP_REQUIRED`), as every other staff approve and reject
     **[proposal]**. Nobody decides their own review: a review whose `user_id` is the token's
     `sub` or its `app_sub` → 403 `SELF_ADJUSTMENT` (intent 0029's rule; either decision moves
     the author's own points); the dashboard hides both buttons there.
   - `POST /api/v1/admin/reviews/{id}/approve` (`bp.adjust`; body `{reason?}`, default
     "approved in the review queue"): flagged → re-checks ban and eligibility (refused →
     approved, nothing paid, outcome `user_banned` / `not_eligible`), re-clamps to the room left
     on the review's day (none → `daily_cap_reached`, nothing paid), else pays the stored points as
     in req. 4 (`awarded`). A spot-check item → marked checked. While `earn.rule.review` or
     `earn.category.create` is off, approving a flagged item → 409 `EARN_PAUSED` (stays queued).
   - `POST /api/v1/admin/reviews/{id}/reject` (`bp.adjust`; body `{reason}` ≥ [5] characters,
     else 422 `REASON_REQUIRED`): flagged → `rejected`, never paid. Spot-check item → `rejected`
     and its entry taken back as in req. 6 (`ReviewRejected`, same take-back key, so a review is
     taken back at most once; cheating found at any time takes back everything, Spec §3.1).
   - A review not in the queue → 409 `REVIEW_NOT_IN_QUEUE`; unknown → 404.
   - Every decision writes one `audit_log` row (`review.approved` / `review.rejected`, actor =
     token `sub`, reason, before/after, after with `actor_app_user` when the pass names one) in
     the same transaction as the review row and the entry.
8. Dashboard screen "Reviews" (`web/src/features/reviews`): queue with kind filter, approve /
   reject with a reason; English and Lao strings. The table leads with the due time and an
   "Overdue" mark; the detail sheet shows the due time and the rule that set it. The route is
   lazy-loaded (only its search check is on the first screen).

### Monitor
9. P2 rule `review_queue_old`: the oldest queue item's `queued_at` is more than [36 h] ago (Spec
   §6, Appendix A "review queue 36 h"); one alert, resolves when the queue is younger. Read only
   through the view `v_review_queue` (migration 00053). Playbook `ops/monitor.md
   review_queue_old`; band in `ops/bands.yaml`. It stays as the early warning before req. 10.
10. P2 rule `review_escalated`: at least one flagged item was queued more than [48 h] ago (Spec §4.4
    "If items wait > 48 h … the rest are escalated"); the message gives how many and the oldest
    age; resolves when none is. P2 rule `review_spotcheck_late`: at least one spot-check item is
    undecided more than [5 days] after its review was written (Spec §4.4 "within [5] days of
    writing"; points unlock at 7 days, so it leaves 2 days); same shape. Both read
    `v_review_queue`, which gains `written_at` in migration 00063 (`CREATE OR REPLACE VIEW`, columns
    added at the end, grant kept). The thresholds are `monitor.Settings.ReviewEscalateAfter` /
    `ReviewSpotCheckLateAfter`, defaulting to the same `earn.DefaultReview` values the staff list's
    `overdue` uses, so the alert and the dashboard never disagree. Separate rules, not an extension
    of `review_queue_old`: different items (flagged only vs spot-check only), different clocks
    (`queued_at` vs `written_at`), different fixes (escalate to the senior moderator vs decide before
    the unlock), and each resolves on its own; one fingerprint would hide an escalation behind the
    36 h warning. Playbooks `ops/monitor.md review_escalated` and `review_spotcheck_late`; bands in
    `ops/bands.yaml`.
11. Automatic approval of low-risk items after [48 h] (Spec §4.4: low-risk = "no duplicate found,
    account > 30 days old, no past flags") is **not built**: a review enters the flagged queue only
    when the automatic check found a duplicate (`duplicate_text` or `photo_reused`; status
    `flagged` is set in exactly one place, `ledger.applyReview`, and only with a non-empty flag
    list), so no flagged item can meet "no duplicate found" and the path would never run.
    Spot-check items are already approved and paid; they have no auto-approval. Every flagged item
    past [48 h] is therefore escalated (req. 10). Assumed, to confirm (product owner).

## Design
- Migration 00052: `reviews` (PK `review_id`; user, place, vendor, `written_at`, `action_day`,
  stars, text length and hash, photo and video counts, visited, `qualified`, `points`, `outcome`,
  `status` CHECK in (refused, flagged, approved, rejected, deleted), `flags` text[],
  `spot_check`, `spot_checked_at`, `queued_at`, `entry_id` → `point_entries`, `paid`,
  `taken_back`, `written_off`, `decided_by/at`, `decision_reason`, `event_id`, timestamps) and
  `review_media` (user, hash, review). Migration 00053: view `v_review_queue`. Migration 00054:
  `earn.rule.review` seeded off with its audit row (a row set before it is turned off too).
- Grants (`db/roles.sql`): `points_app` SELECT, INSERT, UPDATE on `reviews`, SELECT, INSERT on
  `review_media`, SELECT on `v_review_queue`; `points_admin` SELECT, UPDATE on `reviews`, SELECT on
  `user_status`, `earn_eligibility`, INSERT on `fraud_write_offs` and `budget_draws` (a staff
  approval books an earn that, with the shadow on, draws a budget slice; a rejection may write
  off).
- Migration 00063: `v_review_queue` gains `written_at` (req. 10).
- Code: `earn` (`ReviewCreated`, `DecideReview`, `SpotCheck`, rule keys, settings incl.
  `FlaggedDueAfter` / `SpotCheckDueAfter`, `RuleReview`); `ledger.Review.Due` / `WithDue`;
  `ledger` (`review.go`, `review_deleted.go`, `review_decide.go`; `DecideReview` for staff;
  reads `Reviews`, `Review`; port methods; queries in `db/queries/ledger.sql`); new module
  `review` (staff service: validation, audit; `handler/` routes; `pgrepo/` the staff transaction
  through `ledger/pgrepo.WithTx` + `audit/pgrepo`); monitor rule + query; staff router; cmd/admin.
- Contracts: `contracts/events/review.created.v1.schema.json`, `review.deleted.v1.schema.json`
  + vectors; `post.created` upstream proposal gains `kind` (+ vectors); `api.openapi.json`
  (oneOf, outcomes); `admin.openapi.json` (reviews paths); `make openapi`.

## Money and security check
- Rule 1 append-only: earn and take-back entries only; review state lives in `reviews`, never in
  the ledger. Rule 2: take-backs through `PostEntry` (clamp, write-off once by source). Rule 3:
  `event_id` dedupe, one `reviews` row per review (PK), one earn and one take-back key per review,
  `PriorPosting` under the wallet lock. Rule 4: event row, wallet lock, review row, entry, wallet,
  shadow, result in one transaction; a staff decision: wallet lock, review row lock (`FOR
  UPDATE`, lock order wallet → review as in the event path), entry, audit row in one transaction.
  Rule 5 integers. Rule 6 `action_day` = Lao day of writing. Rule 7 lock from writing. Rule 9 an
  earn sets activity, a take-back does not (`activityAt`).
- Who: events only from the relay (HMAC, nonce); staff decisions only with `bp.adjust` and a fresh
  sign-in, never by the review's author (`SELF_ADJUSTMENT`), rate limited per user, audited.
  Points never receive review text or files.

## Areas of concern
- Unflagged reviews paid at once, not after a 48 h hold: assumed, to confirm (product owner).
- Duplicate-text check only for text ≥ [30]: assumed, to confirm (product owner).
- Spot-check sample deterministic from the review id: assumed, to confirm (tech lead; the backend
  assigns ids, users cannot choose them).
- Cap re-clamped at approval of a flagged review (a pending review does not reserve room, so posts
  that day are never refused for it): assumed, to confirm (product owner).
- Ban or `can_earn = false` at approval time pays nothing: assumed, to confirm (product owner).
- Approving while the earn switch is off → 409 `EARN_PAUSED`: assumed, to confirm (product owner).
- Review decisions with `bp.adjust` and step-up, as adjustments and issues **[proposal]**: the
  conservative reading of the review finding (tech lead; docs name no moderator permission, so
  the permission stays `bp.adjust`).
- Review earning seeded off (migration 00054) **[proposal]**: the conservative default for a new
  earn rule; turning it on is the product owner's call (`ops/kill-switches.md`).
- Visited is the backend's boolean: assumed, to confirm (backend lead).
- Spec §4.4 auto-approval of low-risk items after 48 h: not built (req. 11: every flagged item had a
  duplicate, so none is low-risk; spot-check items are already paid; all flagged items past 48 h
  are escalated): assumed, to confirm (product owner).
- Due times: flagged from `queued_at` (when the check flagged it, which is receipt), spot-check
  from `written_at` (the spec's "within 5 days of writing"); a late-arriving review may therefore be
  due, or overdue, as soon as it is sampled: assumed, to confirm (product owner).
- The escalation is a P2 alert to on-call (working hours) naming the count; who it escalates to
  (senior moderator, then PM) is in the runbook, not in code: assumed, to confirm (product owner).
- A rejected or deleted review keeps its daily and place slot: assumed, to confirm (product owner).
- Reel `kind` added to the pinned upstream `post.created` proposal (core.ref commit=pending): the
  backend adopts it (backend lead).

## Open questions carried from intent.md
See intent.md "Open questions".
