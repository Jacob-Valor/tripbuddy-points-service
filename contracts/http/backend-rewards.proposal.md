# Proposal: "Rewards near you" in tripbuddy-backend

Status: **built in tripbuddy-backend, not merged**: branch `feature/rewards-near-you` (module
`app/modules/point_rewards`), stacked on `feature/points-outbox`. T9 (who owns the catalogue) is
still open; this follows the draft-16 default. Owner: backend lead.

**As built:**
- App: `GET /api/v1/points/rewards?lat=&lng=&page=&page_size=` (≤ 50), nearest first with
  `distance_km`; origin = query location → stored last tap → chosen city centre, else 422
  `LOCATION_REQUIRED`. `GET|PUT /api/v1/points/rewards/location` stores the last tap and the city
  (Luang Prabang, Vientiane, Vang Vieng, Pakse). Area `REWARD_AREA_KM` [20], boundary included.
- Age from `user_profiles.date_of_birth` on the Lao date (13th / 18th birthday as points). Points'
  `EARN_AGE_UNKNOWN` defaults to `allow` (`internal/platform/config/api.go`): with no birth date the
  spend goes through. With the backend's `REWARD_AGE_UNKNOWN=refuse`, that user sees an empty Rewards
  list while points would allow the spend. Recommended: the backend defaults to `allow` too, until
  the age backfill **[proposal]**. The user's own vendors are left out (`OWN_VENUE`).
- Staff (ADMIN_SUPER): `/api/v1/admin/points/rewards` create, list, get, patch, withdraw (sets
  `hidden_from`). Every real change sends `reward.upserted` (whole row, version + 1) in the same
  transaction; bodies are tested against this repo's schema and vectors.
- Not built: `vendor.staff_changed` / `vendor.closed` producers, stock availability read (below).

Why the backend: TechStack draft 16 line 168, "Reward area (within 20 km of last tap location) —
backend: `GET /rewards` stays in the backend; points only validates reward ids". Points never sees
locations. The one app route for the list is the built `GET /api/v1/points/rewards`; there is no
other rewards list route.

## The rule (Spec draft 16 §2.1 Wallet → Rewards, Appendix A "Reward area")

The app's Rewards list shows a reward when **all** hold:

1. its vendor is **within [20 km] of the user's last known tap location**, or of the **city chosen
   in Settings** when there is no tap location;
2. it is **allowed for the user's age** (`min_age` 13, or 14–18 checked against the 18th birthday);
3. it is **not hidden**: `hidden_from` is null or in the future (reward withdrawn, or the vendor has
   given notice to leave: hidden from that day);
4. it is **in stock** (see "Stock" below).

## What the backend builds

Built on `feature/rewards-near-you` (see "As built"):

- **Catalogue:** rewards tied to a vendor and the vendor's venue location (lat/lng), with the
  fields points already accepts in `reward.upserted` (`contracts/events/reward.upserted.v1.schema.json`):
  `reward_id`, `vendor_id`, `cost_points`, `face_value_lak`, `tripbuddy_share_lak`, `funded_by`
  (`tripbuddy` in 1a), `min_bill_lak`, `min_age` (13–18), `stock_limit`, `hidden_from`, `version`.
  Every create or change sends `reward.upserted` with a higher `version` through the points outbox
  (`feature/points-outbox`).
- **Location:** the user's last tap location (time-stamped) and the city chosen in Settings
  (`GET|PUT /api/v1/points/rewards/location`); the list uses the query location, then the last tap,
  then the city's centre.
- **List:** `GET /api/v1/points/rewards` (app, user token): rewards matching 1–3 above, nearest
  first, with `distance_km`; paged (`page`, `page_size` ≤ 50).

Still to build: `vendor.staff_changed` when a vendor's staff list changes and `vendor.closed` when
a vendor leaves (points refunds its open vouchers), both through the outbox.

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
