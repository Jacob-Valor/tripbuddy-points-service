-- Intent 0017 (T4 before 1a, T37): the latest ban state per user from user.banned / user.unbanned.
-- version only goes up per user (backend events module); an event applies only when its version is
-- higher than the stored one, so a late user.unbanned cannot undo a newer user.banned. No row = not
-- banned. The post earn rule reads it; the 1a voucher redeem must read it too.

-- +goose Up
CREATE TABLE user_status (
    user_id    text        PRIMARY KEY,
    banned     boolean     NOT NULL,
    version    bigint      NOT NULL CHECK (version > 0),
    event_id   text        NOT NULL,
    updated_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE user_status;
