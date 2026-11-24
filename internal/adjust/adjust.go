// Package adjust is staff balance corrections: a request, a second person's approval above the
// threshold, the ledger entry and the audit row, all in one transaction (Business §8, Spec B.1 admin).
package adjust

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"

	subjectType = "adjustment"
)

// Settings: one admin is enough up to ApprovalThreshold points. A request needs a second person
// when it, or the sum it makes per user over a rolling 24 h or per requester per Lao day, goes
// above the threshold (Spec §6; amounts counted in both directions, rejected requests excluded).
type Settings struct {
	ApprovalThreshold int
}

// Default is the [1,000]-point threshold (Spec §6).
var Default = Settings{ApprovalThreshold: 1000}

// MaxAmount caps one adjustment in either direction: far above any real correction, and small
// enough that the int4 column and the threshold sums can never overflow.
const MaxAmount = 1_000_000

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

// Error is a business error; Code is the API error code.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func IsError(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// Ledger posts the entry; *ledger.Service implements it.
type Ledger interface {
	InAdjustment(ctx context.Context, fn func(tx ledger.Tx, apply func(ledger.Adjustment) (ledger.Entry, error)) error) error
}

// TxStore writes requests and audit rows inside the ledger transaction.
type TxStore interface {
	Insert(ctx context.Context, r Request) (Request, error)
	Lock(ctx context.Context, id string) (Request, bool, error)
	Decide(ctx context.Context, r Request) error
	Audit(ctx context.Context, e audit.Entry) error
	// Totals sums |amount| of non-rejected requests for userID since userSince and by requester
	// since requesterSince. It serialises requests for that user and requester until the
	// transaction ends, so two requests cannot both pass the threshold check.
	Totals(ctx context.Context, userID, requester string, userSince, requesterSince time.Time) (user, requested int, err error)
}

// Reader reads requests outside any transaction.
type Reader interface {
	Get(ctx context.Context, id string) (Request, bool, error)
	List(ctx context.Context, f Filter) ([]Request, error)
}

// Bind gives the TxStore that writes in the same database transaction as tx.
type Bind func(tx ledger.Tx) TxStore

type Service struct {
	reader   Reader
	ledger   Ledger
	bind     Bind
	settings Settings
	now      func() time.Time
}

func NewService(r Reader, l Ledger, bind Bind, s Settings, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{reader: r, ledger: l, bind: bind, settings: s, now: now}
}

func validReason(r string) bool { return len([]rune(strings.TrimSpace(r))) >= audit.MinReasonLen }

var errReason = &Error{Code: "REASON_REQUIRED", Message: "a reason of at least 5 characters is required"}

// Request records a correction. Up to the threshold it is applied at once by the requester.
func (s *Service) Request(ctx context.Context, n NewRequest) (Request, error) {
	switch {
	case !validReason(n.Reason):
		return Request{}, errReason
	case n.UserID == "" || n.RequestedBy == "":
		return Request{}, &Error{Code: "VALIDATION_ERROR", Message: "user and requester are required"}
	case n.Amount == 0:
		return Request{}, &Error{Code: "VALIDATION_ERROR", Message: "amount must not be 0"}
	case n.Amount > MaxAmount || n.Amount < -MaxAmount:
		return Request{}, &Error{Code: "VALIDATION_ERROR", Message: "amount must be within ±1,000,000 points"}
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	var out Request
	err := s.ledger.InAdjustment(ctx, func(tx ledger.Tx, apply func(ledger.Adjustment) (ledger.Entry, error)) error {
		st := s.bind(tx)
		y, m, d := now.In(earn.Lao).Date()
		dayStart := time.Date(y, m, d, 0, 0, 0, 0, earn.Lao) // the Lao day's first instant, not LaoDay's UTC date
		userSum, mine, err := st.Totals(ctx, n.UserID, n.RequestedBy, now.Add(-24*time.Hour), dayStart)
		if err != nil {
			return err
		}
		size, limit := abs(n.Amount), s.settings.ApprovalThreshold
		needs := size > limit || userSum+size > limit || mine+size > limit
		r, err := st.Insert(ctx, Request{
			UserID: n.UserID, Amount: n.Amount, Reason: strings.TrimSpace(n.Reason), RequestedBy: n.RequestedBy,
			RequestedAt: now, NeedsApproval: needs, Status: StatusPending,
		})
		if err != nil {
			return err
		}
		if err := st.Audit(ctx, entry(r, n.RequestedBy, "adjustment.requested", r.Reason, nil, now)); err != nil {
			return err
		}
		if needs {
			out = r
			return nil
		}
		out, err = s.approve(ctx, st, apply, r, n.RequestedBy, now)
		return err
	})
	return out, err
}

// Approve applies a pending request. Approving an approved request returns it unchanged.
func (s *Service) Approve(ctx context.Context, id, approver string) (Request, error) {
	now := s.now().UTC().Truncate(time.Microsecond)
	var out Request
	err := s.ledger.InAdjustment(ctx, func(tx ledger.Tx, apply func(ledger.Adjustment) (ledger.Entry, error)) error {
		st := s.bind(tx)
		r, err := lockPending(ctx, st, id)
		if errors.Is(err, errApproved) {
			out = r
			return nil
		}
		if err != nil {
			return err
		}
		if r.NeedsApproval && approver == r.RequestedBy {
			return &Error{Code: "SAME_APPROVER", Message: "a second person must approve this adjustment"}
		}
		out, err = s.approve(ctx, st, apply, r, approver, now)
		return err
	})
	return out, err
}

// Reject closes a pending request without touching the ledger.
func (s *Service) Reject(ctx context.Context, id, approver, reason string) (Request, error) {
	if !validReason(reason) {
		return Request{}, errReason
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	var out Request
	err := s.ledger.InAdjustment(ctx, func(tx ledger.Tx, _ func(ledger.Adjustment) (ledger.Entry, error)) error {
		st := s.bind(tx)
		r, err := lockPending(ctx, st, id)
		if errors.Is(err, errApproved) {
			return errDecided
		}
		if err != nil {
			return err
		}
		before := r
		r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = StatusRejected, approver, &now, strings.TrimSpace(reason)
		if err := st.Decide(ctx, r); err != nil {
			return err
		}
		out = r
		return st.Audit(ctx, entry(r, approver, "adjustment.rejected", r.DecisionReason, &before, now))
	})
	return out, err
}

func (s *Service) Get(ctx context.Context, id string) (Request, error) {
	r, ok, err := s.reader.Get(ctx, id)
	if err == nil && !ok {
		err = errNotFound
	}
	return r, err
}

func (s *Service) List(ctx context.Context, f Filter) ([]Request, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	return s.reader.List(ctx, f)
}

var (
	errNotFound = &Error{Code: "NOT_FOUND", Message: "adjustment not found"}
	errDecided  = &Error{Code: "ALREADY_DECIDED", Message: "this adjustment was already decided"}
	errApproved = errors.New("already approved")
)

// lockPending locks the request row; errApproved (with the row) when it is already approved.
func lockPending(ctx context.Context, st TxStore, id string) (Request, error) {
	r, ok, err := st.Lock(ctx, id)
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

func (s *Service) approve(ctx context.Context, st TxStore, apply func(ledger.Adjustment) (ledger.Entry, error),
	r Request, approver string, now time.Time) (Request, error) {
	a := ledger.Adjustment{ID: r.ID, UserID: r.UserID, Amount: r.Amount, Reason: r.Reason, ApprovedBy: approver}
	if r.NeedsApproval {
		a.ApprovalID = r.ID
	}
	e, err := apply(a)
	if err != nil {
		return Request{}, err
	}
	before := r
	r.Status, r.DecidedBy, r.DecidedAt, r.EntryID = StatusApproved, approver, &now, &e.ID
	if err := st.Decide(ctx, r); err != nil {
		return Request{}, err
	}
	return r, st.Audit(ctx, entry(r, approver, "adjustment.approved", r.Reason, &before, now))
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
