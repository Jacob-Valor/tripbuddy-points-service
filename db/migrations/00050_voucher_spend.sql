-- Voucher spend (intent 0034, Spec §2.1–§2.2, §4.3): what 00014 left out for the write path.
-- voucher_issue_requests makes POST /vouchers idempotent: the app sends one request_id per tap, and
-- a retry (same body) returns the first voucher; the same id with another body is refused.
-- write_off_recoveries records the part of a voucher refund that paid down an open fraud write-off
-- instead of going back to the wallet (Spec §2.2 step 1). A user's open write-off is the sum of
-- fraud_write_offs minus the sum of these rows; both tables are append-only.

-- +goose Up
CREATE TABLE voucher_issue_requests (
    user_id        text        NOT NULL CHECK (user_id <> ''),
    request_id     uuid        NOT NULL,
    request_sha256 bytea       NOT NULL CHECK (octet_length(request_sha256) = 32),
    voucher_id     bigint      NOT NULL UNIQUE REFERENCES vouchers (id),
    created_at     timestamptz NOT NULL,
    PRIMARY KEY (user_id, request_id)
);

CREATE TABLE write_off_recoveries (
    id         bigserial   PRIMARY KEY,
    user_id    text        NOT NULL CHECK (user_id <> ''),
    -- The refund's rule_key (voucher:{id}:refund:{user}:1): one recovery per refund, found on retry.
    source     text        NOT NULL UNIQUE CHECK (source <> ''),
    amount     integer     NOT NULL CHECK (amount > 0),
    created_at timestamptz NOT NULL
);

CREATE INDEX write_off_recoveries_user_idx ON write_off_recoveries (user_id);

-- Per-vendor limit (Spec §4.1: [2] per user per vendor per [30 days]) reads a user's vouchers at
-- one vendor by issue time.
CREATE INDEX vouchers_user_vendor_idx ON vouchers (user_id, vendor_id, issued_at) WHERE status IN ('issued', 'redeemed');

CREATE TRIGGER voucher_issue_requests_no_update_delete
    BEFORE UPDATE OR DELETE ON voucher_issue_requests
    FOR EACH ROW EXECUTE FUNCTION money_append_only();

CREATE TRIGGER voucher_issue_requests_no_truncate
    BEFORE TRUNCATE ON voucher_issue_requests
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

CREATE TRIGGER write_off_recoveries_no_update_delete
    BEFORE UPDATE OR DELETE ON write_off_recoveries
    FOR EACH ROW EXECUTE FUNCTION money_append_only();

CREATE TRIGGER write_off_recoveries_no_truncate
    BEFORE TRUNCATE ON write_off_recoveries
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

-- +goose Down
DROP INDEX vouchers_user_vendor_idx;
DROP TABLE write_off_recoveries;
DROP TABLE voucher_issue_requests;
