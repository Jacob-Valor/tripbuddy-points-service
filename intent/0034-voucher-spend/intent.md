# Intent: Voucher spend (Phase 1a): issue, redeem, cancel, expire, refund
Author: points service (Paper Plane), from the Phase 1a spend rules and the launch go / no-go list.
Origin: idea (Spec §2.1 "[Not built yet; launch go / no-go item.]"; `option-c-design.md` §11
"Not built: voucher spend code (waits for intent 0034 and T9)"). Record: none.
Status: draft.

## Problem
Users can earn Buddy Points but cannot spend them: there is no way to turn points into a voucher,
and nothing a vendor can scan. Business §1 draws the loop "Earn points → Keep in wallet → Spend on
a reward" and §4 lists the rewards, and the launch (Thu 17 Dec, T39) switches every step on
together, so a wallet that only grows is not launchable.

What exists today, all unused by code:
- The 1a money tables (migration 00014, tested by PR #32): `reward_snapshots`, `vendor_staff`,
  `vouchers` (copied `face_value_lak`, `tripbuddy_share_lak`, `funded_by`; one spend entry
  `voucher:{id}:spend:{user_id}:1`, one refund entry `voucher:{id}:refund:{user_id}:1`, closes
  once), `voucher_scans` (one row per scan request, `redeem_off` result). ARCHITECTURE.md lists
  them as "not built yet … owner named when the code lands".
- `ledger.Service.PostEntry` (idempotent by `rule_key`, clamp and write-off for take-backs, funder
  shadow on every write), whose comment says "Spend producers check spendability themselves
  (vouchers)".
- Kill switch keys `redeem.all` and `redeem.vendor.<id>`, stored only (`ops/kill-switches.md`).
- The ban and eligibility consumers (intents 0017, 0018). `docs/events.md` §6 says of the ban:
  "the voucher redeem (not built yet) must refuse a user whose `user_status` row is banned, read
  in its write transaction after the wallet lock; the 1a voucher intent carries this", and of
  eligibility: "the voucher spend (not built yet) must also refuse a user whose `earn_eligibility`
  row has `can_earn = false`, read in its write transaction after the wallet lock; the 1a voucher
  intent carries this." This is that intent. The ban line names the redeem, while Spec §2.1
  refuses a banned user at issue (open questions).

## Proposed outcome
A user with enough spendable points gets a voucher in one tap, a vendor's staff redeem it once,
and points come back exactly when the Spec says they do:

1. **Issue (spend).** Wallet → Rewards → Confirm (Spec §2.1): the service checks the reward
   snapshot (in stock, not hidden), **spendable points ≥ cost** (Spec B.2: balance − locked, never
   below 0) and the per-vendor limit (**[2]** per user per vendor per **[30 days]**, Business §4.2),
   then writes the `spend` entry and the voucher in one transaction and returns a QR code and a
   short backup code, valid **[30 days]**. Banned users and users who may not earn (T41) are
   refused: no voucher, no points move. A retry of the same request returns the same voucher.
   Spending counts as activity (B.2).
2. **Redeem.** Staff on the vendor's list scan the QR (or type the code) and enter the bill; the
   server answers "Redeemed" or why not (`already_redeemed`, `wrong_vendor`, `not_staff`,
   `voucher_closed`, `bill_too_low` below **[3×]** the voucher value, `redeem_off`), one answer per
   `scan_id`, a repeated `scan_id` gets the first answer (Spec §2.1, B.3). Online only in 1a.
3. **Points come back** (Spec §2.2, §5.2): user cancel within **[24 h]**, voucher expired unused,
   vendor closed suddenly, and a vendor refusal refunded by hand by support with a second admin
   (Spec §4.3, §6). One `refund` entry per voucher; it first pays down an open fraud write-off;
   refunds from cancelled or expired vouchers stay locked **[24 h]**, vendor-closure refunds are
   spendable at once.
4. **Kill switches:** `redeem.all` and `redeem.vendor.<id>` stop redeems (and, see open questions,
   new vouchers) without a deploy (Spec §6).
5. **Money trail:** every redeemed voucher carries the vendor's share owed (`tripbuddy_share_lak`,
   copied at issue), ready for intent 0026's vendor payable and the Spec §5.2 statement; the
   monthly report's "spent" line (D.9) starts moving.

## Affected users and systems
- **App users:** new Rewards, voucher and History items (app release, same store build, T39).
- **Vendors and their staff:** vendor mode scan screen; their staff list decides who may redeem
  (Spec §5.2, §4.1); staff cannot spend there (T41 makes active vendor members not eligible).
- **Staff (points dashboard):** manual refusal refund with a second approver (Spec §4.3, §6),
  `redeem.*` switches; voucher and redemption screens are 1a dashboard work (TechStack §3.2b).
- **tripbuddy-backend:** owns rewards, vendors and staff lists and sends snapshots
  (`reward.upserted`, `reward.withdrawn`, `vendor.staff_changed` [proposal], T9); keeps `GET
  /rewards` and the 20 km area; reads `voucher.redeemed` from the feed (T20) for the hangout check
  and pushes.
- **Finance:** vendor share owed per redeemed voucher (Spec §5.2 statement: [3rd] / [7th] /
  [10th]); spent and refunded points in the monthly report (D.9).
- **This service:** ledger (spend and refund through `PostEntry`), a new spend module or ledger
  extension, public API (`POST /api/v1/buddy-points/vouchers` [proposal, TechStack §2]), new
  signed events and contracts (`contracts/`), kill switches, a voucher expiry job, monitor rules
  later.

## Constraints
- **Money rules** (AGENTS.md, skill `ledger-money-rules`): append-only entries; never below 0; the
  spend checks spendable points (locked excluded) under the wallet lock; unique `rule_key` in the
  00014 format, and a duplicate means "already applied", return the first voucher; one
  transaction for spend entry + voucher (and for refund entry + voucher close); integers for
  points and LAK; Lao day for any daily count; spend and refund set `last_activity_at`.
- **Who can spend** (Spec §2.1, `docs/events.md` §6 "1a spending", intents 0017 and 0018, T41):
  at issue, read `user_status.banned` and `earn_eligibility.can_earn` in the write transaction
  **after** the wallet lock; refuse either (`user_banned` wins if both), so a spend that starts
  after a ban commits is refused. Whether a redeem also checks the ban is an open question.
- **Option C** (intent 0028, `option-c-design.md` §6): a spend posts through `Service.PostEntry`
  with type `spend`; the funder shadow takes it by spend rule v1 (sponsor first) and writes the
  moves `user:{u}:{funder} → end:redeemed` with `rule_version` 1 (intent 0033, migration 00023,
  on `develop` since PR #53). A refund credits back through `PostEntry`. Nothing in this intent
  may change what A writes while `ledger.funder_shadow` is off.
- **Vendor money:** the voucher's `face_value_lak`, `tripbuddy_share_lak` and `funded_by` are
  copied at issue and never change (Spec B.3, 00014 trigger); 1a vouchers are Tripbuddy 100 %
  (Business §4.1), so share = face value. The payable itself is intent 0026's, not this one's.
- **Schema:** 00014 already holds the tables, its triggers and CHECKs (issue only against its own
  spend entry, close once, user cancel within 24 h, redeem only with its own redeemed scan, 1a
  online only). Any change is a new migration, never an edit of 00014.
- **Kill switches:** reuse `redeem.all` / `redeem.vendor.<id>`; no new keys.
- **Device:** the app sends its install ID on every spend call (Spec §0, §3.0).
- **Dates:** a launch go / no-go item (Spec §2.1); build ends Mon 14 Dec, UAT Tue 15 Dec, go /
  no-go Wed 16 Dec (T39). Money change: tech-lead review.

## Out of scope
- Offline scans and late-scan matching (Spec §2.3, Phase 1b); the 00014 `vouchers_redeemed` CHECK
  stays 1a online-only.
- Vendor / Tripbuddy [50 / 50] split vouchers and Phase 1b vendor-link checks (Spec §4.1),
  in-app refusal reports (Spec §4.3 1b).
- Free items, streak freeze, sponsor rewards and Lucky Wheel vouchers (Business §4.1): other
  rewards, other intents.
- Vendor payable, statements and payments (intent 0026); sponsor statements (intent 0033).
- Points expiry after 12 months of no activity (B.2; its own intent). Only voucher expiry is here.
- Voucher monitor rules (P1 vendor redemptions per hour, P2 vouchers per user per day, vendor
  new-customer share; Spec §6) and the weekly farming report (D.8): a follow-up monitor intent.
- Cancelling open vouchers on user deletion or number reassignment (needs `user.deleted`, not
  built). Dashboard voucher and redemption screens.

## Open questions
- **T9 (Product + tech lead, open):** spend data ownership. Blocks the build: the snapshot events
  (`reward.upserted`, `reward.withdrawn`, `vendor.staff_changed`) and their schemas, and who sends
  "vendor closed".
- **Product owner:** which vouchers the first build issues. Business §4.1 says Tripbuddy 100 % in
  1a; FACTS "Who pays" says 1a and 1b vouchers are both on from the launch. Is `vendor_split`
  (Decisions #3, open) in or out?
- **Product owner:** does `redeem.all` / `redeem.vendor.<id>` also stop new vouchers, or only
  redeems (00014 has a `redeem_off` scan result only)?
- **Product owner:** the per-vendor limit: counted at issue or at redeem; do cancelled, expired and
  refused vouchers count; rolling 30 × 24 h or 30 Lao days?
- **Product owner + Legal:** age. A reward has `min_age` (13–99) but the points service has no
  date of birth; is the backend's catalogue filter (Spec §2.1, §3.3) enough, or must the spend
  check it?
- **Product owner + tech lead:** ban at issue or at redeem. `docs/events.md` §6 says "the voucher
  redeem (not built yet) must refuse a user whose `user_status` row is banned"; Spec §2.1 refuses
  a banned user at issue ("No voucher is issued and no points move"), and the §6 eligibility line
  says "voucher spend". This intent assumes issue (Spec §2.1). Must a redeem also be refused
  while banned? The spec PR corrects whichever document loses.
- **Product owner:** bans and open vouchers (Spec §3.2). Ban for cheating: "Open vouchers
  cancelled" while "Points lost": is the refund written and then lost, or no refund? Timed ban:
  "no earning or spending while banned [proposal]" and vouchers "usable again after the ban ends"
  (the redeem question above). `user_status` does not tell a timed ban from a cheating ban.
- **Finance + tech lead:** a refund of a spend paid by two funders (e.g. S_cola 20 + TripBuddy
  480): back to the same funder accounts (two refund moves, `reverses_entry_id`), or one entry?
  Today's shadow credits a refund to one funder.
- **Product owner:** spend-rule default (v1 sponsor first, carried from intent 0028), and whether a
  sponsor-funded reward takes that sponsor's points first.
- **Tech lead:** where the code lives (a new `internal/voucher` module with `ledger` as its edge,
  or inside `ledger`), the public API rate limit with vouchers (TechStack §3.8: "public wallet
  revisited with 1a vouchers"), and the `voucher.redeemed` feed item (a redeem writes no ledger
  entry, so today's feed cannot carry it).
- **Product owner:** "Max 1 Buddy Point voucher per bill" (Business §4.2): the server cannot see a
  bill; vendor staff training only?
