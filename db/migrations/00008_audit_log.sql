-- Audit log of staff actions (intent 0006): who did what, why, before and after. Append-only for
-- every role, like point_entries. Written in the same transaction as the change it records.

-- +goose Up
CREATE TABLE audit_log (
    id           bigserial   PRIMARY KEY,
    actor        text        NOT NULL CHECK (actor <> ''),
    action       text        NOT NULL CHECK (action ~ '^[a-z_]+\.[a-z_]+$'),
    subject_type text        NOT NULL,
    subject_id   text        NOT NULL,
    reason       text        NOT NULL CHECK (char_length(btrim(reason)) >= 5),
    before       jsonb       NULL,
    after        jsonb       NULL,
    created_at   timestamptz NOT NULL
);

CREATE INDEX audit_log_subject_idx ON audit_log (subject_type, subject_id, created_at);
CREATE INDEX audit_log_actor_idx ON audit_log (actor, created_at);

-- +goose StatementBegin
CREATE FUNCTION audit_log_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_log is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER audit_log_no_update_delete
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_log_append_only();

CREATE TRIGGER audit_log_no_truncate
    BEFORE TRUNCATE ON audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION audit_log_append_only();

-- +goose Down
DROP TABLE audit_log;
DROP FUNCTION audit_log_append_only();
