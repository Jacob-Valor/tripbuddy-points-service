-- Creator statement disputes and creator cash requests (intent 0045). A dispute is a case staff
-- record; only an approved creator cash request (an adjustment_requests row with target
-- 'creator_cash') changes what a creator is owed. 00007 and 00017 are never edited.

-- +goose Up
ALTER TABLE adjustment_requests
    ADD COLUMN target text NOT NULL DEFAULT 'wallet' CHECK (target IN ('wallet', 'creator_cash')),
    ADD COLUMN creator_kind text NULL CHECK (creator_kind IN ('adjustment', 'fraud_deduction', 'hold_release', 'cancel_hold')),
    ADD COLUMN hold_id bigint NULL REFERENCES creator_budget_holds (id),
    ADD COLUMN creator_entry_id bigint NULL REFERENCES creator_earnings (id),
    ADD CONSTRAINT adjustment_creator_kind CHECK ((target = 'creator_cash') = (creator_kind IS NOT NULL)),
    ADD CONSTRAINT adjustment_creator_needs_approval CHECK (target = 'wallet' OR needs_approval),
    ADD CONSTRAINT adjustment_fraud_negative CHECK (creator_kind IS DISTINCT FROM 'fraud_deduction' OR amount < 0),
    ADD CONSTRAINT adjustment_hold CHECK (COALESCE(creator_kind IN ('hold_release', 'cancel_hold'), false) = (hold_id IS NOT NULL)),
    ADD CONSTRAINT adjustment_hold_positive CHECK (creator_kind NOT IN ('hold_release', 'cancel_hold') OR amount > 0),
    DROP CONSTRAINT adjustment_entry,
    -- Approved means an entry, except an approved cancel_hold (never one) and an approved
    -- hold_release netted to 0 by the Founding Creator top-up (req. 10 step 4).
    ADD CONSTRAINT adjustment_entry CHECK (
        NOT (status = 'approved' AND COALESCE(creator_kind NOT IN ('cancel_hold', 'hold_release'), true))
        OR entry_id IS NOT NULL OR creator_entry_id IS NOT NULL),
    ADD CONSTRAINT adjustment_entry_only_approved CHECK (status = 'approved' OR (entry_id IS NULL AND creator_entry_id IS NULL)),
    ADD CONSTRAINT adjustment_cancel_hold_no_entry CHECK (creator_kind IS DISTINCT FROM 'cancel_hold' OR creator_entry_id IS NULL),
    ADD CONSTRAINT adjustment_entry_wallet CHECK (entry_id IS NULL OR target = 'wallet'),
    ADD CONSTRAINT adjustment_creator_entry_cash CHECK (creator_entry_id IS NULL OR target = 'creator_cash');

-- A hold has at most one live request and is decided once (0042 relies on it).
CREATE UNIQUE INDEX adjustment_requests_hold_live_idx ON adjustment_requests (hold_id) WHERE status IN ('pending', 'approved');
CREATE INDEX adjustment_requests_target_idx ON adjustment_requests (target, requested_at DESC);

CREATE TABLE creator_disputes (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id               text        NOT NULL CHECK (user_id <> ''),
    period_month          date        NOT NULL CHECK (extract(day FROM period_month) = 1),
    channel               text        NOT NULL CHECK (channel IN ('whatsapp', 'messenger', 'in_app', 'email', 'other')),
    received_at           timestamptz NOT NULL,
    summary               text        NOT NULL CHECK (char_length(btrim(summary)) BETWEEN 5 AND 1000),
    claimed_lak           bigint      NULL CHECK (claimed_lak >= 0),
    opened_by             text        NOT NULL CHECK (opened_by <> ''),
    opened_at             timestamptz NOT NULL,
    answered_by           text        NULL,
    answered_at           timestamptz NULL,
    status                text        NOT NULL CHECK (status IN ('open', 'no_change', 'corrected')),
    adjustment_request_id uuid        NULL REFERENCES adjustment_requests (id),
    resolved_by           text        NULL,
    resolved_at           timestamptz NULL,
    decision_reason       text        NULL,
    pay_by                timestamptz NULL,
    CHECK (received_at <= opened_at),
    CHECK ((answered_by IS NULL) = (answered_at IS NULL)),
    CHECK ((status = 'open') = (resolved_at IS NULL AND resolved_by IS NULL AND decision_reason IS NULL)),
    CHECK (status <> 'corrected' OR adjustment_request_id IS NOT NULL),
    CHECK ((status = 'corrected') = (pay_by IS NOT NULL)),
    CHECK (decision_reason IS NULL OR char_length(btrim(decision_reason)) >= 5)
);

CREATE UNIQUE INDEX creator_disputes_one_open_idx ON creator_disputes (user_id, period_month) WHERE status = 'open';
CREATE INDEX creator_disputes_status_idx ON creator_disputes (status, received_at DESC);
CREATE UNIQUE INDEX creator_disputes_request_idx ON creator_disputes (adjustment_request_id) WHERE adjustment_request_id IS NOT NULL;

-- A closed dispute is final; no dispute is ever deleted.
-- +goose StatementBegin
CREATE FUNCTION creator_dispute_closed_is_final() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = 'open' THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'creator_disputes: % is not allowed on a closed or any deleted dispute', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER creator_disputes_final BEFORE UPDATE OR DELETE ON creator_disputes
    FOR EACH ROW EXECUTE FUNCTION creator_dispute_closed_is_final();
CREATE TRIGGER creator_disputes_no_truncate BEFORE TRUNCATE ON creator_disputes
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

-- Owner's rights like v_admin_entries (00018): every manual creator cash row with no approved,
-- two-person creator cash request behind it. cmd/reconcile exits 1 on any row.
CREATE VIEW v_creator_cash_unapproved AS
SELECT e.id AS entry_id, e.user_id, e.kind, e.amount_lak, e.approval_id, e.created_at
FROM creator_earnings e
WHERE e.kind IN ('adjustment', 'fraud_deduction', 'hold_release')
  AND NOT EXISTS (
    SELECT 1 FROM adjustment_requests r
    WHERE r.target = 'creator_cash' AND r.status = 'approved'
      AND r.creator_entry_id = e.id AND r.id::text = e.approval_id
      AND r.user_id = e.user_id AND r.creator_kind = e.kind
      AND CASE WHEN e.kind = 'hold_release' THEN e.amount_lak BETWEEN 1 AND r.amount ELSE e.amount_lak = r.amount END
      AND r.decided_by <> r.requested_by
  );

-- +goose Down
DROP VIEW v_creator_cash_unapproved;
DROP TABLE creator_disputes;
DROP FUNCTION creator_dispute_closed_is_final();
DROP INDEX adjustment_requests_target_idx;
DROP INDEX adjustment_requests_hold_live_idx;
-- Down refuses while creator cash requests exist: the old adjustment_entry CHECK cannot hold them.
ALTER TABLE adjustment_requests
    DROP CONSTRAINT adjustment_creator_entry_cash,
    DROP CONSTRAINT adjustment_entry_wallet,
    DROP CONSTRAINT adjustment_cancel_hold_no_entry,
    DROP CONSTRAINT adjustment_entry_only_approved,
    DROP CONSTRAINT adjustment_entry,
    DROP COLUMN creator_entry_id,
    DROP COLUMN hold_id,
    DROP COLUMN creator_kind,
    DROP COLUMN target,
    ADD CONSTRAINT adjustment_entry CHECK ((status = 'approved') = (entry_id IS NOT NULL));
