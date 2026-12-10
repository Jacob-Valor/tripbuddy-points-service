-- A correction clears a creator cash row from the reconcile check (intent 0045, follow-up of #95).
-- The bad row stays (append-only); its correction is an approved, two-person creator cash request
-- that names it in corrects_entry_id and wrote its own creator_earnings row. A pending, rejected,
-- withdrawn or expired correction clears nothing. 00032 is never edited.

-- +goose Up
ALTER TABLE adjustment_requests
    ADD COLUMN corrects_entry_id bigint NULL REFERENCES creator_earnings (id),
    ADD CONSTRAINT adjustment_corrects_entry CHECK (
        corrects_entry_id IS NULL OR (target = 'creator_cash' AND creator_kind IN ('adjustment', 'fraud_deduction')));

-- One approved correction per row; it also serves the view's lookup.
CREATE UNIQUE INDEX adjustment_requests_corrects_entry_idx ON adjustment_requests (corrects_entry_id) WHERE status = 'approved';

CREATE OR REPLACE VIEW v_creator_cash_unapproved AS
SELECT e.id AS entry_id, e.user_id, e.kind, e.amount_lak, e.approval_id, e.created_at
FROM creator_earnings e
WHERE e.kind IN ('adjustment', 'fraud_deduction', 'hold_release')
  AND NOT EXISTS (
    SELECT 1 FROM adjustment_requests r
    WHERE r.target = 'creator_cash' AND r.status = 'approved'
      AND r.creator_entry_id = e.id AND r.id::text = e.approval_id
      AND r.user_id = e.user_id AND r.creator_kind = e.kind
      AND CASE WHEN e.kind = 'hold_release' THEN e.amount_lak BETWEEN 1 AND r.amount ELSE e.amount_lak = r.amount END
      AND r.decided_by <> r.requested_by
  )
  AND NOT EXISTS (
    SELECT 1 FROM adjustment_requests c
    WHERE c.corrects_entry_id = e.id AND c.status = 'approved'
      AND c.user_id = e.user_id AND c.decided_by <> c.requested_by
  );

-- +goose Down
CREATE OR REPLACE VIEW v_creator_cash_unapproved AS
SELECT e.id AS entry_id, e.user_id, e.kind, e.amount_lak, e.approval_id, e.created_at
FROM creator_earnings e
WHERE e.kind IN ('adjustment', 'fraud_deduction', 'hold_release')
  AND NOT EXISTS (
    SELECT 1 FROM adjustment_requests r
    WHERE r.target = 'creator_cash' AND r.status = 'approved'
      AND r.creator_entry_id = e.id AND r.id::text = e.approval_id
      AND r.user_id = e.user_id AND r.creator_kind = e.kind
      AND CASE WHEN e.kind = 'hold_release' THEN e.amount_lak BETWEEN 1 AND r.amount ELSE e.amount_lak = r.amount END
      AND r.decided_by <> r.requested_by
  );
DROP INDEX adjustment_requests_corrects_entry_idx;
ALTER TABLE adjustment_requests
    DROP CONSTRAINT adjustment_corrects_entry,
    DROP COLUMN corrects_entry_id;
