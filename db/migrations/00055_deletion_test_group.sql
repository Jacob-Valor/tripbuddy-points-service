-- Intents 0053 and 0054.
-- account_deletions (Spec §3.2): the latest deletion state per user from user.deletion_requested /
-- user.deletion_cancelled under the per-user version guard (T37). While pending the user earns
-- nothing; cmd/deletion empties the balance once requested_at + [30] days has passed.
-- test_group_changes / test_group_members (RM §8.1): the no-points test group. Each change starts or
-- ends a run (append-only; the latest row is the state; no row = no test). A user is assigned once,
-- on first sight during a run, and the row never changes.

-- +goose Up
ALTER TABLE campaign_decisions DROP CONSTRAINT campaign_decisions_outcome_check;
ALTER TABLE campaign_decisions ADD CONSTRAINT campaign_decisions_outcome_check
    CHECK (outcome IN ('paused', 'user_banned', 'not_eligible', 'deletion_pending', 'under_age', 'age_unknown', 'test_group', 'campaign_ended', 'outside_window', 'daily_quota_reached', 'sponsor_empty', 'awarded'));

CREATE TABLE account_deletions (
    user_id      text        PRIMARY KEY,
    pending      boolean     NOT NULL,
    requested_at timestamptz NULL,
    version      bigint      NOT NULL CHECK (version > 0),
    event_id     text        NOT NULL,
    updated_at   timestamptz NOT NULL,
    CONSTRAINT account_deletions_requested CHECK (pending = (requested_at IS NOT NULL))
);

-- cmd/deletion: pending requests by request time.
CREATE INDEX account_deletions_due_idx ON account_deletions (requested_at) WHERE pending;

CREATE TABLE test_group_changes (
    id         bigserial   PRIMARY KEY,
    running    boolean     NOT NULL,
    split      text        NULL CHECK (split IN ('standard', 'small')),
    reason     text        NOT NULL CHECK (char_length(btrim(reason)) >= 5),
    changed_by text        NOT NULL CHECK (changed_by <> ''),
    changed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT test_group_changes_split CHECK (running = (split IS NOT NULL))
);

CREATE TABLE test_group_members (
    user_id     text        PRIMARY KEY,
    run_id      bigint      NOT NULL REFERENCES test_group_changes (id),
    in_test     boolean     NOT NULL,
    bucket      integer     NOT NULL CHECK (bucket BETWEEN 0 AND 9999),
    split_bp    integer     NOT NULL CHECK (split_bp BETWEEN 0 AND 10000),
    assigned_at timestamptz NOT NULL,
    CONSTRAINT test_group_members_split CHECK (in_test = (bucket < split_bp))
);

CREATE INDEX test_group_members_run_idx ON test_group_members (run_id, in_test);

-- +goose StatementBegin
CREATE FUNCTION test_group_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only: % is not allowed', TG_TABLE_NAME, TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER test_group_changes_no_update_delete
    BEFORE UPDATE OR DELETE ON test_group_changes
    FOR EACH ROW EXECUTE FUNCTION test_group_append_only();
CREATE TRIGGER test_group_members_no_update_delete
    BEFORE UPDATE OR DELETE ON test_group_members
    FOR EACH ROW EXECUTE FUNCTION test_group_append_only();

-- +goose Down
DROP TABLE test_group_members;
DROP TABLE test_group_changes;
DROP FUNCTION test_group_append_only();
DROP TABLE account_deletions;
ALTER TABLE campaign_decisions DROP CONSTRAINT campaign_decisions_outcome_check;
ALTER TABLE campaign_decisions ADD CONSTRAINT campaign_decisions_outcome_check
    CHECK (outcome IN ('paused', 'user_banned', 'not_eligible', 'under_age', 'age_unknown', 'campaign_ended', 'outside_window', 'daily_quota_reached', 'sponsor_empty', 'awarded'));
