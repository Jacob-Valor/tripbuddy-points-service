-- Staff adjustments (intent 0006). A request at or above the approval threshold waits for a second
-- person (decided_by <> requested_by); below it the requester's own request applies at once.
-- entry_id links the ledger entry (rule_key "adjustment:<id>").

-- +goose Up
CREATE TABLE adjustment_requests (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         text        NOT NULL CHECK (user_id <> ''),
    amount          integer     NOT NULL CHECK (amount <> 0),
    reason          text        NOT NULL CHECK (char_length(btrim(reason)) >= 5),
    requested_by    text        NOT NULL CHECK (requested_by <> ''),
    requested_at    timestamptz NOT NULL,
    needs_approval  boolean     NOT NULL,
    status          text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected')),
    decided_by      text        NULL,
    decided_at      timestamptz NULL,
    decision_reason text        NULL,
    entry_id        bigint      NULL REFERENCES point_entries (id),
    CONSTRAINT adjustment_second_person CHECK (NOT needs_approval OR decided_by IS NULL OR decided_by <> requested_by),
    CONSTRAINT adjustment_decided CHECK ((status = 'pending') = (decided_by IS NULL AND decided_at IS NULL)),
    CONSTRAINT adjustment_entry CHECK ((status = 'approved') = (entry_id IS NOT NULL))
);

CREATE INDEX adjustment_requests_status_idx ON adjustment_requests (status, requested_at DESC);
CREATE INDEX adjustment_requests_user_idx ON adjustment_requests (user_id, requested_at DESC);

-- +goose Down
DROP TABLE adjustment_requests;
