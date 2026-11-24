// Package adjust is staff balance corrections: a request, a second person's approval above the
// threshold, the ledger entry and the audit row, all in one transaction (Business §8, Spec B.1 admin).
package adjust

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"

	subjectType = "adjustment"
)

// Settings: one admin is enough up to and including ApprovalThreshold points. A request needs a
// second person when it, or the sum it makes per user over a rolling 24 h or per requester per Lao
// day, goes above the threshold (Spec §6; amounts counted in both directions, rejected requests
// excluded). The value comes from ADJUST_APPROVAL_THRESHOLD (internal/config), the one default.
type Settings struct {
	ApprovalThreshold int
}

// MaxAmount caps one adjustment in either direction: far above any real correction, and small
// enough that the int4 column and the threshold sums can never overflow.
const MaxAmount = 1_000_000

// List page sizes: the default when a caller names none, and the most one page holds (a larger
// request is clamped to it). The contract's `limit` maximum says the same (adminapi's contract test).
const (
	DefaultListLimit = 50
	MaxListLimit     = 200
)

type Request struct {
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	Amount         int        `json:"amount"`
	Reason         string     `json:"reason"`
	RequestedBy    string     `json:"requested_by"`
	RequestedAt    time.Time  `json:"requested_at"`
	NeedsApproval  bool       `json:"needs_approval"`
	Status         string     `json:"status"`
	DecidedBy      string     `json:"decided_by,omitempty"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	DecisionReason string     `json:"decision_reason,omitempty"`
	EntryID        *int64     `json:"entry_id,omitempty"`
}

type NewRequest struct {
	UserID      string
	Amount      int
	Reason      string
	RequestedBy string
}

type Filter struct {
	Status string
	UserID string
	Limit  int
}

// Tx is what Request, Approve and Reject do inside one database transaction: their own rows, the
// audit row and the ledger entry commit or roll back together.
type Tx interface {
	Insert(ctx context.Context, r Request) (Request, error)
	Lock(ctx context.Context, id string) (Request, bool, error)
	// Decide stores the decision and returns the request as stored.
	Decide(ctx context.Context, r Request) (Request, error)
	Audit(ctx context.Context, e audit.Entry) error
	// Totals sums |amount| of non-rejected requests for userID since userSince and by requester
	// since requesterSince. It serialises requests for that user and requester until the
	// transaction ends, so two requests cannot both pass the threshold check.
	Totals(ctx context.Context, userID, requester string, userSince, requesterSince time.Time) (user, requested int, err error)
	// Post books the adjustment's ledger entry (ErrAlreadyApplied when it is already there).
	Post(ctx context.Context, a ledger.Adjustment) (ledger.Entry, error)
}

// Repo is the storage port; internal/adjust/pgrepo implements it.
type Repo interface {
	Get(ctx context.Context, id string) (Request, bool, error)
	List(ctx context.Context, f Filter) ([]Request, error)
	// InTx runs fn in one database transaction; fn's error rolls it back.
	InTx(ctx context.Context, fn func(tx Tx) error) error
}

type Service struct {
	repo     Repo
	settings Settings
	now      func() time.Time
}

func NewService(repo Repo, s Settings, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, settings: s, now: now}
}

// Request records a correction. Up to the threshold it is applied at once by the requester.
func (s *Service) Request(ctx context.Context, n NewRequest) (Request, error) {
	if err := audit.ValidReason(n.Reason); err != nil {
		return Request{}, err
	}
	switch {
	case n.UserID == "" || n.RequestedBy == "":
		return Request{}, apperr.Validation("user and requester are required")
	case n.Amount == 0:
		return Request{}, apperr.Validation("amount must not be 0")
	case n.Amount > MaxAmount || n.Amount < -MaxAmount:
		return Request{}, apperr.Validation("amount must be within ±1,000,000 points")
	}
	now := s.now().UTC()
	var out Request
	err := s.repo.InTx(ctx, func(tx Tx) error {
		userSum, mine, err := tx.Totals(ctx, n.UserID, n.RequestedBy, now.Add(-24*time.Hour), earn.LaoMidnight(now))
		if err != nil {
			return err
		}
		size, limit := abs(n.Amount), s.settings.ApprovalThreshold
		needs := size > limit || userSum+size > limit || mine+size > limit
		r, err := tx.Insert(ctx, Request{
			UserID: n.UserID, Amount: n.Amount, Reason: strings.TrimSpace(n.Reason), RequestedBy: n.RequestedBy,
			RequestedAt: now, NeedsApproval: needs, Status: StatusPending,
		})
		if err != nil {
			return err
		}
		if err := tx.Audit(ctx, entry(r, n.RequestedBy, "adjustment.requested", r.Reason, nil, now)); err != nil {
			return err
		}
		if needs {
			out = r
			return nil
		}
		out, err = approve(ctx, tx, r, n.RequestedBy, now)
		return err
	})
	return out, err
}

// Approve applies a pending request. Approving an approved request returns it unchanged.
func (s *Service) Approve(ctx context.Context, id, approver string) (Request, error) {
	if approver == "" {
		return Request{}, errApproverRequired
	}
	now := s.now().UTC()
	var out Request
	err := s.repo.InTx(ctx, func(tx Tx) error {
		r, err := lockPending(ctx, tx, id)
		if errors.Is(err, errApproved) {
			out = r
			return nil
		}
		if err != nil {
			return err
		}
		if err := needSecondPerson(r, approver, "approve"); err != nil {
			return err
		}
		out, err = approve(ctx, tx, r, approver, now)
		return err
	})
	return out, err
}

// Reject closes a pending request without touching the ledger.
func (s *Service) Reject(ctx context.Context, id, approver, reason string) (Request, error) {
	if err := audit.ValidReason(reason); err != nil {
		return Request{}, err
	}
	if approver == "" {
		return Request{}, errApproverRequired
	}
	now := s.now().UTC()
	var out Request
	err := s.repo.InTx(ctx, func(tx Tx) error {
		r, err := lockPending(ctx, tx, id)
		if errors.Is(err, errApproved) {
			return errDecided
		}
		if err != nil {
			return err
		}
		if err := needSecondPerson(r, approver, "reject"); err != nil {
			return err
		}
		before := r
		r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = StatusRejected, approver, &now, strings.TrimSpace(reason)
		r, err = tx.Decide(ctx, r)
		if err != nil {
			return err
		}
		out = r
		return tx.Audit(ctx, entry(r, approver, "adjustment.rejected", r.DecisionReason, &before, now))
	})
	return out, err
}

func (s *Service) Get(ctx context.Context, id string) (Request, error) {
	r, ok, err := s.repo.Get(ctx, id)
	if err == nil && !ok {
		err = errNotFound
	}
	return r, err
}

func (s *Service) List(ctx context.Context, f Filter) ([]Request, error) {
	switch {
	case f.Limit <= 0:
		f.Limit = DefaultListLimit
	case f.Limit > MaxListLimit:
		f.Limit = MaxListLimit
	}
	return s.repo.List(ctx, f)
}

var (
	errNotFound         = apperr.New(apperr.NotFound, "NOT_FOUND", "adjustment not found")
	errDecided          = apperr.New(apperr.Conflict, "ALREADY_DECIDED", "this adjustment was already decided")
	errApproverRequired = apperr.Validation("approver is required")
	errApproved         = errors.New("already approved")
)

// needSecondPerson refuses a decision by the requester of a request that needs a second person
// (the adjustment_second_person CHECK says the same for any decision, so Reject is covered too).
func needSecondPerson(r Request, approver, verb string) error {
	if r.NeedsApproval && approver == r.RequestedBy {
		return apperr.New(apperr.Forbidden, "SAME_APPROVER", fmt.Sprintf("a second person must %s this adjustment", verb))
	}
	return nil
}

// lockPending locks the request row; errApproved (with the row) when it is already approved.
func lockPending(ctx context.Context, tx Tx, id string) (Request, error) {
	r, ok, err := tx.Lock(ctx, id)
	switch {
	case err != nil:
		return Request{}, err
	case !ok:
		return Request{}, errNotFound
	case r.Status == StatusApproved:
		return r, errApproved
	case r.Status != StatusPending:
		return Request{}, errDecided
	}
	return r, nil
}

func approve(ctx context.Context, tx Tx, r Request, approver string, now time.Time) (Request, error) {
	a := ledger.Adjustment{ID: r.ID, UserID: r.UserID, Amount: r.Amount, Reason: r.Reason}
	if r.NeedsApproval {
		a.ApprovalID = r.ID
	}
	e, err := tx.Post(ctx, a)
	if err != nil {
		return Request{}, err
	}
	before := r
	r.Status, r.DecidedBy, r.DecidedAt, r.EntryID = StatusApproved, approver, &now, &e.ID
	r, err = tx.Decide(ctx, r)
	if err != nil {
		return Request{}, err
	}
	return r, tx.Audit(ctx, entry(r, approver, "adjustment.approved", r.Reason, &before, now))
}

// entry is the audit row for a change of r; before is nil when r is new.
func entry(r Request, actor, action, reason string, before *Request, at time.Time) audit.Entry {
	e := audit.Entry{Actor: actor, Action: action, SubjectType: subjectType, SubjectID: r.ID, Reason: reason, After: r, At: at}
	if before != nil {
		e.Before = *before
	}
	return e
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
