-- Transaction monitor (cmd/monitor): one row per alert, plus small key/value state (Telegram update
-- offset). At most one open alert per fingerprint (rule + subject); a cleared alert keeps its row.

-- +goose Up
CREATE TABLE monitor_alerts (
    id                  bigserial PRIMARY KEY,
    fingerprint         text        NOT NULL,
    rule                text        NOT NULL,
    severity            text        NOT NULL CHECK (severity IN ('P1', 'P2')),
    summary             text        NOT NULL,
    opened_at           timestamptz NOT NULL,
    last_seen_at        timestamptz NOT NULL,
    -- When the opening message went out, and where (Telegram chat and message; NULL for the log sink).
    notified_at         timestamptz NULL,
    chat_id             bigint      NULL,
    message_id          bigint      NULL,
    acked_at            timestamptz NULL,
    acked_by            text        NULL,
    escalated_at        timestamptz NULL,
    resolved_at         timestamptz NULL,
    resolve_notified_at timestamptz NULL,
    CONSTRAINT monitor_alerts_acked_by CHECK ((acked_at IS NULL) = (acked_by IS NULL))
);

CREATE UNIQUE INDEX monitor_alerts_open_fingerprint_idx ON monitor_alerts (fingerprint) WHERE resolved_at IS NULL;
-- Alerts with work left: still open, or resolved after being announced and the "resolved" message not sent yet.
CREATE INDEX monitor_alerts_active_idx ON monitor_alerts (id)
    WHERE resolved_at IS NULL OR (notified_at IS NOT NULL AND resolve_notified_at IS NULL);

CREATE TABLE monitor_state (
    key        text        PRIMARY KEY,
    value      text        NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The monitor's windowed sums read earn entries and events by time every few minutes.
CREATE INDEX point_entries_earn_created_idx ON point_entries (created_at) WHERE type = 'earn';
CREATE INDEX inbound_events_received_idx ON inbound_events (received_at);

-- +goose Down
DROP INDEX inbound_events_received_idx;
DROP INDEX point_entries_earn_created_idx;
DROP TABLE monitor_state;
DROP TABLE monitor_alerts;
