-- Vendor payable (intent 0026, vendor half; Spec §5.2, §6, B.3; Decisions #21): one LAK account per
-- vendor around the points ledger. It records what TripBuddy owes each vendor from its redeemed
-- vouchers (tripbuddy_share_lak, copied at issue) and what was paid, never points. A vendor account
-- is a point_accounts row of kind vendor and unit lak, added by the first owed line.

-- +goose Up
ALTER TABLE point_accounts DROP CONSTRAINT point_accounts_id_check;
ALTER TABLE point_accounts ADD CONSTRAINT point_accounts_id_check CHECK (id ~ '^(budget:[a-z][a-z0-9_]{0,63}|sponsor:[A-Za-z0-9_-]{1,64}|end:(redeemed|expired|taken_back|converted)|vendor:[A-Za-z0-9_-]{1,64})$');
ALTER TABLE point_accounts DROP CONSTRAINT point_accounts_kind_check;
ALTER TABLE point_accounts ADD CONSTRAINT point_accounts_kind_check CHECK (kind IN ('budget', 'sponsor', 'end', 'vendor'));
-- A vendor account holds LAK owed, every other account points.
ALTER TABLE point_accounts ADD CONSTRAINT point_accounts_vendor_lak CHECK ((kind = 'vendor') = (unit = 'lak'));

-- A payment to a vendor (TripBuddy paid it) or a refund of one (the money came back, so it is owed
-- again). Every request waits for a second person (Spec §6), expires after [72 h] like the issue log.
-- month: the statement it pays (a finished Lao month, first day). Amounts are positive LAK.
CREATE TABLE vendor_payment_requests (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    kind            text        NOT NULL CHECK (kind IN ('payment', 'refund')),
    account_id      text        NOT NULL REFERENCES point_accounts (id) CHECK (account_id ~ '^vendor:'),
    month           date        NOT NULL CHECK (extract(day FROM month) = 1),
    amount_lak      bigint      NOT NULL CHECK (amount_lak > 0 AND amount_lak <= 10000000000),
    bank_reference  text        NOT NULL CHECK (char_length(btrim(bank_reference)) BETWEEN 1 AND 128),
    reason          text        NOT NULL CHECK (char_length(btrim(reason)) >= 5),
    requested_by    text        NOT NULL CHECK (requested_by <> ''),
    created_at      timestamptz NOT NULL,
    status          text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'expired', 'withdrawn')),
    decided_by      text        NULL,
    decided_at      timestamptz NULL,
    decision_reason text        NULL,
    CONSTRAINT vendor_payment_second_person CHECK (status NOT IN ('approved', 'rejected') OR decided_by <> requested_by),
    CONSTRAINT vendor_payment_withdrawn_by_requester CHECK (status <> 'withdrawn' OR decided_by = requested_by),
    CONSTRAINT vendor_payment_expired_by_system CHECK (status <> 'expired' OR decided_by = 'system'),
    CONSTRAINT vendor_payment_decided CHECK ((status = 'pending') = (decided_by IS NULL AND decided_at IS NULL))
);

CREATE INDEX vendor_payment_requests_status_idx ON vendor_payment_requests (status, created_at DESC);
CREATE INDEX vendor_payment_requests_account_idx ON vendor_payment_requests (account_id, created_at DESC);

-- +goose StatementBegin
CREATE FUNCTION vendor_payment_requests_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF OLD.status = 'pending'
            AND (NEW.id, NEW.kind, NEW.account_id, NEW.month, NEW.amount_lak, NEW.bank_reference, NEW.reason, NEW.requested_by, NEW.created_at)
                IS NOT DISTINCT FROM
                (OLD.id, OLD.kind, OLD.account_id, OLD.month, OLD.amount_lak, OLD.bank_reference, OLD.reason, OLD.requested_by, OLD.created_at)
        THEN
            RETURN NEW;
        END IF;
    END IF;
    RAISE EXCEPTION 'vendor_payment_requests rows are append-only; only a pending row may be decided (%)', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER vendor_payment_requests_append_only
    BEFORE UPDATE OR DELETE ON vendor_payment_requests
    FOR EACH ROW EXECUTE FUNCTION vendor_payment_requests_guard();

CREATE TRIGGER vendor_payment_requests_no_truncate
    BEFORE TRUNCATE ON vendor_payment_requests
    FOR EACH STATEMENT EXECUTE FUNCTION vendor_payment_requests_guard();

-- The vendor's LAK account, append-only. amount_lak is what the vendor is owed: owed + (one row per
-- redeemed voucher, its copied share), paid − and refunded + (one row per approved request). The
-- balance is the sum; lao_month is the statement the row belongs to (the voucher's received_at, the
-- approval's decided_at, in Lao time). idempotency_key makes a repeat a no-op.
CREATE TABLE vendor_payable_entries (
    id              bigserial   PRIMARY KEY,
    account_id      text        NOT NULL REFERENCES point_accounts (id) CHECK (account_id ~ '^vendor:'),
    kind            text        NOT NULL CHECK (kind IN ('owed', 'paid', 'refunded')),
    amount_lak      bigint      NOT NULL,
    lao_month       date        NOT NULL CHECK (extract(day FROM lao_month) = 1),
    idempotency_key text        NOT NULL UNIQUE,
    voucher_id      bigint      NULL UNIQUE REFERENCES vouchers (id),
    request_id      uuid        NULL UNIQUE REFERENCES vendor_payment_requests (id),
    created_at      timestamptz NOT NULL,
    CONSTRAINT vendor_payable_entries_shape CHECK (CASE kind
        WHEN 'owed' THEN amount_lak >= 0 AND voucher_id IS NOT NULL AND request_id IS NULL
            AND idempotency_key = format('owed:%s', voucher_id)
        WHEN 'paid' THEN amount_lak < 0 AND request_id IS NOT NULL AND voucher_id IS NULL
            AND idempotency_key = format('paid:%s', request_id)
        WHEN 'refunded' THEN amount_lak > 0 AND request_id IS NOT NULL AND voucher_id IS NULL
            AND idempotency_key = format('refunded:%s', request_id)
    END)
);

CREATE INDEX vendor_payable_entries_account_idx ON vendor_payable_entries (account_id, lao_month) INCLUDE (kind, amount_lak);

CREATE TRIGGER vendor_payable_entries_no_update_delete
    BEFORE UPDATE OR DELETE ON vendor_payable_entries
    FOR EACH ROW EXECUTE FUNCTION money_append_only();

CREATE TRIGGER vendor_payable_entries_no_truncate
    BEFORE TRUNCATE ON vendor_payable_entries
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

-- +goose Down
DROP TABLE vendor_payable_entries;
DROP TABLE vendor_payment_requests;
DROP FUNCTION vendor_payment_requests_guard();
DELETE FROM point_accounts WHERE kind = 'vendor';
ALTER TABLE point_accounts DROP CONSTRAINT point_accounts_vendor_lak;
ALTER TABLE point_accounts DROP CONSTRAINT point_accounts_kind_check;
ALTER TABLE point_accounts ADD CONSTRAINT point_accounts_kind_check CHECK (kind IN ('budget', 'sponsor', 'end'));
ALTER TABLE point_accounts DROP CONSTRAINT point_accounts_id_check;
ALTER TABLE point_accounts ADD CONSTRAINT point_accounts_id_check CHECK (id ~ '^(budget:[a-z][a-z0-9_]{0,63}|sponsor:[A-Za-z0-9_-]{1,64}|end:(redeemed|expired|taken_back|converted))$');
