# Plan: Voucher staff side (Phase 1a) (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR.

## Files that change
- `db/migrations/00064_voucher_refusal_requests.sql`; `db/roles.sql` (points_admin grant).
- `db/queries/adjust.sql` (insert/lock/get/decide/expire/list refusals), `db/queries/ledger.sql`
  (voucher by code, scans of a voucher, reward snapshots page, vendor staff) + generated sqlc.
- `internal/ledger/voucher_staff.go` (+ JSON tags on `RewardSnapshot`, `VendorStaff`),
  `internal/ledger/pgrepo/voucher_staff.go`, `internal/ledger/handler/staff_vouchers.go`.
- `internal/adjust/refusal.go`, `internal/adjust/pgrepo/refusal.go`, `internal/adjust/handler/refusals.go`.
- `internal/server/staff/router.go` (routes, `Deps.Refusals`, `Deps.VoucherDesk`), `cmd/admin/main.go`.
- `contracts/http/admin.openapi.json`, `docs/openapi.json`; `ARCHITECTURE.md` (adjust and ledger rows, joins).
- `web/`: `src/features/vouchers/` (api, lookup, status, rewards, errors, i18n + locales, components),
  routes `_staff/vouchers/` (index + lazy, `$voucherId.lazy`), `_staff/rewards/` (index + lazy),
  `_staff/vendors/$vendorId_.staff.lazy` (`/vendors/$vendorId/staff`), nav items Vouchers (G H) and
  Rewards (G D; G E is the team's Creators), main locales (nav
  labels), generated `src/lib/api/generated/admin.ts`, `src/routeTree.gen.ts`.
- Tests: `internal/adjust/refusal_test.go` (rules, in memory), `internal/adjust/pgrepo/refusal_test.go`
  (Postgres as points_admin), `internal/ledger/voucher_staff_test.go`,
  `internal/ledger/pgrepo/voucher_staff_test.go`, `internal/server/staff/vouchers_test.go` (+ fakes in
  `router_test.go`, enum check in `contract_test.go`); web `lookup`, `status`, `rewards`, `errors`,
  locales and nav tests.

## Order of work
1. Migration, grants, queries, `make sqlc`.
2. Ledger refusal + reads with in-memory tests (coverage floor 95 %).
3. adjust `Refusals` (mirror of adjustments) with table tests; adapter; Postgres tests.
4. Handlers, routes, contract, `make openapi`; route tests.
5. Dashboard screens (lazy), texts, `bun run types`; web checks and bundle budget.
6. `make check`, `make cover-check`, plan-sync.

## Risks
- Money change (refund path reused, new caller): tech-lead review. The riskiest step is the shared
  transaction; Postgres tests cover approve once, concurrent approvals, rollback on a closed voucher,
  write-off pay-down and the funder shadow on.
- First-screen bundle: 148.5 → 149.2 KB gzip of 150 (two nav items, two route search checks).

## Proof
- `go test ./internal/adjust/... ./internal/ledger/... ./internal/server/staff/` (Postgres):
  `TestRefusalRefundOnPostgres` (refund written once, retried approval, audit rows, wallet = ledger),
  `TestRefusalSecondPersonInDatabase` (CHECKs, no DELETE), `TestRefusalExpiresOnPostgres`,
  `TestRefusalAfterVoucherClosed`, `TestConcurrentRefusalApprovalsRefundOnce`,
  `TestRefusalRefundInShadow`, `TestRefusalPaysDownWriteOff`, `TestVoucherDeskOnPostgres`;
  `TestVoucherRefundRoutes`, `TestVoucherReadRoutes`, `TestRoutesMatchContract`.
- `make check`, `make cover-check`; in `web/`: install, typecheck, lint, test, types-diff, build + budget.

## What the code does differently from the spec
Nothing.

## What the code does differently (chain integration, 2026-12-09)
- The vendor page (staff list and rewards) is `/vendors/$vendorId/staff`
  (`_staff/vendors/$vendorId_.staff.lazy.tsx`, outside the statement route's search check), not
  `/vendors/$vendorId`: vendor payables (intent 0026, earlier in the merge order) owns that path for
  the vendor's statement. Each page links to the other (`vch.statementLink`, `vendors.staffLink`);
  `VendorLink` in the voucher tables opens the staff page. e2e `vendor-staff.spec.ts` walks both links.
- The "G then" letter for Vouchers is `h`: `v` opens Reviews (intent 0050) and `p` Vendor payables.
- First-screen bundle on top of the earlier branches: 147.5 → 148.2 KB gzip of 150.

## What the code does differently (review fixes, 2026-12-10)
- **Owner never approves its refund.** `adjust.Refusals.Approve(ctx, id, approver, approverAppUser)`
  refuses 403 `SELF_ADJUSTMENT` when the approver's `sub` or the pass's `app_sub` is the voucher's
  `user_id` (the handler passes `staff.AppUser`). The dashboard hides Approve for the owner too
  (`offersRefundApprove`, `ownVoucher` in `features/vouchers/status.ts`) and says why
  (`vch.refund.ownVoucher`). Tests: `TestRefusalApproveOnceBySecondPerson` (in memory),
  `TestRefusalOwnVoucherOnPostgres`, `TestVoucherRefundRoutes` (app_sub passed on), web `status.test.ts`.
- **[proposal] Codes masked without `bp.adjust`** (spec, assumed list): `ledger.MaskCode`,
  `Voucher.Masked`, `VoucherDetail.Masked`; `handler/staff_vouchers.go` masks `GET /vouchers`,
  `/vouchers/{id}` and `/vouchers/by-code/{code}` (voucher and scan codes) unless the token has
  `bp.adjust`. Contract: `Voucher.code` pattern accepts the mask, descriptions say who sees what;
  `docs/openapi.json` and `admin.ts` regenerated. The voucher page shows no Copy button for a
  masked code (`isMaskedCode`, `vch.codeMasked`). Tests: `TestMaskCode`,
  `TestVoucherCodesMaskedWithoutAdjust`.
- Reject's step-up is tested (`TestVoucherRefundRoutes`, `stale` token → `STEP_UP_REQUIRED`).
