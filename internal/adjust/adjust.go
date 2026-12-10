// Package adjust is staff balance corrections: a request, a second person's approval above the
// threshold, the ledger entry and the audit row, all in one transaction (Business §8, Spec B.1 admin).
package adjust

import (
	"context"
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
	// StatusExpired: nobody decided within RequestTTL; StatusWithdrawn: its requester closed it
	// (T23 option (a)). Neither touches the ledger.
	StatusExpired   = "expired"
	StatusWithdrawn = "withdrawn"

	subjectType = "adjustment"
)

// RequestTTL: a request still pending this long after requested_at expires at that instant (Spec
// Appendix A, "Approval request expiry 72 h"). Applied when a read or a decision meets it; no job runs.
const RequestTTL = 72 * time.Hour

// SystemActor decides an expiry (decided_by and the audit actor): no person did. ExpiredReason is
// its decision and audit reason.
const (
	SystemActor   = "system"
	ExpiredReason = "not decided within 72 h"
)

// Settings: one admin is enough up to and including ApprovalThreshold points. A request needs a
// second person when it, or the sum it makes per user over a rolling 24 h or per requester per Lao
// day, goes above the threshold (Spec §6; amounts counted in both directions, only pending and
// approved requests counted), or when it is for the requester's own wallet, by sub or by the app
// account the staff pass names (any size, intent 0029). The
// value comes from ADJUST_APPROVAL_THRESHOLD (internal/platform/config), the one default.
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
	// Target is wallet (points) or creator_cash (LAK, intent 0045). A creator cash request has a
	// CreatorKind; HoldID names the hold of a hold_release or cancel_hold; CreatorEntryID is its
	// creator_earnings row once approved; DisputeID is the dispute it corrects (read only);
	// CorrectsEntryID is the unapproved creator_earnings row it corrects (00065).
	Target          string `json:"target"`
	CreatorKind     string `json:"creator_kind,omitempty"`
	HoldID          *int64 `json:"hold_id,omitempty"`
	CreatorEntryID  *int64 `json:"creator_entry_id,omitempty"`
	DisputeID       string `json:"dispute_id,omitempty"`
	CorrectsEntryID *int64 `json:"corrects_entry_id,omitempty"`
}

type NewRequest struct {
	UserID      string
	Amount      int
	Reason      string
	RequestedBy string
	// RequesterAppUser is the requester's own app account (staff pass claim app_sub); a request for
	// that wallet always waits for a second person. Empty when the pass names none.
	RequesterAppUser string
	// Target is empty or TargetWallet for points; TargetCreatorCash takes CreatorKind and, by kind,
	// DisputeID (adjustment only), CorrectsEntryID (adjustment and fraud_deduction) or HoldID
	// (hold_release and cancel_hold).
	Target          string
	CreatorKind     string
	DisputeID       string
	HoldID          *int64
	CorrectsEntryID *int64
}

type Filter struct {
	Status string
	UserID string
	Target string
	Limit  int
}

// Tx is what Request, Approve, Reject and the expiry do inside one database transaction: their own
// rows, the audit row and the ledger entry commit or roll back together.
type Tx interface {
	Insert(ctx context.Context, r Request) (Request, error)
	Lock(ctx context.Context, id string) (Request, bool, error)
	Decide(ctx context.Context, r Request) (Request, error)
	// Expire stores every request still pending at requested_at <= now - ttl as expired by
	// SystemActor at requested_at + ttl with reason, and returns those rows as stored.
	Expire(ctx context.Context, now time.Time, ttl time.Duration, reason string) ([]Request, error)
	Audit(ctx context.Context, e audit.Entry) error
	// Totals sums |amount| of pending and approved requests for userID since userSince and by
	// requester since requesterSince. It serialises requests for that user and requester until the
	// transaction ends, so two requests cannot both pass the threshold check.
	Totals(ctx context.Context, userID, requester string, userSince, requesterSince time.Time) (user, requested int, err error)
	// Post books the adjustment's ledger entry (ErrAlreadyApplied when it is already there).
	Post(ctx context.Context, a ledger.Adjustment) (ledger.Entry, error)
	CashTx
	DisputeTx
}

// Repo is the storage port; internal/adjust/pgrepo implements it.
type Repo interface {
	Get(ctx context.Context, id string) (Request, bool, error)
	List(ctx context.Context, f Filter) ([]Request, error)
	DisputeReader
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

// Request records a correction. Up to the threshold it is applied at once by the requester. A
// creator cash request always waits for a second person (requestCash).
func (s *Service) Request(ctx context.Context, n NewRequest) (Request, error) {
	if err := audit.ValidReason(n.Reason); err != nil {
		return Request{}, err
	}
	if n.RequestedBy == "" {
		return Request{}, apperr.Validation("user and requester are required")
	}
	if err := validUserID(n.UserID); err != nil {
		return Request{}, err
	}
	switch n.Target {
	case TargetCreatorCash:
		return s.requestCash(ctx, n)
	case "", TargetWallet:
	default:
		return Request{}, apperr.Validation("target must be wallet or creator_cash")
	}
	switch {
	case n.CreatorKind != "" || n.DisputeID != "" || n.HoldID != nil || n.CorrectsEntryID != nil:
		return Request{}, apperr.Validation("creator_kind, dispute_id, hold_id and corrects_entry_id are for target creator_cash only")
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
		own := n.UserID == n.RequestedBy || (n.RequesterAppUser != "" && n.RequesterAppUser == n.UserID)
		needs := size > limit || userSum+size > limit || mine+size > limit || own
		r, err := tx.Insert(ctx, Request{
			UserID: n.UserID, Amount: n.Amount, Reason: strings.TrimSpace(n.Reason), RequestedBy: n.RequestedBy,
			RequestedAt: now, NeedsApproval: needs, Status: StatusPending, Target: TargetWallet,
		})
		if err != nil {
			return err
		}
		if err := tx.Audit(ctx, actedBy(entry(r, n.RequestedBy, "adjustment.requested", r.Reason, nil, now), r, n.RequesterAppUser)); err != nil {
			return err
		}
		if needs {
			out = r
			return nil
		}
		out, err = approve(ctx, tx, r, n.RequestedBy, n.RequesterAppUser, now)
		return err
	})
	return out, err
}

// Approve applies a pending request. Approving an approved request returns it unchanged. The
// approver is never its requester, nor the owner of the wallet it credits or debits
// (approverAppUser: the approver's own app account, claim app_sub; empty when none).
func (s *Service) Approve(ctx context.Context, id, approver, approverAppUser string) (Request, error) {
	if approver == "" {
		return Request{}, errApproverRequired
	}
	now := s.now().UTC()
	// A creator cash approval locks the creators row before the request (0041 req. 6); the request's
	// user_id never changes, so an unlocked read names the row.
	var creatorID string
	if r, ok, err := s.repo.Get(ctx, id); err != nil {
		return Request{}, err
	} else if ok && r.Target == TargetCreatorCash {
		creatorID = r.UserID
	}
	return s.decide(ctx, id, now, true, creatorID, func(tx Tx, r Request) (Request, error) {
		switch {
		case r.NeedsApproval && approver == r.RequestedBy:
			return Request{}, errSameApprover
		case approver == r.UserID || (approverAppUser != "" && approverAppUser == r.UserID):
			return Request{}, errSelfAdjustment
		case r.Target == TargetCreatorCash:
			return approveCash(ctx, tx, r, approver, approverAppUser, now)
		}
		return approve(ctx, tx, r, approver, approverAppUser, now)
	})
}

// Reject closes a pending request without touching the ledger. Closed by its own requester it is
// withdrawn (T23 option (a)), by anyone else rejected.
func (s *Service) Reject(ctx context.Context, id, actor, reason string) (Request, error) {
	if err := audit.ValidReason(reason); err != nil {
		return Request{}, err
	}
	if actor == "" {
		return Request{}, errApproverRequired
	}
	now := s.now().UTC()
	return s.decide(ctx, id, now, false, "", func(tx Tx, r Request) (Request, error) {
		status, action := StatusRejected, "adjustment.rejected"
		if actor == r.RequestedBy {
			status, action = StatusWithdrawn, "adjustment.withdrawn"
		}
		before := r
		r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = status, actor, &now, strings.TrimSpace(reason)
		r, err := tx.Decide(ctx, r)
		if err != nil {
			return Request{}, err
		}
		return r, tx.Audit(ctx, entry(r, actor, action, r.DecisionReason, &before, now))
	})
}

// Get and List first expire every stale pending request, so no screen shows one as still open.
func (s *Service) Get(ctx context.Context, id string) (Request, error) {
	if err := s.expireStale(ctx); err != nil {
		return Request{}, err
	}
	r, ok, err := s.repo.Get(ctx, id)
	if err == nil && !ok {
		err = errNotFound
	}
	return r, err
}

func (s *Service) List(ctx context.Context, f Filter) ([]Request, error) {
	if f.Target != "" && f.Target != TargetWallet && f.Target != TargetCreatorCash {
		return nil, apperr.Validation("target must be wallet or creator_cash")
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
	return s.repo.List(ctx, f)
}

// expireStale stores every request pending for RequestTTL or longer as expired, with one audit row
// each, in one short transaction of its own.
func (s *Service) expireStale(ctx context.Context) error {
	now := s.now().UTC()
	return s.repo.InTx(ctx, func(tx Tx) error {
		expired, err := tx.Expire(ctx, now, RequestTTL, ExpiredReason)
		if err != nil {
			return err
		}
		for _, r := range expired {
			if err := auditExpiry(ctx, tx, r, now); err != nil {
				return err
			}
		}
		return nil
	})
}

var (
	errNotFound         = apperr.New(apperr.NotFound, "NOT_FOUND", "adjustment not found")
	errDecided          = apperr.New(apperr.Conflict, "ALREADY_DECIDED", "this adjustment was already decided")
	errExpired          = apperr.New(apperr.Conflict, "ADJUSTMENT_EXPIRED", "this adjustment request expired: nobody decided it within 72 h")
	errSameApprover     = apperr.New(apperr.Forbidden, "SAME_APPROVER", "a second person must approve this adjustment")
	errSelfAdjustment   = apperr.New(apperr.Forbidden, "SELF_ADJUSTMENT", "nobody may approve an adjustment of their own wallet")
	errApproverRequired = apperr.Validation("approver is required")
)

// decide locks request id and runs fn on it while it is pending. An approved request is returned
// unchanged when retryApproved (Approve's retry), else refused. A pending request past RequestTTL
// is expired instead: that commits, and the decision is refused with ADJUSTMENT_EXPIRED. A
// non-empty creatorID is the creators row to ensure and lock first.
func (s *Service) decide(ctx context.Context, id string, now time.Time, retryApproved bool, creatorID string, fn func(Tx, Request) (Request, error)) (Request, error) {
	var out Request
	var expired bool
	err := s.repo.InTx(ctx, func(tx Tx) error {
		if creatorID != "" {
			if err := tx.LockCreator(ctx, creatorID, now); err != nil {
				return err
			}
		}
		r, ok, err := tx.Lock(ctx, id)
		switch {
		case err != nil:
			return err
		case !ok:
			return errNotFound
		case r.Status == StatusApproved && retryApproved:
			out = r
			return nil
		case r.Status == StatusExpired:
			return errExpired
		case r.Status != StatusPending:
			return errDecided
		case !now.Before(r.ExpiresAt()):
			// Returning errExpired here would roll the expiry back; it is returned after the commit.
			expired = true
			return expire(ctx, tx, r, now)
		}
		out, err = fn(tx, r)
		return err
	})
	if err == nil && expired {
		return Request{}, errExpired
	}
	return out, err
}

// ExpiresAt is the instant a request still pending stops being decidable.
func (r Request) ExpiresAt() time.Time { return r.RequestedAt.Add(RequestTTL) }

// expire stores pending r as expired at the instant it expired (not now, when it was noticed).
func expire(ctx context.Context, tx Tx, r Request, now time.Time) error {
	at := r.ExpiresAt()
	r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = StatusExpired, SystemActor, &at, ExpiredReason
	r, err := tx.Decide(ctx, r)
	if err != nil {
		return err
	}
	return auditExpiry(ctx, tx, r, now)
}

// auditExpiry records expired r; its before is the pending row (no decision fields, as the
// adjustment_decided CHECK requires). The row's time is now, when the expiry was written.
func auditExpiry(ctx context.Context, tx Tx, r Request, now time.Time) error {
	before := r
	before.Status, before.DecidedBy, before.DecidedAt, before.DecisionReason = StatusPending, "", nil, ""
	return tx.Audit(ctx, entry(r, SystemActor, "adjustment.expired", ExpiredReason, &before, now))
}

func approve(ctx context.Context, tx Tx, r Request, approver, approverAppUser string, now time.Time) (Request, error) {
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
	return r, tx.Audit(ctx, actedBy(entry(r, approver, "adjustment.approved", r.Reason, &before, now), r, approverAppUser))
}

// entry is the audit row for a change of r; before is nil when r is new.
func entry(r Request, actor, action, reason string, before *Request, at time.Time) audit.Entry {
	e := audit.Entry{Actor: actor, Action: action, SubjectType: subjectType, SubjectID: r.ID, Reason: reason, After: r, At: at}
	if before != nil {
		e.Before = *before
	}
	return e
}

// actedBy adds the actor's own app account (claim app_sub) to a request or approval row, so the
// audit shows the person who moved a wallet was not its owner (intent 0029).
func actedBy(e audit.Entry, r Request, appUser string) audit.Entry {
	e.After = struct {
		Request
		ActorAppUser string `json:"actor_app_user,omitempty"`
	}{r, appUser}
	return e
}

// validUserID: same bounds as the import's user_id (ledger.PlanMigration): a pasted id with a stray
// space or a whole paragraph would otherwise open a wallet nobody owns.
func validUserID(id string) error {
	if id == "" || len(id) > ledger.MaxIDLen || strings.TrimSpace(id) != id {
		return apperr.Validation(fmt.Sprintf("user_id must be 1-%d bytes with no surrounding spaces", ledger.MaxIDLen))
	}
	return nil
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
