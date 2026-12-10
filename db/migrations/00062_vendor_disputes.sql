-- Vendor statement disputes (intent 0026; Spec §5.2 "mistakes by the [7th]"): a vendor reports a
-- mistake on a statement. A dispute naming a voucher holds that voucher's owed line (held_lak, its
-- copied share) out of what may be paid until the dispute is closed; one without a voucher holds
-- nothing (for example "a voucher is missing"). Rows are never deleted; an UPDATE only closes an
-- open dispute.

-- +goose Up
CREATE TABLE vendor_disputes (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id  text        NOT NULL REFERENCES point_accounts (id) CHECK (account_id ~ '^vendor:'),
    month       date        NOT NULL CHECK (extract(day FROM month) = 1),
    voucher_id  bigint      NULL REFERENCES vouchers (id),
    held_lak    bigint      NOT NULL CHECK (held_lak >= 0),
    reason      text        NOT NULL CHECK (char_length(btrim(reason)) >= 5),
    opened_by   text        NOT NULL CHECK (opened_by <> ''),
    opened_at   timestamptz NOT NULL,
    status      text        NOT NULL CHECK (status IN ('open', 'closed')),
    closed_by   text        NULL,
    closed_at   timestamptz NULL,
    resolution  text        NULL,
    CONSTRAINT vendor_disputes_held CHECK (voucher_id IS NOT NULL OR held_lak = 0),
    CONSTRAINT vendor_disputes_closed CHECK (
        (status = 'open') = (closed_by IS NULL AND closed_at IS NULL AND resolution IS NULL)
        AND (status = 'open' OR (closed_by <> '' AND char_length(btrim(resolution)) >= 5 AND closed_at >= opened_at))
    )
);

-- At most one open dispute per voucher line.
CREATE UNIQUE INDEX vendor_disputes_one_open_idx ON vendor_disputes (voucher_id) WHERE status = 'open' AND voucher_id IS NOT NULL;
CREATE INDEX vendor_disputes_account_idx ON vendor_disputes (account_id, month);

-- +goose StatementBegin
CREATE FUNCTION vendor_disputes_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF OLD.status = 'open'
            AND (NEW.id, NEW.account_id, NEW.month, NEW.voucher_id, NEW.held_lak, NEW.reason, NEW.opened_by, NEW.opened_at)
                IS NOT DISTINCT FROM
                (OLD.id, OLD.account_id, OLD.month, OLD.voucher_id, OLD.held_lak, OLD.reason, OLD.opened_by, OLD.opened_at)
        THEN
            RETURN NEW;
        END IF;
    END IF;
    RAISE EXCEPTION 'vendor_disputes rows are append-only; only an open dispute may be closed (%)', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER vendor_disputes_append_only
    BEFORE UPDATE OR DELETE ON vendor_disputes
    FOR EACH ROW EXECUTE FUNCTION vendor_disputes_guard();

CREATE TRIGGER vendor_disputes_no_truncate
    BEFORE TRUNCATE ON vendor_disputes
    FOR EACH STATEMENT EXECUTE FUNCTION vendor_disputes_guard();

-- +goose Down
DROP TABLE vendor_disputes;
DROP FUNCTION vendor_disputes_guard();
