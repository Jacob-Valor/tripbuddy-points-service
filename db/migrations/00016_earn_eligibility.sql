-- Intent 0018 (owner rule 2026-11-27): only users and creators earn Buddy Points. The latest earn
-- eligibility per user from identity's user.earning_changed: can_earn is false for staff accounts
-- and for active members of a vendor or sponsor. version only goes up per user (identity's
-- accounts.status_version, shared with user.banned); an event applies only when its version is
-- higher than the stored one. No row = can earn. The post earn rule reads it; the 1a voucher spend
-- must read it too.

-- +goose Up
CREATE TABLE earn_eligibility (
    user_id    text        PRIMARY KEY,
    can_earn   boolean     NOT NULL,
    reason     text        NOT NULL CHECK (reason IN ('vendor_member', 'sponsor_member', 'staff_account', 'none')),
    version    bigint      NOT NULL CHECK (version > 0),
    event_id   text        NOT NULL,
    updated_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE earn_eligibility;
