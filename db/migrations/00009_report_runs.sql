-- Monthly points-outstanding report runs (intent 0008, Spec D.9, Business §7.4). One row per Lao
-- month; a run is never overwritten (finance signs off the stored CSV and its sha256).

-- +goose Up
CREATE TABLE report_runs (
    month      date        PRIMARY KEY CHECK (extract(day FROM month) = 1),
    csv        bytea       NOT NULL,
    sha256     bytea       NOT NULL CHECK (octet_length(sha256) = 32),
    rows       integer     NOT NULL CHECK (rows > 0),
    closing    bigint      NOT NULL,
    difference bigint      NOT NULL,
    alert      boolean     NOT NULL,
    created_at timestamptz NOT NULL,
    created_by text        NOT NULL CHECK (created_by <> '')
);

-- +goose StatementBegin
CREATE FUNCTION report_runs_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'report_runs is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER report_runs_no_update_delete
    BEFORE UPDATE OR DELETE ON report_runs
    FOR EACH ROW EXECUTE FUNCTION report_runs_append_only();

-- +goose Down
DROP TABLE report_runs;
DROP FUNCTION report_runs_append_only();
