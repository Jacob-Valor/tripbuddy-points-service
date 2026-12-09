# Intent: Reels and review earning, the review queue and its 36 h alert (Step 1a core loop)
Author: points service (Paper Plane), from the Step 1a roadmap items "Reels with place tag earn",
"Review earning + 48 h check", "Review queue (10% spot-check)" and "Alert: review item > 36 h".
Origin: idea. Record: none. Status: draft.

## Problem
1a (one launch 17–23 Dec 2026, FACTS "Phases") pays for content about real places. Only posts earn
today (`post.created`, intent 0001):

- **Reels.** Spec §1.2 and FACTS ("Post / Reel (built)") give reels the same rules as posts: place
  tag, ≥ 1 new media, caption ≥ [10], posts 1–3 → [10], 4–5 → [5] per Lao day, [7]-day lock, taken
  back when deleted. The backend's `reels` module builds `SocialPost` rows (TechStack §3.10 notes),
  so its `post.created` listener already sees a reel, but `post.created` has no media kind: the
  ledger and the History screen cannot tell a reel from a post, and the backend has no written
  contract saying a reel must be sent at all.
- **Reviews.** Spec §1.3, §4.4, Appendix A and Business §3 (Create · Review): stars [5] · text ≥
  [30] characters [+10] · 4 photos or a video [+15] · Visited [+10] (max [40]); [3] reviews with
  points per Lao day; once per place per [30] days; category `create` (counts toward the [150]/day
  cap on the day written); locked until [7] days after writing; "Points arrive after a quick check
  (up to 48 h)": exact duplicate text (any account, [30] days) and exact photo hash (same account)
  send it to staff, otherwise it is approved; staff spot-check [10%] of approved reviews within [5]
  days so a rejection still hits locked points. TechStack §3.10 lists "Review (5–40) ·
  `review.approved` (planned) · 1a, not built". Nothing in the service handles a review: the
  backend cannot send one (422 `UNKNOWN_EVENT_TYPE`), so no review earns.
- **Queue and alert.** Spec §6 lists "review queue" among the admin tools and a P2 alert "oldest
  review item > [36 h]"; SLA/SOP §3.2.2 has a moderator SOP that says "planned: no such rule …
  check the queue age by hand". There is no queue, no screen and no alert.
- Spec §4.1: vendor staff "can't earn hangout or review points at their own venue".

## Proposed outcome
- A reel earns exactly like a post (same brackets, daily cap, lock, kill switches, take-back on
  `post.deleted`); History can show it as a reel.
- The backend sends a review when it is published (and when it is deleted). The service decides
  its points from the counts the backend sends (it never sees text or photos, only their hashes),
  runs the exact-duplicate checks, pays an unflagged review at once (locked until 7 days after
  writing) and holds a flagged one for staff.
- Staff (points dashboard) work one queue: flagged reviews (approve → paid, reject → never paid)
  and a [10%] sample of approved ones (approve → checked, reject → points taken back, never below
  0, the rest written off). Every decision has an audit row.
- On-call gets a P2 alert when the oldest queue item waits more than [36 h], with a playbook.

## Affected users and systems
App users (review points, "Pending" until 7 days after writing, reels labelled in History);
moderators (new dashboard screen); on-call (new P2 alert); Finance (review take-backs and
write-offs in the monthly report, unchanged queries); tripbuddy-backend (producer contract for
`review.created`, `review.deleted` and `post.created.kind`); this service (ledger, new `review`
module, monitor, contracts, dashboard).

## Constraints
Money rules (AGENTS.md, skill `ledger-money-rules`): append-only, never below 0 with the rest to
`fraud_write_offs`, unique `rule_key` (`review:{review_id}:earn:{user_id}:1`, take-back `…:take_back:…:1`),
one transaction, integers, Lao day. Refusal order as for posts: kill switch → `user_banned` →
`not_eligible`. Kill switches `earn.rule.review` and `earn.category.create`. Migrations 00052,
00053 and 00063 (`v_review_queue.written_at` for the spot-check deadline; parallel branches hold
the numbers between), plus 00054 (seeds `earn.rule.review` off; review fix). The monitor reads
only views. Money
change: tech-lead review.

## Out of scope
Edits of a review (Spec §1.3 "Edits after approval earn nothing extra"; edits below the earned
level take nothing back yet); the Visited computation (the backend knows hangout stays and voucher
redemptions per place and sends the result); automatic approval of low-risk items waiting > 48 h
(Spec §4.4; with only exact-duplicate flags there is no low-risk flagged item, see spec); copied
text, cross-account photo and burst checks (Phase 1b); `vendor.staff_changed` (another 1a branch
fills `vendor_staff`, this one only reads it); the backend side of the events.

## Open questions
- Product owner: an unflagged review is paid at once (the check runs on receipt and is exact-match
  only), not after a 48 h hold. Confirm.
- Product owner: duplicate text is checked only for text that earns the text bonus (≥ [30]
  characters), so short texts ("Nice!") do not flood the queue. Confirm.
- Product owner + moderators: a staff approval of a flagged review is refused while
  `earn.rule.review` or `earn.category.create` is off (409 `EARN_PAUSED`); the item stays queued.
- Tech lead: review decisions need `bp.adjust` with step-up, as adjustments and issues
  ([proposal] from the PR review; the docs name no moderator permission). Nobody decides their
  own review (`SELF_ADJUSTMENT`, intent 0029).
