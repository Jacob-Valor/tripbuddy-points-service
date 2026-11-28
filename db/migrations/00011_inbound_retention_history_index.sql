-- Intent 0014 (database review of draft 16, findings #1, #4, #6).
-- payload becomes nullable so cmd/retention can drop raw bodies after INBOUND_PAYLOAD_RETENTION;
-- dedupe replay reads only result and payload_sha256, which stay.
-- point_entries_user_id_desc_idx serves UserEntries (history page): user_id = $1, id < $2, newest
-- first, LIMIT n, without reading and sorting every entry of the user.
-- inbound_events_payload_kept_idx: the existing inbound_events_received_idx also covers rows already
-- pruned, so every daily batch would walk past all of them (a growing scan); the partial index holds
-- only rows that still have a payload and shrinks as they are pruned.

-- +goose Up
ALTER TABLE inbound_events ALTER COLUMN payload DROP NOT NULL;

CREATE INDEX point_entries_user_id_desc_idx ON point_entries (user_id, id DESC);

CREATE INDEX inbound_events_payload_kept_idx ON inbound_events (received_at) WHERE payload IS NOT NULL;

-- +goose Down
DROP INDEX inbound_events_payload_kept_idx;
DROP INDEX point_entries_user_id_desc_idx;

-- Pruned payloads cannot be restored: refuse loudly rather than invent or delete rows.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM inbound_events WHERE payload IS NULL) THEN
        RAISE EXCEPTION 'inbound_events has pruned payloads (NULL); NOT NULL cannot be restored without losing data';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE inbound_events ALTER COLUMN payload SET NOT NULL;
