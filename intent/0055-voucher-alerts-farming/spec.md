# Spec: Voucher fraud alerts and the weekly farming report (from intent.md 2026-12-09)
Status: draft. Skills applied: write-intent, ledger-money-rules.

## Requirements
1. **`vendor_spike` (P1, Spec §6, Playbooks §4.7).** Per vendor, redemptions (vouchers with
   `status = 'redeemed'`, by `received_at`) in the last [60 min] `[now − 1h, now)` breach when they
   are ≥ [5] **and** > [5×] the vendor's hourly average over the [7] days before that hour
   (`[now − 1h − 7d, now − 1h)`, 168 one-hour slots). Exactly 5× does not breach; 4 redemptions never
   do. A vendor with no history breaches at 5. Fingerprint `vendor_spike:<vendor_id>`; resolves when
   the hour falls back under the band.
2. **`vendor_day_high` (P2, Spec §6).** Per vendor, redemptions so far today (Lao day) breach when
   ≥ [5] **and** > [3×] its daily average over the previous [30] Lao days. Exactly 3× does not
   breach. Fingerprint `vendor_day_high:<vendor_id>:<YYYY-MM-DD>`; resolves when the Lao day ends.
3. **`voucher_user_day_high` (P2, Spec §6).** Per user and Lao day of `issued_at`, more than [5]
   vouchers issued (any status, wheel prizes included) breach; exactly 5 does not. Read over today
   and the previous [7] Lao days (as the admin rules, intent 0023), so a P2 opened on a Friday
   evening is still open on Monday at 08:00. Fingerprint
   `voucher_user_day_high:<user_id>:<YYYY-MM-DD>`.
4. On-call summaries name the vendor or user; the public summary and band-breach fingerprint carry
   no vendor or user id (hashed fingerprint, as `cap_streak`).
5. Each rule has a playbook (T38): `vendor_spike` → "§4.7 vendor_spike" (Playbooks), with this
   service's queries in `ops/monitor.md`; `vendor_day_high` and `voucher_user_day_high` → runbooks
   in `ops/monitor.md` until Playbooks has sections. `ops/bands.yaml` names all three.
6. The five count bands (5×, 5, 3×, 5, 5) can be changed without a release: `cmd/monitor` env
   `MONITOR_VENDOR_SPIKE_FACTOR`, `MONITOR_VENDOR_SPIKE_MIN`, `MONITOR_VENDOR_DAY_FACTOR`,
   `MONITOR_VENDOR_DAY_MIN`, `MONITOR_VOUCHER_USER_DAY_MAX`, default `monitor.DefaultVoucher`, each
   at least 1 (start-up refused otherwise, same style as `ADJUST_APPROVAL_THRESHOLD`).
7. **Weekly farming report (Spec D.8, App. A "Fraud": 4 / 60 days / 50%).** For a report Monday (Lao
   date) the window is the [60] Lao days before it, `[Monday 00:00 Lao − 60 d, Monday 00:00 Lao)`, by
   `received_at` of redeemed vouchers. One row per (user, vendor) where the user has ≥ [4]
   redemptions in the window and the vendor holds ≥ [50%] of them (exactly 50% listed), ordered by
   share then redemptions, descending (D.8). Share in tenths of a percent, rounded half up.
8. Each row says whether the user is on the vendor's active staff list (`vendor_staff`), and lists
   linked accounts: other users with a ledger entry carrying the same `phone_id` or `device_id`
   (00010), each marked when on that vendor's active staff list; at most [20] per row (vendor staff
   first), with the total.
9. Default week: the latest Monday on or before today's Lao date. Any other day → 422
   `VALIDATION_ERROR`; a Monday that has not started in Laos → 422 `WEEK_NOT_STARTED`.
10. Dashboard screen "Farming" (Lao and English) for `bp.report`: week picker (Mondays), the rows,
    links, and the D.8 thresholds the server used.

## Design
- Migration `00057_voucher_monitor_views.sql`: views `v_voucher_issues` (`voucher_id`, `user_id`,
  `vendor_id`, `funded_by`, `issued_at`; every voucher) and `v_voucher_redemptions` (`voucher_id`,
  `user_id`, `vendor_id`, `received_at`; `status = 'redeemed'`); partial index
  `point_entries (phone_id) WHERE phone_id IS NOT NULL` for the linked-accounts lookup (the device
  index exists, 00010). `db/roles.sql`: `SELECT` on both views for `points_app`. The existing
  `vouchers_issued_idx` and `vouchers_redeemed_idx` serve the time filters.
- `db/queries/monitor.sql`: `MonitorVendorRedemptions` (per vendor in a window),
  `MonitorVendorRedemptionsFor` (same, given vendors: the history), `MonitorVoucherUserDays` (Lao
  day via `AT TIME ZONE 'Asia/Vientiane'`, `HAVING count > max`). `TestQueriesUseViewsOnly` already
  allows any `v_*` view: no test change, the header comment names 00057.
- `internal/monitor/vouchers.go`: `VoucherSettings` (embedded in `Settings`), `DefaultVoucher`,
  `VoucherMetrics` (embedded in `Metrics`), windows, `evaluateVouchers` called from `Evaluate`;
  three `Rules` entries. Comparisons in integers (`count × hours > factor × history`).
- `internal/platform/config/monitor.go`: the five env bands, validated.
- `internal/report/farming.go`: `FarmingSettings`/`FarmingDefault`, `FarmingStore`, `Farming.Week`,
  `FarmingRows` (pure filter, share, order), `LatestMonday`. `report/pgrepo`: `FarmingPairs`,
  `LinkedAccounts` (`db/queries/report.sql`, reading `vouchers`, `vendor_staff`, `point_entries`).
- `GET /api/v1/admin/reports/farming?week=YYYY-MM-DD` (`cmd/admin`, `bp.report`, read budget):
  200 `{week, from, to, window_days, min_redemptions, min_share_percent, rows: [{user_id,
  vendor_id, redemptions, user_redemptions, share_permille, on_staff_list, linked_accounts:
  [{user_id, same_phone, same_device, vendor_staff}], linked_total}]}`; 422 `VALIDATION_ERROR`,
  `WEEK_NOT_STARTED`; 401/403/429/503 as every staff route. Contract in
  `contracts/http/admin.openapi.json` (`FarmingReport`, `FarmingRow`, `FarmingLink`).
- `web/src/features/farming/` + route `/farming` (lazy), nav item under Points, texts in Lao and
  English in the feature's own locale files.
- No event, no write path, no new table or permission.

## Money and security check
Nothing here writes points, vouchers or any money table: the monitor reads two views as
`points_app` (SELECT only); the report reads as `points_admin`, which already has SELECT on
`vouchers`, `vendor_staff` and `point_entries` (00014 grants). Integers only (share in ‰). Lao days
everywhere (Lao midnight windows, `AT TIME ZONE 'Asia/Vientiane'`). The report shows user ids and
linked accounts to `bp.report` holders only (the same people who download the D.9 CSV); requests
are logged by the staff request log and rate-limited per staff user. Alert dispatches to GitHub
carry no vendor or user id.

## Areas of concern
- **Assumed, to confirm (product owner):** the spike's "hourly average" is the vendor's average over
  every hour of the previous [7] days (Spec §6 gives no window; points_spike uses the same hour of
  day, which would be too sparse for one vendor). Night hours lower the average; the [5] floor keeps
  quiet hours quiet.
- **Assumed, to confirm (product owner):** `vendor_day_high` floor [5] redemptions (Spec §6 has
  none); without it a new vendor's first redemption pages P2.
- **Assumed, to confirm (product owner):** wheel-prize vouchers count towards
  `voucher_user_day_high`.
- **Assumed, to confirm (product owner):** a vendor live for fewer days than the history has its
  average divided by the full 7 / 30 days, so it alerts sooner in its first month.
- **Assumed, to confirm (tech lead):** the bands are env values (Spec §6 "edit any Appendix A
  setting without an app release"); intent 0023 kept bands as code constants. Monitor restart
  needed to apply.
- The redeem kill switches (`redeem.vendor.<id>`, `redeem.all`) are stored only until the redeem
  code ships; until then the runbooks say to pause the vendor in the backend (product owner / vendor
  team).
- Linked accounts depend on tripbuddy-backend sending `phone_id` / `device_id` with its events;
  without them the column is empty (backend team).

## Open questions carried from intent.md
- Spike average window, `vendor_day_high` floor, wheel vouchers in the per-user count (product
  owner): defaults above.
