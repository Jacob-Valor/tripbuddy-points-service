# Plan: Reels and review earning, the review queue and its 36 h alert (from spec.md 2026-12-09)
Status: built (`feature/review-earn`). Accepted by: Jacob-Valor (product owner and tech lead), by merging this PR; the
product owner accepts intent, spec and plan together with the code in this PR.

## Files that change
- `intent/0050-review-reel-earn/{intent,spec,plan}.md`.
- `db/migrations/00052_reviews.sql` (new): `reviews` (one row per decided review: rule inputs,
  outcome, status, flags, spot-check and queue state, entry, paid / taken back / written off,
  staff decision) and `review_media` (user, file hash, review).
- `db/migrations/00053_review_queue_view.sql` (new): `v_review_queue(review_id, kind,
  queued_at)`, the monitor's only way to the queue.
- `db/migrations/00063_review_queue_written_at.sql` (new): `v_review_queue` gains `written_at`
  (`CREATE OR REPLACE VIEW`, grant kept) for `review_spotcheck_late`.
- `db/migrations/00054_review_switch_off.sql` (new, review fix): seeds `earn.rule.review` off with
  its `kill_switch_changes` row (precedent 00028); a row set before it is turned off too. No
  `KeyPattern` change: the key already matches `earn.rule.<name>`. **[proposal]**
- `web/src/features/kill-switches/incident.ts` (review round 2): `earn.rule.review` joins
  `OFF_BY_DEFAULT`, so its seeded-off state is not counted as a "switches off" incident.
- `db/roles.sql`: `points_app` SELECT, INSERT, UPDATE `reviews`; SELECT, INSERT `review_media`;
  SELECT `v_review_queue`. `points_admin` SELECT, UPDATE `reviews`; SELECT `user_status`,
  `earn_eligibility`; INSERT `fraud_write_offs`, `budget_draws` (a staff approval books an earn, a
  rejection may write off).
- `db/queries/ledger.sql`: `GetReview`, `LockReview` (`FOR UPDATE`), `InsertReview`,
  `UpdateReview`, `InsertReviewMedia`, `ReviewSlots` (daily and place slots), `ReviewTextUsed`,
  `ReviewMediaUsed`, `ActiveVendorStaff` (reads `vendor_staff`), `ReviewQueue`.
  `db/queries/monitor.sql`: `MonitorReviewQueue` (oldest `queued_at`, count, from
  `v_review_queue`). `make sqlc` regenerates `ledgerdb`, `monitordb` and the `models.go` of every
  sqlc package (new tables), all generated.
- `internal/earn/review.go` (new): `RuleReview`, `KindPost` / `KindReel`, outcomes
  (`own_venue`, `place_review_limit`, `daily_review_limit`, `held_for_review`), flags,
  `ReviewSettings` / `DefaultReview` (Appendix A brackets), `ReviewCreated`, `ReviewState`,
  `Settings.DecideReview`, `ReviewPoints`, `SpotCheck` (SHA-256 of `"spot:"+id`, first 8 bytes mod
  100 < 10), rule keys. `settings.go`: `Settings.Review`. `earn.go`: `PostCreated.Kind`.
- `internal/ledger/review.go` (new): event types, source, reasons (`Review`, `Reel`,
  `ReviewDeleted`, `ReviewRejected`), statuses, queues, `Review` row and `Queue()`, the `ReviewTx`
  port, `review.created` validation and apply (wallet lock → existing row → refusal → rules →
  automatic check → `PostEntry` → spot-check sample → row and media).
  `review_deleted.go` (new): `review.deleted` and the shared `takeBackReview` (one take-back key
  for deletion and staff rejection; deletion only while locked).
  `review_decide.go` (new): `Service.DecideReview` for staff (wallet lock → row lock → flagged:
  refusal recheck, cap re-clamp, pay; spot-check: mark checked or take back), `Reviews`,
  `ReviewByID`, `ReviewPaused`; error codes `REVIEW_NOT_FOUND`, `REVIEW_NOT_IN_QUEUE`,
  `EARN_PAUSED`.
  `service.go`: `eventTypes` gains both review events; `post.created` validates `kind` and books
  a reel with reason `Reel`. `repo.go`: `Tx` embeds `ReviewTx`; `Reader` gains `ReviewQueue`,
  `Review`.
- `internal/ledger/pgrepo/review.go` (new): the port on `ledgerdb`.
- `internal/review` (new module): `review.go` (service: list, get, approve with the default
  reason, reject with a required reason, audit row `review.approved` / `review.rejected`, switch
  read before the transaction; `Actor` = token `sub` + `app_sub`; a review whose author is either
  → 403 `SELF_ADJUSTMENT` before the transaction, as the author never changes; the audit's after
  carries `actor_app_user`), `handler/staff.go` (routes), `pgrepo/repo.go` (one transaction:
  `ledger/pgrepo.WithTx` + `ledger.Service.DecideReview` + `audit/pgrepo`).
- `internal/server/staff/router.go`: `GET /reviews`, `GET /reviews/{id}` (`bp.read`), `POST
  /reviews/{id}/approve|reject` (`bp.adjust` + `StepUp` **[proposal]**); `cmd/admin/main.go`
  wires it.
- `internal/monitor/rules.go`: `review_queue_old` (P2, `ReviewQueueMaxAge` 36 h),
  `review_escalated` (P2, `ReviewEscalateAfter` = `earn.DefaultReview.FlaggedDueAfter` 48 h),
  `review_spotcheck_late` (P2, `ReviewSpotCheckLateAfter` = `SpotCheckDueAfter` 5 days), the
  cutoffs `ReviewEscalatedBefore` / `ReviewSpotCheckLateBefore`, metrics; `pgrepo/repo.go` reads
  them (`MonitorReviewQueue` takes both cutoffs).
- `internal/arch_test.go`: `review` is a domain with an adapter; edges review → ledger, audit,
  earn only; nothing imports `review` but `cmd/admin` and the staff router.
- Contracts: `contracts/events/review.{created,deleted}.v1.schema.json` + 7 vectors;
  `contracts/upstream/core/events/post.created.v1.schema.json` gains `kind` + 2 vectors (proposal,
  `core.ref` commit still pending); `contracts/http/api.openapi.json` (request `oneOf`, four new
  outcomes); `contracts/http/admin.openapi.json` (reviews paths, `Review`, `ReviewDecision`,
  `ReviewQueue`, `ReviewStatus`, `ReviewFlag`); `docs/openapi.json` (`make openapi`);
  `contracts/README.md`.
- Docs: `docs/events.md` (§4 outcomes, `kind`, `review.created`, `review.deleted`; planned
  `review.approved` removed), `docs/must-test.md` (new section), `README.md`, `ARCHITECTURE.md`
  (modules, owned tables and views, joins), `ops/monitor.md` (rule, view, runbook
  `review_queue_old`), `ops/bands.yaml`, `ops/kill-switches.md` (`earn.rule.review`).
- Dashboard: `web/src/features/reviews` (api, schema, status, components: queue table with
  All / Flagged / Spot-check tabs, detail sheet with metadata only, approve with an optional
  reason, reject with a required one; neither offered on the staff member's own review,
  `ownReview` by `sub` or `app_sub`, a note instead), its own `locales/{en,lo}.json` behind
  `useReviewsI18n` (as `features/funds`) and only `nav.reviews` in the main locale files; route
  `web/src/routes/_staff/reviews/index.tsx` + `index.lazy.tsx` (split like issues and campaigns
  to stay under the 150 KB first-screen budget); nav entry (shortcut G V); regenerated
  `src/lib/api/generated/admin.ts` and `routeTree.gen.ts`. Step-up needs nothing new: the
  points client already asks for a fresh sign-in on `STEP_UP_REQUIRED` and resends.
- Tests: `internal/earn/review_test.go`; `internal/ledger/review_test.go`,
  `memreview_test.go`, `memrepo_test.go`, `contract_test.go`, `eligibility_test.go`;
  `internal/ledger/pgrepo/e2e_review_test.go` (signed HTTP on Postgres; `TestHTTPReviewSeededOff`,
  the others turn the rule on with `ruleOn`, shared with the campaign tests);
  `internal/server/staff/reviews_test.go` (step-up, own review by `sub` and `app_sub`),
  `router_test.go`, `contract_test.go`; `cmd/admin/main_test.go` (as `points_admin`: seeded off →
  `EARN_PAUSED`, own review → `SELF_ADJUSTMENT`); `internal/monitor/rules_test.go`,
  `bands_test.go`, `pgrepo/review_test.go`; `db/vocabulary_test.go`;
  `web/src/features/reviews/status.test.ts` (`ownReview`).

## What the code does differently (follow-up commits: queue due times, 48 h rule, 5-day deadline)
- **Due times.** `earn.ReviewSettings` gains `FlaggedDueAfter` [48 h] and `SpotCheckDueAfter`
  [5 days]; `ledger.Review.Due` / `WithDue` compute `due_at` and `overdue` (strictly after) when a
  review is read, never stored. `ReviewQueue` (sql) now sorts by the same due expression, with the
  two durations passed as interval parameters (`ledger.ReviewQueueQuery`), instead of by
  `queued_at`. Contract: `Review.due_at` (optional) and `overdue` (required);
  `docs/openapi.json` and `web/src/lib/api/generated/admin.ts` regenerated.
- **48 h rule.** New P2 `review_escalated` instead of extending `review_queue_old` (spec req. 10
  says why). No auto-approval: every flagged item was flagged because a duplicate was found, so
  none meets Spec §4.4 "no duplicate found"; the path would be dead code (spec req. 11). Assumed, to
  confirm (product owner).
- **5-day deadline.** New P2 `review_spotcheck_late` on `written_at` + 5 days; needs
  `v_review_queue.written_at`, added in migration 00063 (the intent named only 00052 and 00053; it
  follows account lifecycle 00057-00059, the voucher views 00060 and vendor payable 00061-00062
  below this branch). The message names the unlock from `monitor.Settings.ReviewLock`
  (= `earn.DefaultReview.Lock`), not a hard-coded default.
- **Dashboard.** The Reviews table leads with the due time and an "Overdue" mark, the sheet shows
  the due time and its rule (`rev.dueAt`, `rev.overdue`, `rev.dueRule.*`, English and Lao). The
  route was already lazy (`index.tsx` + `index.lazy.tsx`); the new code stays in its chunk (first
  screen unchanged at 148.7 KB of 150 KB).
- Runbooks `ops/monitor.md review_escalated`, `review_spotcheck_late`; bands in `ops/bands.yaml`;
  rows in `docs/must-test.md`.
- Tests: `internal/ledger/review_due_test.go` (`TestReviewDue`, `TestReviewsSortedByDue`),
  `TestReviewQueueSortedByDueOnPostgres` (`ledger/pgrepo`), `TestEvaluateReviewDue`,
  `TestReviewDueCutoffs`, `TestReviewSpotCheckLateNamesTheLock` (`monitor`), `TestReviewDueMetrics`
  (`monitor/pgrepo`, the view change on Postgres), `TestReviewQueueRoutes` asserts `due_at` /
  `overdue`, `dueRule` in `status.test.ts`.

## Order of work
1. Migrations, grants, queries, `make sqlc`.
2. `earn` rules and table test.
3. Ledger event paths (create, delete), memRepo, table tests, then the staff decision.
4. Postgres adapter and the signed HTTP integration tests.
5. `review` module, staff routes, `cmd/admin`, arch table, end-to-end test as `points_admin`.
6. Monitor rule, view query, runbook and band.
7. Contracts, `make openapi`, docs, dashboard.

## Left to the follow-up PR (#89, feature/review-due)
#83 built the review earn without the spec's due and overdue times (req. 7), their display on the
dashboard (req. 8), and the `review_escalated` and `review_spotcheck_late` monitor rules with
migration 00063 (req. 10). This branch is #89 and builds them: see "What the code does
differently" above.

## Risks
- Money: an approval pays outside the event path. It runs under the same wallet lock and
  `PriorPosting`, re-checks ban, eligibility and the day's room, and the review row lock orders
  wallet → review as the event path does, so two staff decisions cannot both pay.
- A spot-check rejection and a deletion share one take-back key: at most one take-back per review.
- `points_admin` gains INSERT on `fraud_write_offs` and `budget_draws` and UPDATE on `reviews`:
  needed because the staff decision books through `PostEntry` (clamp, shadow).
- Self-dealing: a staff member could pay their own flagged review or clear their own spot-check.
  Refused by `sub` and `app_sub` (intent 0029's rule); a staff member whose pass names no app
  account is matched by `sub` only, as adjustments.
- The automatic check depends on the backend sending exact hashes (trimmed text, file bytes as
  uploaded); a different normalisation only makes the check miss, never pay twice.
- Not taken: holding unflagged reviews 48 h before paying (Spec §4.4 reads either way; paid
  locked for 7 days is reversible); a separate moderator permission (docs name none).

## Proof
- `make check` (vet, lint, sqlc-diff, openapi-diff, tidy-check, full tests with Docker).
- `EARN_COVER_MIN=98 LEDGER_COVER_MIN=95 scripts/cover-check.sh`.
- `make plan-sync BASE=develop` with a PR body naming `Intent: intent/0050-review-reel-earn`.
- In `web/`: `bun install --frozen-lockfile && bun run typecheck && bun run lint && bun test && bun run types-diff`.
- Named tests: `docs/must-test.md` "Reels and review earning".
