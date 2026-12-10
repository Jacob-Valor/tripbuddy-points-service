# Plan: creator statement disputes and creator cash requests, step 0b (from spec.md 2026-12-09)
Status: built. Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR. Stacked on intent 0042 (PR #79).

## Files that change
- `db/migrations/00032_creator_disputes.sql`: `adjustment_requests` gains `target`, `creator_kind`,
  `hold_id` (FK `creator_budget_holds`), `creator_entry_id` (FK `creator_earnings`) and the spec's
  CHECKs; `adjustment_entry` redefined; unique live request per hold; `creator_disputes` with its
  CHECKs, indexes and the closed-is-final trigger; view `v_creator_cash_unapproved`.
- `db/roles.sql`: `points_admin` SELECT, INSERT and column UPDATE on `creator_disputes`;
  `points_app` SELECT on `v_creator_cash_unapproved`.
- `db/queries/adjust.sql` (`AdjustTotals` counts `target = 'wallet'` only; new columns; dispute,
  hold, statement and audit-trail queries), `db/queries/creator_cash.sql` (`GuaranteeTopup`,
  `InsertCorrectionEarning`, `UnapprovedCreatorCash`, `ListHolds` with the hold's live request).
- `internal/adjust`: `cash.go` (targets, kinds, `MaxCreatorAmount`, request checks, `requestCash`,
  `approveCash`), `dispute.go` (disputes, the Lao working-day clock, `Late`, `FirstAnswerDue`,
  `ResolveDue`, `PayBy`); `adjust.go` branches `Request` and `Approve` on target and takes the
  `creators` lock first in `decide`. `handler/disputes.go`; `pgrepo/dispute.go` (creators lock via
  `creator/pgrepo`, the row via `creatorcash/pgrepo.WithTx`).
- `internal/creatorcash`: `correction.go` (`ApplyCorrection`, keys, `NetRelease`,
  `GUARANTEE_PENDING`, `ErrKeyTaken`); holds carry their live request; state `open` / `decided`.
- `internal/server/staff/router.go`: five dispute routes, `settings.creator_max_amount_lak`.
- `cmd/reconcile`: exits 1 when `v_creator_cash_unapproved` has a row. Runbook: `ops/reconcile.md` "Creator cash (intent 0045)".
- `internal/arch_test.go`: the `adjust → creator` and `adjust → creatorcash` edges allowed.
- Contract: `contracts/http/admin.openapi.json` (paths, `CreatorDispute`, `CreatorDisputeDetail`,
  `CreatorStatement`, `AuditLine`, enums, request fields, error codes); `make openapi`.
- Dashboard: `features/creator-disputes` (api, helpers and tests, en + lo texts, `CreatorDisputes`
  section with list, filters, record form, detail and actions) on the lazy creators list page (all
  disputes) and creator page (that creator's); adjustments show creator cash in LAK with its kind
  and a link to the creator page; the holds table of `CreatorCashCloses` gets Release / Cancel
  (`HoldActions`); `e2e/creator-disputes.spec.ts`.
- `docs/must-test.md` (section "Creator disputes and creator cash requests").

## What the code does where the spec left room
- **Lock order** in approval: `creators` (EnsureCreator + LockCreator) → request → dispute. The
  request's `user_id` is read unlocked first (it never changes). Request filing locks the dispute
  row or an advisory key `adjust:hold:<id>`; no-change reads the linked request unlocked under the
  dispute lock, so no lock cycle exists.
- **Hold request amount**: an absent or 0 body `amount` means the hold's amount.
- **`dispute_id` on a request** is read through the dispute's current link
  (`creator_disputes.adjustment_request_id`), so an older, rejected request of the same dispute no
  longer shows the link.
- **Audit trail** of the dispute detail is read from `audit_log` (`subject_type` `creator_dispute`).
- **`overdue=true`** filters the open disputes in the service (only an open dispute can be overdue).
- **Expiry before every dispute read**: `Disputes`, `DisputeDetail`, `AnswerDispute` and `NoChange` expire stale requests first (req. 11), so no answer shows a request older than 72 h as `pending`.

## Departures from the spec
- **`pay_by` reads no batches**: 0043 is not built, so case 2 with K = M applies (spec req. 3 says
  so until 0043).
- **`GUARANTEE_PENDING` never fires yet**: 0044's pending guarantee lines do not exist; the port
  reports pending = false. Netting with an approved `guarantee_topup` row is live.
- **A creator cash key collision** returns 500 with "money bug" in the error (logged by the
  handler's 5xx path); no separate log line.

- **No disputes page, nav entry or eager text** (spec req. 15 asks for a "Creator disputes" page):
  the first-screen budget (150 KB) had ~47 bytes of room after #79's fix, so disputes are a section
  of the lazy creators pages and a row opens its detail below the list. The adjustments screens
  (first screen) label creator cash with the contract's words (`creator_cash · <kind>`, amount in
  LAK) instead of new translated text, and link to the creator page instead of a dispute page.

## Risks
- Negative corrections can leave a creator owing (finance, spec "Areas of concern").
- No CronJob change: reconcile already runs nightly and now also checks creator cash.

## Proof
- Unit: `TestCreatorCashRequestChecks`, `TestApproveCreatorCash`,
  `TestApproveCreatorCashKeyTakenWritesNothing`, `TestHoldRequests`, `TestOpenDisputeChecks`,
  `TestDisputeLifecycle`, `TestRejectedCorrectionReopensTheDispute`, `TestDisputeListFilters`,
  `TestDisputeClock`, `TestHoldRequestTTLIsTheAdjustmentTTL` (`internal/adjust`);
  `TestEnumsMatchGo`, `TestRoutesMatchContract`, `TestMeShowsPermissionsAndPolicy`
  (`internal/server/staff`); `TestCreatorDisputeVocabularyMatchesTheMigration` (`db`).
- Integration: `TestDisputeCorrectionOnPostgres`, `TestDisputeAfterWithdrawAndExpiryOnPostgres`,
  `TestHoldDecisionsOnPostgres`, `TestCreatorCashLockOrderOnPostgres`,
  `TestConcurrentCreatorCashApprovalsWriteOneRow`, `TestCreatorCashKeyTakenIsAMoneyBug`,
  `TestCreatorDisputeGuardsOnPostgres` (`internal/adjust/pgrepo`); `TestCreatorDisputeEndToEnd`
  (`cmd/admin`); `TestReconcile` (`cmd/reconcile`).
- Dashboard: `disputes.test.ts`, `locales.test.ts`, `nav.test.ts`; Playwright
  `e2e/creator-disputes.spec.ts` (en and lo).
- Commands: `nix develop -c make check`; CI's coverage run; in `web/` lint, typecheck, test,
  types-diff, build, budget, e2e.

## Follow-up: reconcile clears a corrected row (migration 00065)
Status: built. Closes "Not done: reconcile cannot clear a corrected row" of #95. Owner default
design: the bad row stays (append-only); its correction is an approved, two-person creator cash
request that names it plus that request's own `creator_earnings` row.

Data shape: one nullable column, `adjustment_requests.corrects_entry_id` (FK `creator_earnings`).
"Needs a correction" is one place, the view `v_creator_cash_unapproved`; the staff API asks it
(`NeedsCorrection`) instead of repeating its rules.

- `db/migrations/00065_creator_cash_corrections.sql`: the column; CHECK `adjustment_corrects_entry`
  (only `target = 'creator_cash'` with `creator_kind` `adjustment` or `fraud_deduction`); unique
  partial index `adjustment_requests_corrects_entry_idx` on `corrects_entry_id WHERE status =
  'approved'`; the view redefined (`CREATE OR REPLACE`, same columns, grants kept) to drop a row
  with an approved correction of the same `user_id` decided by someone other than its requester.
  Down restores the 00032 view.
- `db/roles.sql`: `points_admin` SELECT on `v_creator_cash_unapproved`.
- `db/queries/adjust.sql`: `InsertAdjustment` takes `corrects_entry_id`; `NeedsCorrection`.
- `internal/adjust`: `Request.CorrectsEntryID` (JSON `corrects_entry_id`, so both audit rows carry
  it), `NewRequest.CorrectsEntryID`, `CashTx.NeedsCorrection`. Request: wallet and hold kinds
  naming an entry → 422; an entry the view does not list for that `user_id` → 422. Approval checks
  the view again under the `creators` lock and refuses with 409 `ENTRY_CORRECTED`, nothing written.
- `internal/adjust/handler/staff.go`: body field `corrects_entry_id`.
- Contract: request field, `Adjustment.corrects_entry_id`, 422 and 409 texts; `make openapi`;
  `web` types regenerated.
- Dashboard: a dispute's "Propose correction" takes an optional row number (en + lo); the
  adjustment page shows `corrects #<id>` with the contract's words (no first-screen text).
- `ops/reconcile.md` "Creator cash (intent 0045)": the correction procedure and the new grant.
- `docs/must-test.md`: one row.

Decisions the brief left open:
- **[proposal]** Only a row the view lists can be named (not any manual row). The field means
  "this request settles a reconcile finding", so a row that was already approved, or already
  corrected, is refused with 422.
- **[proposal]** Several pending corrections of one row are allowed; the first approved wins and
  the others answer 409 `ENTRY_CORRECTED` at approval (staff reject them, or they expire).
- **[proposal]** The correction's amount is free (not forced to the bad row's opposite): the bad
  row may be wrong in size, not only unapproved.
- **[proposal]** A creator cash adjustment or fraud deduction with no dispute has no dashboard
  form today (staff API only, as before), so the dashboard field is on the dispute form only.

Proof: `TestReconcileCreatorCash` (`cmd/reconcile`: bad row → exit 1; pending and expired
corrections → still 1; approved → 0; a second approved correction refused by the index),
`TestEntryCorrectionOnPostgres` (rejected and pending leave the row listed, approval clears it,
both audit rows carry the id, `ENTRY_CORRECTED`, index), `TestCreatorCashRequestChecks` (table
rows), `TestCreatorDisputeEndToEnd` (`cmd/admin`: a wallet entry id → 422, correction through
HTTP, a corrected row → 422); `disputes.test.ts` (`parseEntryId`). The `TestReconcile` creator
cash step moved into `TestReconcileCreatorCash`.
