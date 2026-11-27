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
-- Reporting views (00006), read by cmd/monitor and cmd/reconcile.
GRANT SELECT ON v_earn_entries, v_inbound_events, v_wallet_ledger_mismatch TO points_app;
-- Request nonces (00012): the API records each signed call's nonce; cmd/retention deletes expired
-- ones (DELETE … WHERE expires_at needs SELECT). No UPDATE: a used nonce never changes.
GRANT SELECT, INSERT, DELETE ON request_nonces TO points_app;
-- Creator points (00015): the API reads accounts (the ID check that verifies them runs elsewhere),
-- appends entries and cash-out requests, and cannot change either; status changes are a later staff path.
GRANT SELECT, INSERT ON creator_point_entries, creator_cash_outs TO points_app;
GRANT SELECT ON creator_payout_accounts TO points_app;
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
GRANT SELECT ON monitor_alerts TO points_admin;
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
