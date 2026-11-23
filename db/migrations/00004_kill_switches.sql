-- Kill switches (intent 0002, spec req. 1-4). A key with no row is on. Only the earn keys have an
-- effect today; the others are stored for the features that will read them.
-- kill_switch_changes is the append-only audit of every change.

-- +goose Up
CREATE TABLE kill_switches (
    key        text        PRIMARY KEY CHECK (key ~ '^(earn\.rule\.[a-z][a-z0-9_]{0,63}|earn\.category\.(daily|create|visit|play)|redeem\.all|redeem\.vendor\.[A-Za-z0-9_-]{1,64}|payout\.all|game\.wheel|game\.sponsor\.[A-Za-z0-9_-]{1,64})$'),
    off        boolean     NOT NULL,
    reason     text        NOT NULL CHECK (char_length(btrim(reason)) >= 5),
    changed_by text        NOT NULL CHECK (changed_by <> ''),
    changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE kill_switch_changes (
    id         bigserial   PRIMARY KEY,
    key        text        NOT NULL REFERENCES kill_switches (key),
    off        boolean     NOT NULL,
    reason     text        NOT NULL,
    actor_id   text        NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX kill_switch_changes_key_idx ON kill_switch_changes (key, changed_at);

-- +goose StatementBegin
CREATE FUNCTION kill_switch_changes_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'kill_switch_changes is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER kill_switch_changes_no_update_delete
    BEFORE UPDATE OR DELETE ON kill_switch_changes
    FOR EACH ROW EXECUTE FUNCTION kill_switch_changes_append_only();

CREATE TRIGGER kill_switch_changes_no_truncate
    BEFORE TRUNCATE ON kill_switch_changes
    FOR EACH STATEMENT EXECUTE FUNCTION kill_switch_changes_append_only();

-- +goose Down
DROP TABLE kill_switch_changes;
DROP TABLE kill_switches;
DROP FUNCTION kill_switch_changes_append_only();
