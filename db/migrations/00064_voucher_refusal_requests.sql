-- Intent 0056. A vendor refused a voucher (Spec §4.3, 0a/1a): support asks for the refund here and
-- a second admin approves it (Spec §6: every manual voucher refund, whatever its size). Approval
-- sets the voucher to refused and writes its one refund entry (rule_key
-- voucher:{id}:refund:{user}:1) in the same transaction. Same lifecycle as adjustment_requests
-- (00007, 00017): pending 72 h, then expired by 'system'; a requester may only withdraw their own.

-- +goose Up
CREATE TABLE voucher_refusal_requests (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    voucher_id      bigint      NOT NULL REFERENCES vouchers (id),
    -- Copied from the voucher when requested, for the queue; the voucher row stays the truth.
    user_id         text        NOT NULL CHECK (user_id <> ''),
    vendor_id       text        NOT NULL CHECK (vendor_id <> ''),
    cost_points     integer     NOT NULL CHECK (cost_points >= 0),
    reason          text        NOT NULL CHECK (char_length(btrim(reason)) >= 5),
    requested_by    text        NOT NULL CHECK (requested_by <> ''),
    requested_at    timestamptz NOT NULL,
    status          text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'expired', 'withdrawn')),
    decided_by      text        NULL,
    decided_at      timestamptz NULL,
    decision_reason text        NULL,
    -- NULL after approval only when the whole refund paid down an open write-off (Spec §2.2).
    refund_entry_id bigint      NULL REFERENCES point_entries (id),
    CONSTRAINT voucher_refusal_second_person
        CHECK (decided_by IS NULL OR decided_by <> requested_by OR status = 'withdrawn'),
    CONSTRAINT voucher_refusal_withdrawn_by_requester CHECK (status <> 'withdrawn' OR decided_by = requested_by),
    CONSTRAINT voucher_refusal_expired_by_system CHECK (status <> 'expired' OR decided_by = 'system'),
    CONSTRAINT voucher_refusal_decided CHECK ((status = 'pending') = (decided_by IS NULL AND decided_at IS NULL)),
    CONSTRAINT voucher_refusal_refund CHECK (refund_entry_id IS NULL OR status = 'approved')
);

-- One open or approved request per voucher: a second ask while one waits, or after the refund, is refused.
CREATE UNIQUE INDEX voucher_refusal_requests_open_idx ON voucher_refusal_requests (voucher_id)
    WHERE status IN ('pending', 'approved');
CREATE INDEX voucher_refusal_requests_status_idx ON voucher_refusal_requests (status, requested_at DESC);

-- +goose Down
DROP TABLE voucher_refusal_requests;
