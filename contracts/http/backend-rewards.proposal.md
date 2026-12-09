# Proposal: "Rewards near you" in tripbuddy-backend

Status: **proposal, not built** (hand-off to the backend team). Owner: backend lead; T9 (who owns
the catalogue) is still open, and this follows the draft-16 default.

Why the backend: TechStack draft 16 line 168, "Reward area (within 20 km of last tap location) —
backend: `GET /rewards` stays in the backend; points only validates reward ids". Points never sees
locations.

## The rule (Spec draft 16 §2.1 Wallet → Rewards, Appendix A "Reward area")

The app's Rewards list shows a reward when **all** hold:

1. its vendor is **within [20 km] of the user's last known tap location**, or of the **city chosen
   in Settings** when there is no tap location;
2. it is **allowed for the user's age** (`min_age` 13, or 14–18 checked against the 18th birthday);
3. it is **not hidden**: `hidden_from` is null or in the future (reward withdrawn, or the vendor has
   given notice to leave: hidden from that day);
4. it is **in stock** (see "Stock" below).

## What the backend needs to build

- **Catalogue:** rewards tied to a vendor and the vendor's venue location (lat/lng), with the
  fields points already accepts in `reward.upserted` (`contracts/events/reward.upserted.v1.schema.json`):
  `reward_id`, `vendor_id`, `cost_points`, `face_value_lak`, `tripbuddy_share_lak`, `funded_by`
  (`tripbuddy` in 1a), `min_bill_lak`, `min_age` (13–18), `stock_limit`, `hidden_from`, `version`.
- **Events** through the points outbox (`feature/points-outbox` in tripbuddy-backend): every create
  or change sends `reward.upserted` with a higher `version`; a vendor's staff list sends
  `vendor.staff_changed`; a vendor leaving sends `vendor.closed` (points refunds its open vouchers).
- **Location:** store the user's last known tap location (time-stamped) and the city chosen in
  Settings; the list uses the tap location first, else the city's centre.
- **`GET /api/v1/rewards`** (app, user token): rewards matching 1–3 above, nearest first, with
  distance; paged.

## Stock

Points owns live voucher counts (issued + redeemed vs `stock_limit`) and the per-vendor limit
([2] per user per vendor per 30 days). Until points exposes a read for them, the list may show a
reward that has just run out; the spend (`POST /api/v1/buddy-points/vouchers`) then answers 409
`OUT_OF_STOCK` or `VENDOR_LIMIT_REACHED` and nothing moves. Open question below.

## Open questions

- T9: does the catalogue live in the backend (draft-16 default, assumed here)? Owner: tech lead.
- Should points add a signed read (`GET /internal/v1/rewards/availability?ids=…&user_id=…`) so the
  list hides sold-out rewards and vendors the user has reached the limit for? Owner: points + backend leads.
- "Last known tap location": which taps count (check-in, venue QR, post with place tag) and how old
  may it be? Owner: Product.
