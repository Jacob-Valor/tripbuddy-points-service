-- The review queue view gains written_at (intent 0050; Spec §4.4): a spot-check item is due [5] days
-- after the review was written, so the monitor's review_spotcheck_late needs the writing time, not
-- only when the item was queued. Columns are only added at the end, so the monitor's grant stays.

-- +goose Up
CREATE OR REPLACE VIEW v_review_queue AS
SELECT review_id,
       CASE WHEN status = 'flagged' THEN 'flagged' ELSE 'spot_check' END::text AS kind,
       queued_at,
       written_at
FROM reviews
WHERE status = 'flagged' OR (status = 'approved' AND spot_check AND spot_checked_at IS NULL);

-- +goose Down
-- A view cannot drop a column in place; db/roles.sql grants SELECT to points_app again.
DROP VIEW v_review_queue;
CREATE VIEW v_review_queue AS
SELECT review_id,
       CASE WHEN status = 'flagged' THEN 'flagged' ELSE 'spot_check' END::text AS kind,
       queued_at
FROM reviews
WHERE status = 'flagged' OR (status = 'approved' AND spot_check AND spot_checked_at IS NULL);
