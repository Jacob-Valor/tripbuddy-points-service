-- Ops script, not a migration. Run as the schema owner after every `make migrate` (idempotent):
--   psql "$MIGRATE_DATABASE_URL" -v ON_ERROR_STOP=1 -f db/roles.sql
--   psql "$MIGRATE_DATABASE_URL" -c "ALTER ROLE points_app PASSWORD '<from the secret store>'"
-- points_app is the API's runtime role (DATABASE_URL). It owns nothing, so it cannot ALTER, DROP or
-- disable the append-only trigger, and it can only append to the ledger.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'points_app') THEN
        CREATE ROLE points_app LOGIN;
    END IF;
END
$$;

REVOKE ALL ON ALL TABLES IN SCHEMA public FROM points_app;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM points_app;

GRANT USAGE ON SCHEMA public TO points_app;
GRANT SELECT, INSERT ON point_entries, fraud_write_offs, post_decisions, inbound_events TO points_app;
GRANT UPDATE ON inbound_events TO points_app;
-- INSERT creates a missing wallet; UPDATE also covers SELECT … FOR UPDATE.
GRANT SELECT, INSERT, UPDATE ON wallets TO points_app;
-- Kill switches (00004): the admin API upserts switches; the audit table is append-only.
GRANT SELECT, INSERT, UPDATE ON kill_switches TO points_app;
GRANT SELECT, INSERT ON kill_switch_changes TO points_app;
-- Monitor (00005): cmd/monitor also runs as points_app; it reads the ledger only through the views.
GRANT SELECT, INSERT, UPDATE ON monitor_alerts, monitor_state TO points_app;
-- Reporting views (00006), read by cmd/monitor and cmd/reconcile; admin entries (00018), cmd/monitor.
GRANT SELECT ON v_earn_entries, v_inbound_events, v_wallet_ledger_mismatch, v_admin_entries TO points_app;
-- Voucher views (00060, intent 0055), cmd/monitor's vendor and voucher rules.
GRANT SELECT ON v_voucher_issues, v_voucher_redemptions TO points_app;
-- Request nonces (00012): the API records each signed call's nonce; cmd/retention deletes expired
-- ones (DELETE … WHERE expires_at needs SELECT). No UPDATE: a used nonce never changes.
GRANT SELECT, INSERT, DELETE ON request_nonces TO points_app;
-- User status (00013): user.banned / user.unbanned upsert a row (version guard); the post earn
-- rule reads it. No DELETE: a ban state is replaced by a newer version, never removed.
GRANT SELECT, INSERT, UPDATE ON user_status TO points_app;
-- Earn eligibility (00016): user.earning_changed upserts a row (version guard); the post earn rule
-- reads it. No DELETE: a state is replaced by a newer version, never removed.
GRANT SELECT, INSERT, UPDATE ON earn_eligibility TO points_app;
-- Old wallet migration (00019): cmd/import-wallets runs as points_app and appends one record per
-- user (append-only: no UPDATE or DELETE); its entry and creator row use the grants above and below.
GRANT SELECT, INSERT ON wallet_migrations TO points_app;
-- Creator eligibility (00029, intent 0041): creator.eligibility_changed appends history
-- (append-only) and moves the creators row. Only EnsureCreator inserts (user_id, updated_at), so a
-- new row starts at version 0, not payout-ready; UPDATE on updated_at also lets every points_app
-- locker take SELECT … FOR UPDATE. Only the event handler's ApplyCreator writes payout_ready (code rule).
GRANT SELECT, INSERT ON creator_eligibility TO points_app;
GRANT SELECT, INSERT (user_id, updated_at), UPDATE (version, payout_ready, payout_ready_first_at, updated_at)
    ON creators TO points_app;

-- Funder accounts (00021, intent 0028): the shadow moves them in the ledger write; cmd/reconcile
-- reads them. Gaps are append-only.
GRANT SELECT, INSERT, UPDATE ON funder_accounts TO points_app;
GRANT SELECT, INSERT ON funder_shadow_gaps TO points_app;
-- Entry moves (00023, intent 0033): appended with the funder accounts (append-only: no UPDATE or
-- DELETE); cmd/reconcile reads them.
GRANT SELECT, INSERT ON entry_moves TO points_app;
-- Budget slices (00025, intent 0030): with the funder shadow on, a TripBuddy earn draws one slice of
-- its budget and appends its draw (append-only); cmd/reconcile reads the account check view.
GRANT SELECT, UPDATE ON account_slices TO points_app;
GRANT SELECT, INSERT ON budget_draws TO points_app;
GRANT SELECT ON v_account_mismatch TO points_app;
-- Campaign earns (00028, intent 0037): an earn reads its campaign, gates and draws sponsor slices and
-- appends its decision (append-only).
GRANT SELECT ON campaigns TO points_app;
GRANT SELECT, INSERT ON campaign_decisions TO points_app;
-- End-account slices (00027, intent 0036): the shadow moves end slices in place (UPDATE above, no
-- INSERT or DELETE) and appends a gap when they cannot give a move out; cmd/reconcile reads the view.
GRANT SELECT, INSERT ON end_slice_gaps TO points_app;
GRANT SELECT ON v_end_account_mismatch TO points_app;
-- Vendor payable (00061, intent 0026): cmd/payables (and later the voucher redeem) adds a vendor's
-- account on its first owed line and appends owed lines (append-only); cmd/reconcile reads them and
-- the payment requests. No UPDATE or DELETE. INSERT on point_accounts is not limited to vendor:
-- rows (accepted risk, intent 0026 plan.md "Risks").
GRANT SELECT, INSERT ON point_accounts, vendor_payable_entries TO points_app;
GRANT SELECT ON vendor_payment_requests TO points_app;
-- Reviews (00052, intent 0050): review.created / review.deleted record and move the review row and
-- its media hashes in the event transaction; own-venue reads vendor_staff (granted below). The
-- monitor reads the queue only through v_review_queue (00053; written_at since 00063).
GRANT SELECT, INSERT, UPDATE ON reviews TO points_app;
GRANT SELECT, INSERT ON review_media TO points_app;
GRANT SELECT ON v_review_queue TO points_app;
-- Daily streak (00055, intent 0051): a counted open appends its day and saved days (append-only);
-- the app's streak read and the backend's 8 PM reminder list read them.
GRANT SELECT, INSERT ON streak_days TO points_app;
-- User ages (00057, intent 0052): user.age_changed upserts a row (version guard); every earn reads
-- it. Account deletions (00058, intent 0053): the deletion events upsert a row; earns and
-- cmd/deletion read it. No DELETE: a state is replaced by a newer version, never removed.
GRANT SELECT, INSERT, UPDATE ON user_ages, account_deletions TO points_app;
-- Test group (00058, intent 0054): earns read the run and append a user's assignment once
-- (append-only); only the staff API starts or ends a run.
GRANT SELECT ON test_group_changes TO points_app;
GRANT SELECT, INSERT ON test_group_members TO points_app;
GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO points_app;

-- points_admin is the staff API's role (cmd/admin, ADMIN_DATABASE_URL; intents 0006-0007). It posts
-- adjustments through the ledger (append-only entries, wallet cache), decides requests, writes the
-- audit log (append-only) and flips kill switches. It cannot touch events or post decisions.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'points_admin') THEN
        CREATE ROLE points_admin LOGIN;
    END IF;
END
$$;

REVOKE ALL ON ALL TABLES IN SCHEMA public FROM points_admin;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM points_admin;
GRANT USAGE ON SCHEMA public TO points_admin;
GRANT SELECT, INSERT ON point_entries TO points_admin;
GRANT SELECT, INSERT, UPDATE ON wallets TO points_admin;
GRANT SELECT, INSERT, UPDATE ON adjustment_requests TO points_admin;
GRANT SELECT, INSERT ON audit_log TO points_admin;
GRANT SELECT, INSERT, UPDATE ON kill_switches TO points_admin;
GRANT SELECT, INSERT ON kill_switch_changes TO points_admin;
-- Staff adjustments move funder accounts in shadow too (00021).
GRANT SELECT, INSERT, UPDATE ON funder_accounts TO points_admin;
GRANT SELECT, INSERT ON funder_shadow_gaps TO points_admin;
-- Adjustments append their entry moves (00023); sponsor statements (staff route, intent 0033) read
-- them.
GRANT SELECT, INSERT ON entry_moves TO points_admin;
-- Entries the staff API posts move end slices too (00027, UPDATE on account_slices below): a staff
-- debit finishes in end:taken_back; a move out of an end account they cannot give appends a gap.
GRANT SELECT, INSERT ON end_slice_gaps TO points_admin;
GRANT SELECT ON monitor_alerts TO points_admin;
-- The staff wallet view's locked points subtract a take-back's write-off (intent 0032): read only.
GRANT SELECT ON fraud_write_offs TO points_admin;

-- Issue log (00024, intent 0030): staff request and decide issues (UPDATE only moves a pending row
-- to its decision, trigger issue_log_guard), add a sponsor's account on its first purchase and
-- move budget and sponsor slices on approval (00025; account_balances is their sum, a view), and
-- create and end campaigns. No DELETE anywhere.
GRANT SELECT, INSERT, UPDATE ON issue_log, account_slices, campaigns TO points_admin;
GRANT SELECT ON account_balances TO points_admin;
GRANT SELECT, INSERT ON campaign_refunds TO points_admin;
GRANT SELECT, INSERT ON point_accounts TO points_admin;
-- Vendor payable (00061-00062, intent 0026): staff request and decide payments (UPDATE only moves a
-- pending row to its decision, trigger), open and close disputes (UPDATE only closes, trigger),
-- append paid and refunded lines and, before a decision, the vendor's missing owed lines
-- (point_accounts INSERT just above). Payments read the payout.all kill switch (SELECT above). No
-- DELETE anywhere.
GRANT SELECT, INSERT, UPDATE ON vendor_payment_requests, vendor_disputes TO points_admin;
GRANT SELECT, INSERT ON vendor_payable_entries TO points_admin;
-- Campaign summaries (intent 0037) read the decisions.
GRANT SELECT ON campaign_decisions TO points_admin;
-- Creator eligibility (00029, intent 0041): the staff creators routes read both tables. UPDATE
-- (updated_at) lets staff lockers take FOR UPDATE and INSERT (user_id, updated_at) lets an approval
-- add a missing row; neither can make a creator payout-ready (version and payout_ready untouched).
GRANT SELECT ON creators, creator_eligibility TO points_admin;
GRANT INSERT (user_id, updated_at), UPDATE (updated_at) ON creators TO points_admin;
-- Review queue (intent 0050): staff decisions move the review row and post its earn (with the shadow
-- on, a budget draw) or its take-back (clamped; the rest a write-off), re-checking ban and
-- eligibility at approval. No DELETE anywhere.
GRANT SELECT, UPDATE ON reviews TO points_admin;
GRANT SELECT ON user_status, earn_eligibility TO points_admin;
GRANT INSERT ON fraud_write_offs, budget_draws TO points_admin;
-- Test group (00058, intent 0054): staff start and end a run (append-only) and read group sizes.
GRANT SELECT, INSERT ON test_group_changes TO points_admin;
GRANT SELECT ON test_group_members TO points_admin;
-- A flagged review's approval re-checks the author through EarnRefusal (intents 0050, 0052-0054):
-- it reads ages and deletions and, like the event path, may assign a first-seen user to a run.
GRANT SELECT ON user_ages, account_deletions TO points_admin;
GRANT INSERT ON test_group_members TO points_admin;
-- Staff user status (intent 0057) reads user_status, earn_eligibility, user_ages and
-- account_deletions through the SELECT grants above; only points_app writes them (from the events).
GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO points_admin;

-- points_report runs the monthly report job (cmd/report, REPORT_DATABASE_URL; intent 0008). It
-- reads the ledger, write-offs and wallet cache and appends report runs; it changes nothing else.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'points_report') THEN
        CREATE ROLE points_report LOGIN;
    END IF;
END
$$;

REVOKE ALL ON ALL TABLES IN SCHEMA public FROM points_report;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM points_report;
GRANT USAGE ON SCHEMA public TO points_report;
GRANT SELECT ON point_entries, fraud_write_offs, wallets TO points_report;
GRANT SELECT, INSERT ON report_runs TO points_report;
-- The staff API lists and downloads stored runs.
GRANT SELECT ON report_runs TO points_admin;
-- Ledger picture views (00020, intent 0027): Finance (points_report) and the points dashboard
-- (points_admin) read budgets, end totals and sponsor statements; points_app never does.
GRANT SELECT ON v_points_given_monthly, v_end_totals_monthly, v_sponsor_statement_monthly, v_wallet_picture
    TO points_report, points_admin;
-- Month close (00026, intent 0031): cmd/close reads the ledger and wallets (above) and appends
-- period_closes; no role may change a stored close (trigger), no other role reads it yet.
GRANT SELECT, INSERT ON period_closes TO points_report;
-- Vendor payables line of the monthly report (intent 0026): read only.
GRANT SELECT ON point_accounts, vendor_payable_entries, vendor_disputes TO points_report;

-- Phase 1a money tables (00014). points_app issues, cancels, expires and redeems vouchers, applies
-- reward and staff snapshots from backend events, and appends creator post_day rows. A voucher's
-- copied price and split are never updatable, for any role (column grants + vouchers_guard).
GRANT SELECT, INSERT, UPDATE ON reward_snapshots, vendor_staff TO points_app;
GRANT SELECT, INSERT ON vouchers, voucher_scans, creator_earnings TO points_app;
GRANT UPDATE (status, closed_at, cancel_reason, refund_entry_id, scan_id, bill_amount_lak, scanned_at, received_at)
    ON vouchers TO points_app;
-- Voucher spend (00050, intent 0034): an issue appends its request row; a refund that pays down an
-- open write-off appends its recovery. Both append-only.
GRANT SELECT, INSERT ON voucher_issue_requests, write_off_recoveries TO points_app;
-- points_admin refunds a refused voucher by hand (Spec §4.3), closes a vendor's open vouchers and
-- appends creator payout, adjustment and fraud rows once a second person has approved them.
GRANT SELECT ON vouchers, voucher_scans, reward_snapshots, vendor_staff TO points_admin;
GRANT UPDATE (status, closed_at, cancel_reason, refund_entry_id) ON vouchers TO points_admin;
GRANT SELECT, INSERT ON write_off_recoveries TO points_admin;
GRANT SELECT, INSERT ON creator_earnings TO points_admin;
-- Manual refusal refunds (00064, intent 0056): staff request and decide them; UPDATE only moves a
-- pending row to its decision (the CHECKs keep the second person). No DELETE.
GRANT SELECT, INSERT, UPDATE ON voucher_refusal_requests TO points_admin;
-- points_report reads them for the farming report (D.8), creator cash owed (D.9c) and vendor statements.
GRANT SELECT ON vouchers, voucher_scans, reward_snapshots, creator_earnings TO points_report;

-- Creator pay from views (00031, intent 0042). points_app appends counts and decisions from
-- creator.views_qualified and, as cmd/creatorclose, the month close, its lines and the holds; no
-- role may change a stored row (triggers). points_admin reads them all for the staff routes;
-- points_report reads the close, its lines and the holds (Finance).
GRANT SELECT, INSERT ON creator_posts, creator_post_days, creator_view_counts,
    creator_month_closes, creator_month_lines, creator_budget_holds TO points_app;
GRANT SELECT ON creator_posts, creator_post_days, creator_view_counts,
    creator_month_closes, creator_month_lines, creator_budget_holds TO points_admin;
GRANT SELECT ON creator_month_closes, creator_month_lines, creator_budget_holds TO points_report;

-- Creator disputes and creator cash requests (00032, intent 0045). points_admin records and closes
-- disputes; the identity columns never change after the insert (no column grant), and the trigger
-- keeps a closed dispute final. points_app reads only the reconcile view (cmd/reconcile), never
-- adjustment_requests itself.
GRANT SELECT, INSERT ON creator_disputes TO points_admin;
GRANT UPDATE (answered_by, answered_at, status, adjustment_request_id, resolved_by, resolved_at, decision_reason, pay_by)
    ON creator_disputes TO points_admin;
GRANT SELECT ON v_creator_cash_unapproved TO points_app;
-- points_admin reads it to accept a correction only for a row it lists (00065).
GRANT SELECT ON v_creator_cash_unapproved TO points_admin;

-- Creator payout (00066, intent 0043). points_admin builds, decides and records batches and their
-- lines, writes export rows (append-only) and places and releases staff holds; each UPDATE moves
-- only the columns of an allowed move (guard triggers). points_app writes ban holds in the event
-- transaction (insert, a newer ban, the unban), reads lines (intent 0046 skips a creator with an
-- open line) and the monitor's view; nothing on batches or exports. No DELETE anywhere.
GRANT SELECT, INSERT ON creator_payout_batches, creator_payout_lines, creator_payout_exports, creator_payout_holds
    TO points_admin;
GRANT UPDATE (status, decided_by, decided_at, decision_reason, approved_total_lak, closed_at)
    ON creator_payout_batches TO points_admin;
GRANT UPDATE (status, cancel_cause, export_id, payout_entry_id, bank_reference, failed_reason, confirm_reason,
    recorded_by, recorded_at) ON creator_payout_lines TO points_admin;
GRANT UPDATE (released_by, released_at, release_reason, outcome, request_id) ON creator_payout_holds TO points_admin;
GRANT SELECT, INSERT ON creator_payout_holds TO points_app;
GRANT UPDATE (kind, ends_at, review_due_at, event_id, released_by, released_at, release_reason, outcome)
    ON creator_payout_holds TO points_app;
GRANT SELECT ON creator_payout_lines, v_payout_batch_mismatch TO points_app;
GRANT SELECT ON creator_payout_batches, creator_payout_lines, creator_payout_exports, creator_payout_holds
    TO points_report;

-- Founding Creator guarantee (00068, intent 0044). points_app is cmd/guarantee: it appends one line
-- per creator and month, never changes one. points_admin approves or excludes a pending line; the
-- guard trigger lets only those columns move, once. No DELETE anywhere.
GRANT SELECT, INSERT ON guarantee_lines TO points_app;
GRANT SELECT, UPDATE (outcome, entry_id, decided_by, decided_at, reason) ON guarantee_lines TO points_admin;
GRANT SELECT ON guarantee_lines TO points_report;

-- Migrated creator cash returns (00067, intent 0046): cmd/return-migrated-cash runs as points_app
-- and appends one record per user (append-only) with its to_points row and entry (grants above);
-- Finance reads the records.
GRANT SELECT, INSERT ON migrated_cash_returns TO points_app;
GRANT SELECT ON migrated_cash_returns TO points_report;
