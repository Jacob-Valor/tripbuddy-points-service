-- Admin-entry read model for the monitor (intent 0023, Spec §6): rules unapproved_admin_change and
-- admin_adjust_day_high. Like 00006, the view runs with the owner's rights: points_app gets SELECT on
-- the view only (db/roles.sql) and never reads adjustment_requests itself.

-- +goose Up
-- One row per admin-initiated ledger entry. Only manual adjustments (type 'admin') exist today;
-- write-offs and manual refunds join this view when they carry their approval request (Spec App. B).
-- request_* is the adjustment request that applied the entry (adjustment_requests.entry_id; the one
-- named by approval_id first). approval_problem is NULL only when that request needed a second
-- person, a different person decided it, and it is the entry's approval_id for the same user and
-- amount. The 00007 CHECKs already tie entry_id to status 'approved'; the same-person test stays
-- here because T23 may relax adjustment_second_person.
CREATE VIEW v_admin_entries AS
SELECT e.id          AS entry_id,
       e.user_id,
       e.amount,
       e.source_type,
       e.approval_id,
       e.created_at,
       r.id          AS request_id,
       r.requested_by,
       r.decided_by,
       r.needs_approval,
       CASE
           WHEN r.id IS NULL THEN 'no_request'
           WHEN NOT r.needs_approval THEN 'approval_not_required'
           WHEN r.decided_by = r.requested_by THEN 'same_person'
           WHEN e.approval_id IS NULL THEN 'no_approval_id'
           WHEN e.approval_id <> r.id::text THEN 'approval_id_mismatch'
           WHEN r.amount <> e.amount OR r.user_id <> e.user_id THEN 'request_mismatch'
       END           AS approval_problem
FROM point_entries e
LEFT JOIN LATERAL (
    SELECT a.id, a.user_id, a.amount, a.requested_by, a.decided_by, a.needs_approval
    FROM adjustment_requests a
    WHERE a.entry_id = e.id
    ORDER BY (a.id::text = e.approval_id) IS TRUE DESC, a.requested_at, a.id
    LIMIT 1
) r ON true
WHERE e.type = 'admin';

-- The monitor reads admin entries by time every interval, and each one's request by entry.
CREATE INDEX point_entries_admin_created_idx ON point_entries (created_at) WHERE type = 'admin';
CREATE INDEX adjustment_requests_entry_idx ON adjustment_requests (entry_id) WHERE entry_id IS NOT NULL;

-- +goose Down
DROP INDEX adjustment_requests_entry_idx;
DROP INDEX point_entries_admin_created_idx;
DROP VIEW v_admin_entries;
