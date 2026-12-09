# Intent: `post.deleted` take-back (first producer of `Service.PostEntry`)
Author: points service (Paper Plane), from option C step 2 "next: producers for spend, take-back
and expiry calling `PostEntry`" (`tripbuddy-point/draft_16/option-c-design.md` §9, §11; intent
0028). Origin: idea. Record: none. Status: draft.

## Problem
Spec §3.1: "Post or review deleted, or edited below the level it earned, within [7] days → Locked
points (or the difference) taken back." Business §3: "posts and reviews deleted or edited below
their level within [7] days lose the points … taken from the remaining balance down to 0, never
below … any shortfall is written off in the fraud report." Today `docs/events.md` §6 lists
`post.deleted` as planned: the service answers 422 `UNKNOWN_EVENT_TYPE`, so the backend cannot
enqueue it, and a user who posts, collects the points and deletes the post keeps them.

Intent 0028 built `Service.PostEntry` (idempotent by `rule_key`, clamps a take-back at the
balance and writes off the rest, moves the funder shadow) but nothing calls it yet. The shadow
cannot be judged on take-backs until a producer writes them.

## Proposed outcome
The backend sends `post.deleted` on the signed events endpoint like `post.created`. When the post
earned and was deleted while its points were still locked, the service writes one `take_back`
entry of the earned amount that reverses the earn entry; the balance never goes below 0 and the
rest is written off once. A retried or repeated delete takes nothing twice. A delete that arrives
before its `post.created` stops that post from ever earning. With `ledger.funder_shadow` on, the
take-back comes out of the entry's own funder account first (design §6 "Reversal (post deleted)").

## Affected users and systems
App users (the points of a post deleted within 7 days disappear from Pending; History shows a
take-back); Finance (write-offs in the fraud report, Spec D.9); tripbuddy-backend (new outbox
event, same relay and signature); this service (ledger module, contracts, docs). Staff API and
dashboard unchanged.

## Constraints
Money rules (AGENTS.md, skill `ledger-money-rules`): append-only, never below 0 with the rest to
`fraud_write_offs`, unique `rule_key`, one transaction, integers, Lao day. With the shadow switch
off, A's behaviour is unchanged; the shadow never refuses or changes A's take-back. No migration
(the schema already has `reverses_entry_id`). No new kill-switch key. Money change: tech-lead
review. Launch freeze 17 Dec: reviewed after launch.

## Out of scope
Edits below the earned level (partial take-back, Spec §3.1 "or the difference"); review deletion
(`review.approved` is not built); fraud take-backs by staff; the backend side of the event
(enqueue on delete, tripbuddy-backend PR); refunds to sponsors.

## Open questions
- Product owner: a post deleted after its points unlocked keeps them (Spec §3.1 "within [7] days";
  built that way, outcome `unlocked`). Confirm.
- Product owner + Finance: a post deleted before its `post.created` reached this service is decided
  as not earning (`post_decisions` outcome `post_deleted`, not qualified) and so does not count
  toward the day's 1–5 brackets; Business §3 says "deleted posts still count". Acceptable for this
  out-of-order case?
- Finance: fraud take-backs of sponsor points refunded to the sponsor or not (intent 0028, design
  §10 item 3). Default here: not refunded; the statement shows them as taken back. Post earns are
  TripBuddy-funded today, so this PR does not hit it.
- Product owner: spend-rule default v1 (sponsor first) stays the shadow's rule (intent 0028).
- Tech lead: how a later partial (edit) take-back and this full one share an entry (`seq` 2, or
  the remainder): today any take-back reversing the entry makes `post.deleted` answer
  `already_processed`.
