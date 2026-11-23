-- Spec B.1: earn/refund add points, spend/take_back/expiry remove them; admin may go either way.
-- inbound_events.payload_sha256 lets a reused event_id with a different body be rejected instead of
-- silently replaying the first result. NULL only for rows received before this migration.

-- +goose Up
ALTER TABLE point_entries ADD CONSTRAINT point_entries_amount_sign_by_type CHECK (
    (type IN ('earn', 'refund') AND amount > 0)
    OR (type IN ('spend', 'take_back', 'expiry') AND amount < 0)
    OR type = 'admin'
);

ALTER TABLE inbound_events ADD COLUMN payload_sha256 bytea NULL;

-- +goose Down
ALTER TABLE inbound_events DROP COLUMN payload_sha256;
ALTER TABLE point_entries DROP CONSTRAINT point_entries_amount_sign_by_type;
