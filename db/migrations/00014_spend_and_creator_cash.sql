-- Phase 1a money tables (Spec §2, §2.3, §5.1, B.3; TechStack §2 spend ownership, T9).
-- The backend owns rewards and vendor staff; points keeps snapshots of them from signed events.
-- A voucher copies its price and split when issued, so later reward changes never touch it.
-- Every scan request is kept once, refused ones and duplicates too. creator_earnings is cash in LAK,
-- never points. user_id is text with no FK, as in point_entries: users live in another database.

-- +goose Up
CREATE TABLE reward_snapshots (
    reward_id           text        PRIMARY KEY CHECK (reward_id <> ''),
    vendor_id           text        NOT NULL CHECK (vendor_id <> ''),
    cost_points         integer     NOT NULL CHECK (cost_points > 0),
    face_value_lak      bigint      NOT NULL CHECK (face_value_lak > 0),
    tripbuddy_share_lak bigint      NOT NULL,
    funded_by           text        NOT NULL CHECK (funded_by ~ '^(tripbuddy|vendor_split|sponsor:[A-Za-z0-9_-]{1,64})$'),
    min_bill_lak        bigint      NOT NULL CHECK (min_bill_lak >= 0),
    min_age             smallint    NOT NULL CHECK (min_age BETWEEN 13 AND 99),
    stock_limit         integer     NULL CHECK (stock_limit >= 0),
    -- Vendor notice day or reward withdrawn: no new vouchers from then; issued ones stay valid.
    hidden_from         timestamptz NULL,
    -- The backend's change counter: an older event never overwrites a newer snapshot.
    version             bigint      NOT NULL CHECK (version > 0),
    updated_at          timestamptz NOT NULL,
    CONSTRAINT reward_snapshots_share CHECK (
        tripbuddy_share_lak BETWEEN 0 AND face_value_lak
        AND (funded_by <> 'tripbuddy' OR tripbuddy_share_lak = face_value_lak)
    )
);

CREATE INDEX reward_snapshots_vendor_idx ON reward_snapshots (vendor_id);

-- Who may redeem at a vendor, and who may not spend there (Spec §4.1). Never taken from the token.
CREATE TABLE vendor_staff (
    vendor_id  text        NOT NULL CHECK (vendor_id <> ''),
    user_id    text        NOT NULL CHECK (user_id <> ''),
    active     boolean     NOT NULL,
    version    bigint      NOT NULL CHECK (version > 0),
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (vendor_id, user_id)
);

CREATE INDEX vendor_staff_user_idx ON vendor_staff (user_id) WHERE active;

-- Spend entry rule_key: voucher:{id}:spend:{user_id}:1; refund: voucher:{id}:refund:{user_id}:1
-- (Spec §4.3). The API takes the id from nextval first, so the entry and voucher name each other.
CREATE TABLE vouchers (
    id                  bigserial   PRIMARY KEY,
    user_id             text        NOT NULL CHECK (user_id <> ''),
    reward_id           text        NOT NULL REFERENCES reward_snapshots (reward_id),
    vendor_id           text        NOT NULL CHECK (vendor_id <> ''),
    -- QR content and backup code: 10 Crockford base32 characters (no I, L, O, U).
    code                text        NOT NULL UNIQUE CHECK (code ~ '^[0-9A-HJKMNP-TV-Z]{10}$'),
    cost_points         integer     NOT NULL CHECK (cost_points >= 0),
    face_value_lak      bigint      NOT NULL CHECK (face_value_lak > 0),
    tripbuddy_share_lak bigint      NOT NULL,
    funded_by           text        NOT NULL CHECK (funded_by ~ '^(tripbuddy|vendor_split|wheel_budget|sponsor:[A-Za-z0-9_-]{1,64})$'),
    min_bill_lak        bigint      NOT NULL CHECK (min_bill_lak >= 0),
    -- NULL only for a wheel prize, which costs no points.
    spend_entry_id      bigint      NULL UNIQUE REFERENCES point_entries (id),
    issued_at           timestamptz NOT NULL,
    expires_at          timestamptz NOT NULL,
    status              text        NOT NULL CHECK (status IN ('issued', 'redeemed', 'cancelled', 'expired', 'refused')),
    closed_at           timestamptz NULL,
    cancel_reason       text        NULL CHECK (cancel_reason IN ('user', 'vendor_closed', 'user_banned', 'user_deleted', 'number_reassigned')),
    -- NULL after a close when the whole refund went to an open fraud write-off (Spec §2.2).
    refund_entry_id     bigint      NULL UNIQUE REFERENCES point_entries (id),
    -- Copied from the accepted scan; received_at (server time) decides order, scanned_at is the
    -- phone's clock, recorded only.
    scan_id             uuid        NULL UNIQUE,
    bill_amount_lak     bigint      NULL,
    scanned_at          timestamptz NULL,
    received_at         timestamptz NULL,
    CONSTRAINT vouchers_share CHECK (
        tripbuddy_share_lak BETWEEN 0 AND face_value_lak
        AND (funded_by NOT IN ('tripbuddy', 'wheel_budget') OR tripbuddy_share_lak = face_value_lak)
    ),
    CONSTRAINT vouchers_wheel CHECK (
        (funded_by = 'wheel_budget') = (spend_entry_id IS NULL)
        AND (funded_by = 'wheel_budget') = (cost_points = 0)
    ),
    CONSTRAINT vouchers_validity CHECK (expires_at > issued_at),
    CONSTRAINT vouchers_closed CHECK ((status = 'issued') = (closed_at IS NULL) AND closed_at >= issued_at),
    CONSTRAINT vouchers_cancel_reason CHECK ((status = 'cancelled') = (cancel_reason IS NOT NULL)),
    -- A user may cancel within 24 h of issue (Spec §2.2); other cancels have no window.
    CONSTRAINT vouchers_user_cancel_window CHECK (cancel_reason <> 'user' OR closed_at <= issued_at + interval '24 hours'),
    CONSTRAINT vouchers_expired CHECK (status <> 'expired' OR closed_at >= expires_at),
    CONSTRAINT vouchers_refund CHECK (refund_entry_id IS NULL OR status IN ('cancelled', 'expired', 'refused')),
    -- Phase 1a is online only: a redeem is received while the voucher is valid. Phase 1b (late
    -- offline scans, Spec §2.3) replaces this constraint.
    CONSTRAINT vouchers_redeemed CHECK (
        CASE WHEN status = 'redeemed'
             THEN num_nulls(scan_id, bill_amount_lak, received_at) = 0
                  AND bill_amount_lak >= min_bill_lak
                  AND received_at >= issued_at AND received_at < expires_at
                  AND closed_at = received_at
             ELSE num_nonnulls(scan_id, bill_amount_lak, scanned_at, received_at) = 0
        END
    )
);

CREATE INDEX vouchers_user_idx ON vouchers (user_id, id DESC);
CREATE INDEX vouchers_reward_live_idx ON vouchers (reward_id) WHERE status IN ('issued', 'redeemed');
CREATE INDEX vouchers_issued_idx ON vouchers (issued_at) INCLUDE (user_id);
CREATE INDEX vouchers_open_expiry_idx ON vouchers (expires_at) WHERE status = 'issued';
CREATE INDEX vouchers_vendor_open_idx ON vouchers (vendor_id) WHERE status = 'issued';
CREATE INDEX vouchers_vendor_redeemed_idx ON vouchers (vendor_id, received_at)
    INCLUDE (tripbuddy_share_lak, bill_amount_lak) WHERE status = 'redeemed';
CREATE INDEX vouchers_redeemed_idx ON vouchers (received_at) INCLUDE (user_id, vendor_id) WHERE status = 'redeemed';

-- One row per scan request. scan_id comes from the vendor app: the same scan_id again is a retry
-- and gets this row's result; a reused scan_id with a different body (request_sha256) is refused.
CREATE TABLE voucher_scans (
    scan_id         uuid        PRIMARY KEY,
    request_sha256  bytea       NOT NULL CHECK (octet_length(request_sha256) = 32),
    code            text        NOT NULL CHECK (char_length(code) BETWEEN 1 AND 64),
    voucher_id      bigint      NULL REFERENCES vouchers (id),
    vendor_id       text        NOT NULL CHECK (vendor_id <> ''),
    staff_user_id   text        NOT NULL CHECK (staff_user_id <> ''),
    device_id       text        NULL CHECK (char_length(device_id) BETWEEN 1 AND 128),
    bill_amount_lak bigint      NULL CHECK (bill_amount_lak > 0),
    scanned_at      timestamptz NULL,
    received_at     timestamptz NOT NULL,
    result          text        NOT NULL CHECK (result IN ('redeemed', 'already_redeemed', 'unknown_code', 'wrong_vendor', 'not_staff', 'voucher_closed', 'bill_too_low', 'redeem_off')),
    CONSTRAINT voucher_scans_voucher CHECK (
        CASE WHEN result = 'unknown_code' THEN voucher_id IS NULL
             WHEN result IN ('redeemed', 'already_redeemed', 'wrong_vendor', 'voucher_closed', 'bill_too_low') THEN voucher_id IS NOT NULL
             ELSE true
        END
    ),
    CONSTRAINT voucher_scans_redeemed_bill CHECK (result <> 'redeemed' OR bill_amount_lak IS NOT NULL)
);

CREATE UNIQUE INDEX voucher_scans_one_redeem_idx ON voucher_scans (voucher_id) WHERE result = 'redeemed';
CREATE INDEX voucher_scans_voucher_idx ON voucher_scans (voucher_id, received_at) WHERE voucher_id IS NOT NULL;
CREATE INDEX voucher_scans_vendor_idx ON voucher_scans (vendor_id, received_at);

ALTER TABLE vouchers ADD CONSTRAINT vouchers_scan_fk FOREIGN KEY (scan_id) REFERENCES voucher_scans (scan_id);

-- +goose StatementBegin
CREATE FUNCTION vouchers_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    e point_entries%ROWTYPE;
    s voucher_scans%ROWTYPE;
BEGIN
    IF TG_OP IN ('DELETE', 'TRUNCATE') THEN
        RAISE EXCEPTION 'vouchers rows are never deleted: % is not allowed', TG_OP
            USING ERRCODE = 'restrict_violation';
    END IF;

    IF TG_OP = 'INSERT' THEN
        IF NEW.status <> 'issued' THEN
            RAISE EXCEPTION 'a voucher is inserted as issued, not %', NEW.status
                USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.spend_entry_id IS NOT NULL THEN
            SELECT * INTO e FROM point_entries WHERE id = NEW.spend_entry_id;
            IF NOT FOUND OR e.type <> 'spend' OR e.user_id <> NEW.user_id OR e.amount <> -NEW.cost_points
               OR e.rule_key <> format('voucher:%s:spend:%s:1', NEW.id, NEW.user_id) THEN
                RAISE EXCEPTION 'voucher %: entry % is not its spend entry', NEW.id, NEW.spend_entry_id
                    USING ERRCODE = 'check_violation';
            END IF;
        END IF;
        RETURN NEW;
    END IF;

    -- UPDATE: in Phase 1a only an issued voucher changes, once, and only its closing columns.
    IF OLD.status <> 'issued' THEN
        RAISE EXCEPTION 'voucher % is % and can no longer change', OLD.id, OLD.status
            USING ERRCODE = 'restrict_violation';
    END IF;
    IF (NEW.id, NEW.user_id, NEW.reward_id, NEW.vendor_id, NEW.code, NEW.cost_points, NEW.face_value_lak,
        NEW.tripbuddy_share_lak, NEW.funded_by, NEW.min_bill_lak, NEW.spend_entry_id, NEW.issued_at, NEW.expires_at)
       IS DISTINCT FROM
       (OLD.id, OLD.user_id, OLD.reward_id, OLD.vendor_id, OLD.code, OLD.cost_points, OLD.face_value_lak,
        OLD.tripbuddy_share_lak, OLD.funded_by, OLD.min_bill_lak, OLD.spend_entry_id, OLD.issued_at, OLD.expires_at) THEN
        RAISE EXCEPTION 'voucher %: only status and closing columns may change', OLD.id
            USING ERRCODE = 'restrict_violation';
    END IF;
    IF NEW.refund_entry_id IS NOT NULL THEN
        SELECT * INTO e FROM point_entries WHERE id = NEW.refund_entry_id;
        IF NOT FOUND OR e.type <> 'refund' OR e.user_id <> NEW.user_id OR e.amount > NEW.cost_points
           OR e.rule_key <> format('voucher:%s:refund:%s:1', NEW.id, NEW.user_id) THEN
            RAISE EXCEPTION 'voucher %: entry % is not its refund entry', NEW.id, NEW.refund_entry_id
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    IF NEW.scan_id IS NOT NULL THEN
        SELECT * INTO s FROM voucher_scans WHERE scan_id = NEW.scan_id;
        IF NOT FOUND OR s.result <> 'redeemed' OR s.voucher_id <> NEW.id OR s.vendor_id <> NEW.vendor_id
           OR s.bill_amount_lak <> NEW.bill_amount_lak OR s.received_at <> NEW.received_at
           OR s.scanned_at IS DISTINCT FROM NEW.scanned_at THEN
            RAISE EXCEPTION 'voucher %: scan % is not its redeem scan', NEW.id, NEW.scan_id
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER vouchers_guard_row
    BEFORE INSERT OR UPDATE OR DELETE ON vouchers
    FOR EACH ROW EXECUTE FUNCTION vouchers_guard();

CREATE TRIGGER vouchers_no_truncate
    BEFORE TRUNCATE ON vouchers
    FOR EACH STATEMENT EXECUTE FUNCTION vouchers_guard();

-- Creator cash ledger in LAK (Spec §5.1, B.0 step 3, B.3). Append-only; the amount owed is the sum
-- of a creator's rows. A post_day row is the estimate the dashboard shows; month_close carries the
-- difference to the final amount after the 15-day check, so a closed month never changes.
CREATE TABLE creator_earnings (
    id              bigserial     PRIMARY KEY,
    user_id         text          NOT NULL CHECK (user_id <> ''),
    kind            text          NOT NULL CHECK (kind IN ('post_day', 'migration', 'month_close', 'payout', 'fraud_deduction', 'adjustment')),
    amount_lak      bigint        NOT NULL,
    idempotency_key text          NOT NULL UNIQUE CHECK (idempotency_key LIKE kind || ':%'),
    post_id         text          NULL CHECK (post_id <> ''),
    earn_day        date          NULL,
    metric          text          NULL CHECK (metric IN ('reel_views_40s', 'photo_clicks_10s')),
    quantity        integer       NULL CHECK (quantity > 0),
    rate_lak        numeric(12,4) NULL CHECK (rate_lak > 0),
    period_month    date          NULL CHECK (extract(day FROM period_month) = 1),
    payout_batch_id text          NULL CHECK (payout_batch_id <> ''),
    bank_reference  text          NULL CHECK (bank_reference <> ''),
    approval_id     text          NULL CHECK (approval_id <> ''),
    reason          text          NULL,
    created_by      text          NOT NULL CHECK (created_by <> ''),
    created_at      timestamptz   NOT NULL,
    CONSTRAINT creator_earnings_sign_by_kind CHECK (
        (kind IN ('post_day', 'migration') AND amount_lak > 0)
        OR (kind IN ('payout', 'fraud_deduction') AND amount_lak < 0)
        OR (kind = 'adjustment' AND amount_lak <> 0)
        OR kind = 'month_close'
    ),
    -- One row per post per Lao day: the key is built from the post and the day.
    CONSTRAINT creator_earnings_post_day CHECK (
        CASE WHEN kind = 'post_day'
             THEN num_nulls(post_id, earn_day, metric, quantity, rate_lak) = 0
                  AND amount_lak = floor(quantity * rate_lak)
                  AND idempotency_key = format('post_day:%s:%s', post_id, to_char(earn_day, 'YYYY-MM-DD'))
             ELSE num_nonnulls(post_id, earn_day, metric, quantity, rate_lak) = 0
        END
    ),
    -- One close row per creator per month.
    CONSTRAINT creator_earnings_month_close CHECK (
        (kind = 'month_close') = (period_month IS NOT NULL)
        AND (kind <> 'month_close' OR idempotency_key = format('month_close:%s:%s', user_id, to_char(period_month, 'YYYY-MM')))
    ),
    -- One payout row per creator per approved batch, with the bank transfer reference.
    CONSTRAINT creator_earnings_payout CHECK (
        (kind = 'payout') = (payout_batch_id IS NOT NULL)
        AND (kind = 'payout') = (bank_reference IS NOT NULL)
        AND (kind <> 'payout' OR idempotency_key = format('payout:%s:%s', payout_batch_id, user_id))
    ),
    -- Payout batches and manual changes always have a second approver (Spec §6).
    CONSTRAINT creator_earnings_approval CHECK ((kind IN ('payout', 'fraud_deduction', 'adjustment')) = (approval_id IS NOT NULL)),
    -- reason IS NOT NULL: a CHECK that evaluates to NULL passes, so a missing reason must be refused explicitly.
    CONSTRAINT creator_earnings_reason CHECK (kind NOT IN ('fraud_deduction', 'adjustment', 'migration') OR (reason IS NOT NULL AND char_length(btrim(reason)) >= 5))
);

CREATE INDEX creator_earnings_user_idx ON creator_earnings (user_id, id) INCLUDE (kind, amount_lak);
CREATE INDEX creator_earnings_user_day_idx ON creator_earnings (user_id, earn_day) WHERE kind = 'post_day';
CREATE INDEX creator_earnings_day_idx ON creator_earnings (earn_day) INCLUDE (user_id, amount_lak) WHERE kind = 'post_day';
CREATE INDEX creator_earnings_batch_idx ON creator_earnings (payout_batch_id) INCLUDE (amount_lak) WHERE kind = 'payout';

-- +goose StatementBegin
CREATE FUNCTION money_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only: % is not allowed', TG_TABLE_NAME, TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER voucher_scans_no_update_delete
    BEFORE UPDATE OR DELETE ON voucher_scans
    FOR EACH ROW EXECUTE FUNCTION money_append_only();

CREATE TRIGGER voucher_scans_no_truncate
    BEFORE TRUNCATE ON voucher_scans
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

CREATE TRIGGER creator_earnings_no_update_delete
    BEFORE UPDATE OR DELETE ON creator_earnings
    FOR EACH ROW EXECUTE FUNCTION money_append_only();

CREATE TRIGGER creator_earnings_no_truncate
    BEFORE TRUNCATE ON creator_earnings
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

-- +goose Down
DROP TABLE creator_earnings;
DROP TABLE voucher_scans, vouchers;
DROP TABLE vendor_staff;
DROP TABLE reward_snapshots;
DROP FUNCTION money_append_only();
DROP FUNCTION vouchers_guard();
