-- Intent 0022. Two more ways a pending adjustment request closes, neither touching the ledger:
-- expired (still pending 72 h after requested_at, Spec Appendix A; decided_by 'system', decided_at
-- the instant it expired) and withdrawn (its requester closed it, T23 option (a)). A requester may
-- close their own request only as withdrawn; approving it stays a second person's job.

-- +goose Up
ALTER TABLE adjustment_requests
    DROP CONSTRAINT adjustment_requests_status_check,
    ADD CONSTRAINT adjustment_requests_status_check
        CHECK (status IN ('pending', 'approved', 'rejected', 'expired', 'withdrawn')),
    DROP CONSTRAINT adjustment_second_person,
    ADD CONSTRAINT adjustment_second_person
        CHECK (NOT needs_approval OR decided_by IS NULL OR decided_by <> requested_by OR status = 'withdrawn'),
    ADD CONSTRAINT adjustment_withdrawn_by_requester
        CHECK (status <> 'withdrawn' OR decided_by = requested_by),
    ADD CONSTRAINT adjustment_expired_by_system
        CHECK (status <> 'expired' OR decided_by = 'system');

-- +goose Down
-- Down refuses while expired or withdrawn rows exist: the old CHECKs cannot hold them.
ALTER TABLE adjustment_requests
    DROP CONSTRAINT adjustment_expired_by_system,
    DROP CONSTRAINT adjustment_withdrawn_by_requester,
    DROP CONSTRAINT adjustment_second_person,
    ADD CONSTRAINT adjustment_second_person
        CHECK (NOT needs_approval OR decided_by IS NULL OR decided_by <> requested_by),
    DROP CONSTRAINT adjustment_requests_status_check,
    ADD CONSTRAINT adjustment_requests_status_check
        CHECK (status IN ('pending', 'approved', 'rejected'));
