-- Creator payout (intent 0043): monthly and extra batches of creator cash with a second approver,
-- their lines, the export files and the payout holds. Batches, lines and holds change only by the
-- moves their guard triggers allow (intent/0043-creator-payout/plan.md "Data shapes"); exports are
-- append-only. A paid line points at its `payout` row in creator_earnings.

-- +goose Up
CREATE TABLE creator_payout_batches (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    kind               text        NOT NULL CHECK (kind IN ('monthly', 'extra')),
    period_month       date        NOT NULL CHECK (extract(day FROM period_month) = 1),
    status             text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'withdrawn', 'expired', 'closed')),
    line_count         integer     NOT NULL CHECK (line_count > 0),
    total_lak          bigint      NOT NULL CHECK (total_lak > 0),
    approved_total_lak bigint      NULL,
    requested_by       text        NOT NULL CHECK (requested_by <> ''),
    requested_at       timestamptz NOT NULL,
    decided_by         text        NULL,
    decided_at         timestamptz NULL,
    decision_reason    text        NULL CHECK (char_length(btrim(decision_reason)) >= 5),
    closed_at          timestamptz NULL,
    CONSTRAINT creator_payout_batches_second_person CHECK (status NOT IN ('approved', 'rejected', 'closed') OR decided_by <> requested_by),
    CONSTRAINT creator_payout_batches_withdrawn_by_requester CHECK (status <> 'withdrawn' OR decided_by = requested_by),
    CONSTRAINT creator_payout_batches_expired_by_system CHECK (status <> 'expired' OR decided_by = 'system'),
    CONSTRAINT creator_payout_batches_decided CHECK ((status = 'pending') = (decided_by IS NULL AND decided_at IS NULL)),
    CONSTRAINT creator_payout_batches_reason CHECK (status NOT IN ('rejected', 'withdrawn', 'expired') OR decision_reason IS NOT NULL),
    CONSTRAINT creator_payout_batches_approved_total CHECK (
        (status IN ('approved', 'closed')) = (approved_total_lak IS NOT NULL)
        AND (approved_total_lak IS NULL OR approved_total_lak = total_lak)
    ),
    CONSTRAINT creator_payout_batches_closed CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);

-- One live monthly batch per month; a rejected, withdrawn or expired one frees the month.
CREATE UNIQUE INDEX creator_payout_batches_one_monthly ON creator_payout_batches (period_month)
    WHERE kind = 'monthly' AND status IN ('pending', 'approved', 'closed');
CREATE INDEX creator_payout_batches_pending ON creator_payout_batches (requested_at) WHERE status = 'pending';
CREATE INDEX creator_payout_batches_month ON creator_payout_batches (period_month, requested_at DESC);

CREATE TABLE creator_payout_holds (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        text        NOT NULL CHECK (user_id <> ''),
    kind           text        NOT NULL CHECK (kind IN ('ban_cheating', 'ban_timed', 'ban_unknown', 'fraud_review')),
    reason         text        NULL CHECK (char_length(btrim(reason)) >= 5),
    event_id       text        NULL CHECK (event_id <> ''),
    placed_by      text        NOT NULL CHECK (placed_by <> ''),
    placed_at      timestamptz NOT NULL,
    ends_at        timestamptz NULL,
    review_due_at  timestamptz NULL,
    released_by    text        NULL,
    released_at    timestamptz NULL,
    release_reason text        NULL CHECK (char_length(btrim(release_reason)) >= 5),
    outcome        text        NULL CHECK (outcome IN ('released', 'cancelled')),
    request_id     uuid        NULL REFERENCES adjustment_requests (id),
    CONSTRAINT creator_payout_holds_ban_event CHECK ((kind <> 'fraud_review') = (event_id IS NOT NULL)),
    CONSTRAINT creator_payout_holds_fraud_reason CHECK (kind <> 'fraud_review' OR reason IS NOT NULL),
    CONSTRAINT creator_payout_holds_timed_end CHECK ((kind = 'ban_timed') = (ends_at IS NOT NULL)),
    CONSTRAINT creator_payout_holds_review_due CHECK ((kind IN ('ban_cheating', 'ban_unknown')) = (review_due_at IS NOT NULL)),
    CONSTRAINT creator_payout_holds_released CHECK (
        (outcome IS NULL) = (released_by IS NULL AND released_at IS NULL AND release_reason IS NULL)
    ),
    CONSTRAINT creator_payout_holds_cancelled CHECK ((outcome IS NOT DISTINCT FROM 'cancelled') = (request_id IS NOT NULL))
);

CREATE UNIQUE INDEX creator_payout_holds_one_open_ban ON creator_payout_holds (user_id)
    WHERE outcome IS NULL AND kind <> 'fraud_review';
CREATE INDEX creator_payout_holds_open ON creator_payout_holds (user_id) WHERE outcome IS NULL;
CREATE INDEX creator_payout_holds_released ON creator_payout_holds (user_id, released_at DESC) WHERE outcome = 'released';

CREATE TABLE creator_payout_exports (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    batch_id       uuid        NOT NULL REFERENCES creator_payout_batches (id),
    format         text        NOT NULL CHECK (format IN ('csv')),
    row_count      integer     NOT NULL CHECK (row_count >= 0),
    file_gross_lak bigint      NOT NULL CHECK (file_gross_lak >= 0),
    file_net_lak   bigint      NOT NULL CHECK (file_net_lak >= 0),
    file_sha256    text        NOT NULL CHECK (file_sha256 ~ '^[0-9a-f]{64}$'),
    matched        boolean     NOT NULL,
    exported_by    text        NOT NULL CHECK (exported_by <> ''),
    exported_at    timestamptz NOT NULL
);

CREATE INDEX creator_payout_exports_batch ON creator_payout_exports (batch_id, exported_at);

CREATE TABLE creator_payout_lines (
    batch_id         uuid        NOT NULL REFERENCES creator_payout_batches (id),
    user_id          text        NOT NULL CHECK (user_id <> ''),
    gross_lak        bigint      NOT NULL CHECK (gross_lak > 0),
    withholding_lak  bigint      NOT NULL CHECK (withholding_lak >= 0),
    net_lak          bigint      NOT NULL CHECK (net_lak > 0 AND net_lak = gross_lak - withholding_lak),
    bank             text        NOT NULL CHECK (bank <> ''),
    account_last4    text        NOT NULL CHECK (account_last4 ~ '^[0-9]{4}$'),
    paid_anyway      boolean     NOT NULL,
    deletion         boolean     NOT NULL,
    late             boolean     NOT NULL,
    released_hold_id uuid        NULL REFERENCES creator_payout_holds (id),
    status           text        NOT NULL CHECK (status IN ('open', 'paid', 'failed', 'cancelled')),
    cancel_cause     text        NULL CHECK (cancel_cause IN ('batch_not_approved', 'hold', 'bank_changed', 'superseded')),
    export_id        uuid        NULL REFERENCES creator_payout_exports (id),
    payout_entry_id  bigint      NULL UNIQUE REFERENCES creator_earnings (id),
    bank_reference   text        NULL CHECK (char_length(bank_reference) BETWEEN 1 AND 128),
    failed_reason    text        NULL CHECK (char_length(btrim(failed_reason)) >= 5),
    confirm_reason   text        NULL CHECK (char_length(btrim(confirm_reason)) >= 5),
    recorded_by      text        NULL,
    recorded_at      timestamptz NULL,
    PRIMARY KEY (batch_id, user_id),
    CONSTRAINT creator_payout_lines_cancelled CHECK ((status = 'cancelled') = (cancel_cause IS NOT NULL)),
    CONSTRAINT creator_payout_lines_paid CHECK (
        (status = 'paid') = (payout_entry_id IS NOT NULL) AND (status = 'paid') = (bank_reference IS NOT NULL)
    ),
    -- Money leaves only from a file the export check has seen.
    CONSTRAINT creator_payout_lines_paid_exported CHECK (status <> 'paid' OR export_id IS NOT NULL),
    CONSTRAINT creator_payout_lines_failed CHECK (
        (status <> 'failed' OR failed_reason IS NOT NULL) AND (failed_reason IS NULL OR status IN ('failed', 'paid'))
    ),
    CONSTRAINT creator_payout_lines_confirmed CHECK (confirm_reason IS NULL OR status = 'paid'),
    CONSTRAINT creator_payout_lines_recorded CHECK ((status IN ('paid', 'failed')) = (recorded_by IS NOT NULL AND recorded_at IS NOT NULL))
);

-- A creator is on at most one open line across all batches.
CREATE UNIQUE INDEX creator_payout_lines_one_open ON creator_payout_lines (user_id) WHERE status = 'open';
CREATE INDEX creator_payout_lines_user ON creator_payout_lines (user_id);

-- +goose StatementBegin
CREATE FUNCTION creator_payout_batches_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE'
        AND (NEW.id, NEW.kind, NEW.period_month, NEW.line_count, NEW.total_lak, NEW.requested_by, NEW.requested_at)
            IS NOT DISTINCT FROM
            (OLD.id, OLD.kind, OLD.period_month, OLD.line_count, OLD.total_lak, OLD.requested_by, OLD.requested_at)
        AND ((OLD.status = 'pending' AND NEW.status IN ('approved', 'rejected', 'withdrawn', 'expired'))
            OR (OLD.status = 'approved' AND NEW.status = 'closed'
                AND (NEW.decided_by, NEW.decided_at, NEW.decision_reason, NEW.approved_total_lak)
                    IS NOT DISTINCT FROM (OLD.decided_by, OLD.decided_at, OLD.decision_reason, OLD.approved_total_lak)))
    THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'creator_payout_batches: only pending → a decision and approved → closed are allowed (%)', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION creator_payout_lines_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE'
        AND (NEW.batch_id, NEW.user_id, NEW.gross_lak, NEW.withholding_lak, NEW.net_lak, NEW.bank, NEW.account_last4,
             NEW.paid_anyway, NEW.deletion, NEW.late, NEW.released_hold_id)
            IS NOT DISTINCT FROM
            (OLD.batch_id, OLD.user_id, OLD.gross_lak, OLD.withholding_lak, OLD.net_lak, OLD.bank, OLD.account_last4,
             OLD.paid_anyway, OLD.deletion, OLD.late, OLD.released_hold_id)
        AND (CASE
            -- The first export fixes the file's lines.
            WHEN OLD.status = 'open' AND NEW.status = 'open' THEN OLD.export_id IS NULL AND NEW.export_id IS NOT NULL
            WHEN OLD.status = 'open' THEN NEW.export_id IS NOT DISTINCT FROM OLD.export_id
            WHEN OLD.status = 'failed' THEN NEW.status = 'paid' AND NEW.export_id IS NOT DISTINCT FROM OLD.export_id
            WHEN OLD.status = 'cancelled' THEN NEW.status = 'paid' AND OLD.cancel_cause IN ('hold', 'bank_changed')
                AND OLD.export_id IS NOT NULL AND NEW.export_id = OLD.export_id
            ELSE false
        END)
    THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'creator_payout_lines: % is not an allowed line move', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION creator_payout_holds_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.outcome IS NULL
        AND (NEW.id, NEW.user_id, NEW.reason, NEW.placed_by, NEW.placed_at)
            IS NOT DISTINCT FROM (OLD.id, OLD.user_id, OLD.reason, OLD.placed_by, OLD.placed_at)
        AND (
            -- one release
            (NEW.outcome IS NOT NULL
                AND (NEW.kind, NEW.event_id, NEW.ends_at, NEW.review_due_at)
                    IS NOT DISTINCT FROM (OLD.kind, OLD.event_id, OLD.ends_at, OLD.review_due_at))
            -- a newer ban on an open ban hold
            OR (NEW.outcome IS NULL AND OLD.kind <> 'fraud_review' AND NEW.kind <> 'fraud_review')
        )
    THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'creator_payout_holds: % is not an allowed hold change', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER creator_payout_batches_guard_row BEFORE UPDATE OR DELETE ON creator_payout_batches
    FOR EACH ROW EXECUTE FUNCTION creator_payout_batches_guard();
CREATE TRIGGER creator_payout_batches_no_truncate BEFORE TRUNCATE ON creator_payout_batches
    FOR EACH STATEMENT EXECUTE FUNCTION creator_payout_batches_guard();
CREATE TRIGGER creator_payout_lines_guard_row BEFORE UPDATE OR DELETE ON creator_payout_lines
    FOR EACH ROW EXECUTE FUNCTION creator_payout_lines_guard();
CREATE TRIGGER creator_payout_lines_no_truncate BEFORE TRUNCATE ON creator_payout_lines
    FOR EACH STATEMENT EXECUTE FUNCTION creator_payout_lines_guard();
CREATE TRIGGER creator_payout_holds_guard_row BEFORE UPDATE OR DELETE ON creator_payout_holds
    FOR EACH ROW EXECUTE FUNCTION creator_payout_holds_guard();
CREATE TRIGGER creator_payout_holds_no_truncate BEFORE TRUNCATE ON creator_payout_holds
    FOR EACH STATEMENT EXECUTE FUNCTION creator_payout_holds_guard();
CREATE TRIGGER creator_payout_exports_no_update_delete BEFORE UPDATE OR DELETE ON creator_payout_exports
    FOR EACH ROW EXECUTE FUNCTION money_append_only();
CREATE TRIGGER creator_payout_exports_no_truncate BEFORE TRUNCATE ON creator_payout_exports
    FOR EACH STATEMENT EXECUTE FUNCTION money_append_only();

-- A user already banned when this ships is held like a cheating ban until a person decides (spec
-- req. 13); the ban's own event row is the record.
INSERT INTO creator_payout_holds (user_id, kind, event_id, placed_by, placed_at, review_due_at)
SELECT s.user_id, 'ban_unknown', s.event_id, 'system', s.updated_at, s.updated_at + interval '90 days'
FROM user_status s
WHERE s.banned AND EXISTS (SELECT FROM creator_earnings e WHERE e.user_id = s.user_id);

-- One row per batch and problem (spec req. 19); cmd/monitor pages payout_total_mismatch (P1) on it.
-- batch_id is text: a payout row's payout_batch_id need not name a batch.
CREATE VIEW v_payout_batch_mismatch AS
WITH line_totals AS (
    SELECT batch_id, sum(gross_lak)::bigint AS lines_total_lak FROM creator_payout_lines GROUP BY batch_id
), recorded AS (
    SELECT payout_batch_id, (-sum(amount_lak))::bigint AS recorded_total_lak
    FROM creator_earnings WHERE kind = 'payout' GROUP BY payout_batch_id
), batches AS (
    SELECT b.id::text AS batch_id, b.id, b.status, b.period_month, b.approved_total_lak,
           coalesce(l.lines_total_lak, 0) AS lines_total_lak, coalesce(r.recorded_total_lak, 0) AS recorded_total_lak
    FROM creator_payout_batches b
    LEFT JOIN line_totals l ON l.batch_id = b.id
    LEFT JOIN recorded r ON r.payout_batch_id = b.id::text
)
SELECT batch_id, period_month, approved_total_lak, lines_total_lak, recorded_total_lak, 'export_total' AS problem
FROM batches b WHERE EXISTS (SELECT FROM creator_payout_exports x WHERE x.batch_id = b.id AND NOT x.matched)
UNION ALL
SELECT batch_id, period_month, approved_total_lak, lines_total_lak, recorded_total_lak, 'lines_total'
FROM batches WHERE status IN ('approved', 'closed') AND lines_total_lak <> approved_total_lak
UNION ALL
SELECT batch_id, period_month, approved_total_lak, lines_total_lak, recorded_total_lak, 'recorded_total'
FROM batches WHERE status IN ('approved', 'closed') AND recorded_total_lak > approved_total_lak
UNION ALL
SELECT batch_id, period_month, approved_total_lak, lines_total_lak, recorded_total_lak, 'payout_amount'
FROM batches b WHERE EXISTS (
    SELECT FROM creator_earnings e
    LEFT JOIN creator_payout_lines l ON l.payout_entry_id = e.id
    WHERE e.kind = 'payout' AND e.payout_batch_id = b.batch_id
      AND (l.batch_id IS DISTINCT FROM b.id OR l.user_id IS DISTINCT FROM e.user_id
           OR l.status IS DISTINCT FROM 'paid' OR e.amount_lak <> -l.gross_lak)
)
UNION ALL
SELECT e.payout_batch_id, NULL::date, NULL::bigint, NULL::bigint, (-sum(e.amount_lak))::bigint, 'payout_without_batch'
FROM creator_earnings e
WHERE e.kind = 'payout' AND NOT EXISTS (
    SELECT FROM creator_payout_batches b WHERE b.id::text = e.payout_batch_id AND b.status IN ('approved', 'closed')
)
GROUP BY e.payout_batch_id;

-- +goose Down
DROP VIEW v_payout_batch_mismatch;
DROP TABLE creator_payout_lines, creator_payout_exports, creator_payout_holds, creator_payout_batches;
DROP FUNCTION creator_payout_batches_guard();
DROP FUNCTION creator_payout_lines_guard();
DROP FUNCTION creator_payout_holds_guard();
