-- Who and which install wrote an entry (intent 0009; Spec B.1 gap, draft 13; Spec §3.0 install id).
-- Expand-only: nullable, filled when tripbuddy-backend sends them on post.created.

-- +goose Up
ALTER TABLE point_entries
    ADD COLUMN phone_id  text NULL CHECK (char_length(phone_id) BETWEEN 1 AND 128),
    ADD COLUMN device_id text NULL CHECK (char_length(device_id) BETWEEN 1 AND 128);

CREATE INDEX point_entries_device_idx ON point_entries (device_id, created_at) WHERE device_id IS NOT NULL;

-- +goose Down
DROP INDEX point_entries_device_idx;
ALTER TABLE point_entries DROP COLUMN device_id, DROP COLUMN phone_id;
