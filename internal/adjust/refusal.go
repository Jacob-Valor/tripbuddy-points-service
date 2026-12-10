package adjust

import (
	"context"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Manual refusal refunds (intent 0056, Spec §4.3, §6): a vendor refused an issued voucher; support
// (bp.adjust) asks for the refund and a different admin (bp.approve) approves it. Approval marks the
// voucher refused and writes its one refund entry in the same transaction as the request's decision
// and audit row. The lifecycle is the adjustments' one: pending for RequestTTL, then expired by
// SystemActor; rejected by its requester it is withdrawn. Unlike an adjustment, every request needs
// the second person, whatever its size.

const refusalSubject = "voucher_refusal"

// Refusal is one manual refusal refund request.
type Refusal struct {
	ID             string     `json:"id"`
	VoucherID      int64      `json:"voucher_id"`
	UserID         string     `json:"user_id"`
	VendorID       string     `json:"vendor_id"`
	CostPoints     int        `json:"cost_points"`
	Reason         string     `json:"reason"`
	RequestedBy    string     `json:"requested_by"`
	RequestedAt    time.Time  `json:"requested_at"`
	Status         string     `json:"status"`
	DecidedBy      string     `json:"decided_by,omitempty"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	DecisionReason string     `json:"decision_reason,omitempty"`
	// RefundEntryID is the refund entry an approval wrote; nil when it all paid down a write-off.
	RefundEntryID *int64 `json:"refund_entry_id,omitempty"`
}

// ExpiresAt is the instant a refusal still pending stops being decidable.
func (r Refusal) ExpiresAt() time.Time { return r.RequestedAt.Add(RequestTTL) }

type NewRefusal struct {
	VoucherID   int64
	Reason      string
	RequestedBy string
}

type RefusalFilter struct {
	Status    string
	UserID    string
	VoucherID int64
	Limit     int
}

// RefusalTx is one refusal transaction: its rows, the audit row and the ledger's voucher writes.
type RefusalTx interface {
	// InsertRefusal stores a pending request; ok is false when the voucher already has a pending
	// or approved one (nothing stored).
	InsertRefusal(ctx context.Context, r Refusal) (Refusal, bool, error)
	LockRefusal(ctx context.Context, id string) (Refusal, bool, error)
	DecideRefusal(ctx context.Context, r Refusal) (Refusal, error)
	// ExpireRefusals stores every request pending at requested_at <= now - ttl as expired, as
	// Tx.Expire does for adjustments.
	ExpireRefusals(ctx context.Context, now time.Time, ttl time.Duration, reason string) ([]Refusal, error)
	Audit(ctx context.Context, e audit.Entry) error
	// Voucher is ledger.RefusableVoucher: the voucher, refused unless still issued.
	Voucher(ctx context.Context, id int64) (ledger.Voucher, error)
	// Refuse is ledger.Service.RefuseVoucher: voucher refused and refunded once.
	Refuse(ctx context.Context, id int64) (ledger.Voucher, error)
}

// RefusalRepo is the refusal requests' storage port; internal/adjust/pgrepo implements it.
type RefusalRepo interface {
	GetRefusal(ctx context.Context, id string) (Refusal, bool, error)
	ListRefusals(ctx context.Context, f RefusalFilter) ([]Refusal, error)
	InRefusalTx(ctx context.Context, fn func(RefusalTx) error) error
}

type Refusals struct {
	repo RefusalRepo
	now  func() time.Time
}

func NewRefusals(repo RefusalRepo, now func() time.Time) *Refusals {
	if now == nil {
		now = time.Now
	}
	return &Refusals{repo: repo, now: now}
}

var (
	errRefusalNotFound     = apperr.New(apperr.NotFound, "NOT_FOUND", "refund request not found")
	errRefusalDecided      = apperr.New(apperr.Conflict, "ALREADY_DECIDED", "this refund request was already decided")
	errRefusalExpired      = apperr.New(apperr.Conflict, "ADJUSTMENT_EXPIRED", "this refund request expired: nobody decided it within 72 h")
	errRefusalSameApprover = apperr.New(apperr.Forbidden, "SAME_APPROVER", "a second person must approve every voucher refund")
	errRefusalOwnVoucher   = apperr.New(apperr.Forbidden, "SELF_ADJUSTMENT", "nobody may approve a refund of their own voucher")
	errRefusalRequested    = apperr.New(apperr.Conflict, ledger.CodeRefundRequested, "this voucher already has a pending or approved refund request")
)

// Request records a refund request for an issued voucher. Nothing moves until a second person approves.
func (s *Refusals) Request(ctx context.Context, n NewRefusal) (Refusal, error) {
	if err := audit.ValidReason(n.Reason); err != nil {
		return Refusal{}, err
	}
	switch {
	case n.RequestedBy == "":
		return Refusal{}, apperr.Validation("requester is required")
	case n.VoucherID <= 0:
		return Refusal{}, apperr.Validation("voucher_id must be a voucher id")
	}
	now := s.now().UTC()
	var out Refusal
	err := s.repo.InRefusalTx(ctx, func(tx RefusalTx) error {
		v, err := tx.Voucher(ctx, n.VoucherID)
		if err != nil {
			return err
		}
		r, ok, err := tx.InsertRefusal(ctx, Refusal{
			VoucherID: v.ID, UserID: v.UserID, VendorID: v.VendorID, CostPoints: v.CostPoints,
			Reason: strings.TrimSpace(n.Reason), RequestedBy: n.RequestedBy, RequestedAt: now, Status: StatusPending,
		})
		if err != nil {
			return err
		}
		if !ok {
			return errRefusalRequested
		}
		out = r
		return tx.Audit(ctx, refusalEntry(r, n.RequestedBy, "voucher_refund.requested", r.Reason, nil, now))
	})
	return out, err
}

// Approve refuses and refunds the voucher. Approving an approved request returns it unchanged. The
// approver is never its requester, nor the voucher's owner, whose wallet the refund credits
// (approverAppUser: the approver's own app account, claim app_sub; empty when none).
func (s *Refusals) Approve(ctx context.Context, id, approver, approverAppUser string) (Refusal, error) {
	if approver == "" {
		return Refusal{}, errApproverRequired
	}
	now := s.now().UTC()
	return s.decide(ctx, id, now, true, func(tx RefusalTx, r Refusal) (Refusal, error) {
		switch {
		case approver == r.RequestedBy:
			return Refusal{}, errRefusalSameApprover
		case approver == r.UserID || (approverAppUser != "" && approverAppUser == r.UserID):
			return Refusal{}, errRefusalOwnVoucher
		}
		v, err := tx.Refuse(ctx, r.VoucherID)
		if err != nil {
			return Refusal{}, err
		}
		before := r
		r.Status, r.DecidedBy, r.DecidedAt, r.RefundEntryID = StatusApproved, approver, &now, v.RefundEntryID
		if r, err = tx.DecideRefusal(ctx, r); err != nil {
			return Refusal{}, err
		}
		return r, tx.Audit(ctx, refusalEntry(r, approver, "voucher_refund.approved", r.Reason, &before, now))
	})
}

// Reject closes a pending request; the voucher stays issued. By its requester it is withdrawn.
func (s *Refusals) Reject(ctx context.Context, id, actor, reason string) (Refusal, error) {
	if err := audit.ValidReason(reason); err != nil {
		return Refusal{}, err
	}
	if actor == "" {
		return Refusal{}, errApproverRequired
	}
	now := s.now().UTC()
	return s.decide(ctx, id, now, false, func(tx RefusalTx, r Refusal) (Refusal, error) {
		status, action := StatusRejected, "voucher_refund.rejected"
		if actor == r.RequestedBy {
			status, action = StatusWithdrawn, "voucher_refund.withdrawn"
		}
		before := r
		r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = status, actor, &now, strings.TrimSpace(reason)
		r, err := tx.DecideRefusal(ctx, r)
		if err != nil {
			return Refusal{}, err
		}
		return r, tx.Audit(ctx, refusalEntry(r, actor, action, r.DecisionReason, &before, now))
	})
}

// Get and List first expire every stale pending request, as for adjustments.
func (s *Refusals) Get(ctx context.Context, id string) (Refusal, error) {
	if err := s.expireStale(ctx); err != nil {
		return Refusal{}, err
	}
	r, ok, err := s.repo.GetRefusal(ctx, id)
	if err == nil && !ok {
		err = errRefusalNotFound
	}
	return r, err
}

func (s *Refusals) List(ctx context.Context, f RefusalFilter) ([]Refusal, error) {
	switch f.Status {
	case "", StatusPending, StatusApproved, StatusRejected, StatusExpired, StatusWithdrawn:
	default:
		return nil, apperr.Validation("status must be pending, approved, rejected, expired or withdrawn")
	}
	switch {
	case f.Limit <= 0:
		f.Limit = DefaultListLimit
	case f.Limit > MaxListLimit:
		f.Limit = MaxListLimit
	}
	if err := s.expireStale(ctx); err != nil {
		return nil, err
	}
	return s.repo.ListRefusals(ctx, f)
}

func (s *Refusals) expireStale(ctx context.Context) error {
	now := s.now().UTC()
	return s.repo.InRefusalTx(ctx, func(tx RefusalTx) error {
		expired, err := tx.ExpireRefusals(ctx, now, RequestTTL, ExpiredReason)
		if err != nil {
			return err
		}
		for _, r := range expired {
			if err := auditRefusalExpiry(ctx, tx, r, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// decide is adjust's decide for refusals: lock, retry of an approval, expiry committed first.
func (s *Refusals) decide(ctx context.Context, id string, now time.Time, retryApproved bool, fn func(RefusalTx, Refusal) (Refusal, error)) (Refusal, error) {
	var out Refusal
	var expired bool
	err := s.repo.InRefusalTx(ctx, func(tx RefusalTx) error {
		r, ok, err := tx.LockRefusal(ctx, id)
		switch {
		case err != nil:
			return err
		case !ok:
			return errRefusalNotFound
		case r.Status == StatusApproved && retryApproved:
			out = r
			return nil
		case r.Status == StatusExpired:
			return errRefusalExpired
		case r.Status != StatusPending:
			return errRefusalDecided
		case !now.Before(r.ExpiresAt()):
			expired = true
			at := r.ExpiresAt()
			r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = StatusExpired, SystemActor, &at, ExpiredReason
			if r, err = tx.DecideRefusal(ctx, r); err != nil {
				return err
			}
			return auditRefusalExpiry(ctx, tx, r, now)
		}
		out, err = fn(tx, r)
		return err
	})
	if err == nil && expired {
		return Refusal{}, errRefusalExpired
	}
	return out, err
}

func auditRefusalExpiry(ctx context.Context, tx RefusalTx, r Refusal, now time.Time) error {
	before := r
	before.Status, before.DecidedBy, before.DecidedAt, before.DecisionReason = StatusPending, "", nil, ""
	return tx.Audit(ctx, refusalEntry(r, SystemActor, "voucher_refund.expired", ExpiredReason, &before, now))
}

func refusalEntry(r Refusal, actor, action, reason string, before *Refusal, at time.Time) audit.Entry {
	e := audit.Entry{Actor: actor, Action: action, SubjectType: refusalSubject, SubjectID: r.ID, Reason: reason, After: r, At: at}
	if before != nil {
		e.Before = *before
	}
	return e
}
