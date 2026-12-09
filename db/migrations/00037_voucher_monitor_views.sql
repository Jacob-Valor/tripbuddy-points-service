-- Voucher read model for the monitor (intent 0044, Spec §6): rules vendor_spike (P1),
-- vendor_day_high (P2) and voucher_user_day_high (P2). Like 00006 and 00018, the views run with the
-- owner's rights: points_app gets SELECT on the views (db/roles.sql), and cmd/monitor never names
-- vouchers itself. Only the columns the rules read: no code, price or scan data.

-- +goose Up
-- Every voucher by when it was issued (all statuses: a cancelled or refused voucher was still
-- issued). The existing vouchers_issued_idx (issued_at) INCLUDE (user_id) serves the time filter.
CREATE VIEW v_voucher_issues AS
SELECT id AS voucher_id, user_id, vendor_id, funded_by, issued_at
FROM vouchers;

-- Redeemed vouchers by when the server received the accepted scan (received_at decides order,
-- 00014). vouchers_redeemed_idx (received_at) INCLUDE (user_id, vendor_id) WHERE status = 'redeemed'
-- serves the time filter.
CREATE VIEW v_voucher_redemptions AS
SELECT id AS voucher_id, user_id, vendor_id, received_at
FROM vouchers
WHERE status = 'redeemed';

-- Weekly farming report (Spec D.8, intent 0044): accounts linked by the same verified phone. The
-- device link already has point_entries_device_idx (00010).
CREATE INDEX point_entries_phone_idx ON point_entries (phone_id) WHERE phone_id IS NOT NULL;

-- +goose Down
DROP INDEX point_entries_phone_idx;
DROP VIEW v_voucher_redemptions;
DROP VIEW v_voucher_issues;
