-- Funder accounts, ledger option C step 2 (intent 0028), written in shadow next to the wallet.
-- A user's points sit in one account per funder and Lao day; their sum must equal wallets.balance
-- (cmd/reconcile). Nothing reads them for money yet: the wallet and point_entries stay the truth.
-- Kill switch ledger.funder_shadow starts off; while it is off nothing is written here.

-- +goose Up
-- Non-user accounts (design §2). Only the end accounts exist in step 2; budgets, reserve and
-- sponsor accounts arrive with step 3.
CREATE TABLE point_accounts (
    id   text PRIMARY KEY CHECK (id ~ '^(budget:[a-z][a-z0-9_]{0,63}|sponsor:[A-Za-z0-9_-]{1,64}|end:(redeemed|expired|taken_back|converted))$'),
    kind text NOT NULL CHECK (kind IN ('budget', 'sponsor', 'end')),
    unit text NOT NULL CHECK (unit IN ('points', 'lak')),
    CONSTRAINT point_accounts_kind CHECK (split_part(id, ':', 1) = kind)
);

INSERT INTO point_accounts (id, kind, unit) VALUES
    ('end:redeemed', 'end', 'points'),
    ('end:expired', 'end', 'points'),
    ('end:taken_back', 'end', 'points'),
    ('end:converted', 'end', 'points');

-- Key user:{user_id}:{funder}; one row per Lao day so the oldest-day spend rule and the 7-day lock
-- (spendable_after) are exact. funder uses the funded_by vocabulary of an earn.
CREATE TABLE funder_accounts (
    user_id         text        NOT NULL CHECK (user_id <> ''),
    funder          text        NOT NULL CHECK (funder ~ '^(tripbuddy|sponsor:[A-Za-z0-9_-]{1,64})$'),
    lao_day         date        NOT NULL,
    balance         integer     NOT NULL CHECK (balance >= 0),
    spendable_after timestamptz NULL,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, funder, lao_day)
);

-- A shadow debit the funder accounts could not cover as A did: short = points missing (shadow
-- behind A, a money finding for cmd/reconcile); locked = A spent points the shadow still holds
-- locked (lock granularity, logged only). Append-only by grants.
CREATE TABLE funder_shadow_gaps (
    entry_id   bigint      PRIMARY KEY REFERENCES point_entries (id),
    user_id    text        NOT NULL CHECK (user_id <> ''),
    reason     text        NOT NULL CHECK (reason IN ('short', 'locked')),
    missing    integer     NOT NULL CHECK (missing > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE kill_switches DROP CONSTRAINT kill_switches_key_check;
ALTER TABLE kill_switches ADD CONSTRAINT kill_switches_key_check CHECK (key ~ '^(earn\.rule\.[a-z][a-z0-9_]{0,63}|earn\.category\.(daily|create|visit|play)|redeem\.all|redeem\.vendor\.[A-Za-z0-9_-]{1,64}|payout\.all|game\.wheel|game\.sponsor\.[A-Za-z0-9_-]{1,64}|ledger\.funder_shadow)$');

-- A key with no row is on; this switch must start off, so it gets a row and its audit line.
INSERT INTO kill_switches (key, off, reason, changed_by)
VALUES ('ledger.funder_shadow', true, 'Funder accounts shadow starts off (intent 0028)', 'migration');
INSERT INTO kill_switch_changes (key, off, reason, actor_id)
VALUES ('ledger.funder_shadow', true, 'Funder accounts shadow starts off (intent 0028)', 'migration');

-- +goose Down
ALTER TABLE kill_switch_changes DISABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switch_changes WHERE key = 'ledger.funder_shadow';
ALTER TABLE kill_switch_changes ENABLE TRIGGER kill_switch_changes_no_update_delete;
DELETE FROM kill_switches WHERE key = 'ledger.funder_shadow';
ALTER TABLE kill_switches DROP CONSTRAINT kill_switches_key_check;
ALTER TABLE kill_switches ADD CONSTRAINT kill_switches_key_check CHECK (key ~ '^(earn\.rule\.[a-z][a-z0-9_]{0,63}|earn\.category\.(daily|create|visit|play)|redeem\.all|redeem\.vendor\.[A-Za-z0-9_-]{1,64}|payout\.all|game\.wheel|game\.sponsor\.[A-Za-z0-9_-]{1,64})$');
DROP TABLE funder_shadow_gaps;
DROP TABLE funder_accounts;
DROP TABLE point_accounts;
