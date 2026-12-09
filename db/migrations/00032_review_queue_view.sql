-- The review queue as the monitor reads it (intent 0039; Spec §6 P2 "oldest review item > [36 h]").
-- The monitor reads only views; this one names the pending items and when each entered the queue.

-- +goose Up
CREATE VIEW v_review_queue AS
SELECT review_id,
       CASE WHEN status = 'flagged' THEN 'flagged' ELSE 'spot_check' END::text AS kind,
       queued_at
FROM reviews
WHERE status = 'flagged' OR (status = 'approved' AND spot_check AND spot_checked_at IS NULL);

-- +goose Down
DROP VIEW v_review_queue;
