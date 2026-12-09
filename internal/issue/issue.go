// Package issue is the issue log of ledger option C (intent 0030, design §6): points issued into a
// budget or sponsor account, sponsor refunds, reserve top-ups and reclasses between budgets. Every
// request waits for a second person; the approval moves the account balances, writes the decision
// and its audit row in one transaction. No user account is ever touched here.
package issue

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Kinds (the issue_log.kind CHECK).
const (
	KindIssue        = "issue"         // new points into a budget or a sponsor account (a sponsor purchase)
	KindRefund       = "refund"        // unused points out of a sponsor account, LAK back to the sponsor
	KindReserveTopup = "reserve_topup" // budget:reserve → a category budget
	KindReclass      = "reclass"       // one category budget → another budget
)

var Kinds = []string{KindIssue, KindRefund, KindReserveTopup, KindReclass}

const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusExpired   = "expired"
	StatusWithdrawn = "withdrawn"

	subjectType = "issue"
)

var Statuses = []string{StatusPending, StatusApproved, StatusRejected, StatusExpired, StatusWithdrawn}

// LAKPerSponsorPoint is what a sponsor pays per point bought and gets back per point refunded
// ([12] LAK, design §2; Finance open question in intent 0030). Integer LAK.
const LAKPerSponsorPoint = 12

// MaxAmount caps one request: far above a monthly budget, and small enough that the int4 amount and
// lak_paid (amount × LAKPerSponsorPoint) never overflow.
const MaxAmount = 10_000_000

// RequestTTL: a request still pending this long after it was made expires (Spec Appendix A,
// "Approval request expiry 72 h", as for adjustments). Applied when a read or a decision meets it.
const (
	RequestTTL    = 72 * time.Hour
	SystemActor   = "system"
	ExpiredReason = "not decided within 72 h"
)

const (
	DefaultListLimit = 50
	MaxListLimit     = 200
)

// Request is one issue_log row. Amount is signed: + into AccountID, − out of it (refund).
type Request struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	AccountID      string     `json:"account_id"`
	FromAccount    string     `json:"from_account,omitempty"`
	Amount         int        `json:"amount"`
	LAKPaid        int64      `json:"lak_paid"`
	Reason         string     `json:"reason"`
	RequestedBy    string     `json:"requested_by"`
	CreatedAt      time.Time  `json:"created_at"`
	Status         string     `json:"status"`
	DecidedBy      string     `json:"decided_by,omitempty"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	DecisionReason string     `json:"decision_reason,omitempty"`
}

// NewRequest is what staff ask for. Amount is the points moved, always > 0; a refund stores it
// negative. FromAccount is the budget a reclass takes from (a top-up always takes from the reserve).
type NewRequest struct {
	Kind        string
	AccountID   string
	FromAccount string
	Amount      int
	Reason      string
	RequestedBy string
}

type Filter struct {
	Status    string
	AccountID string // as target or source
	Limit     int
}

// Account is a budget or sponsor account and the points it holds.
type Account struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Balance int64  `json:"balance"`
}

// AccountDetail is an account with what each of its ledger.Slices slices holds; the slices sum to
// Balance.
type AccountDetail struct {
	Account
	Slices []int64 `json:"slices"`
}

// Tx is one database transaction: request rows, campaigns, audit rows and account balances commit
// together.
type Tx interface {
	CampaignTx
	// EnsureSponsorAccount adds the point_accounts row of a sponsor account when it is missing.
	EnsureSponsorAccount(ctx context.Context, id string) error
	// Insert answers ErrUnknownAccount when an account the request names does not exist.
	Insert(ctx context.Context, r Request) (Request, error)
	Lock(ctx context.Context, id string) (Request, bool, error)
	Decide(ctx context.Context, r Request) (Request, error)
	// Expire stores every request pending at created_at <= now - ttl as expired by SystemActor at
	// created_at + ttl with reason, and returns them as stored.
	Expire(ctx context.Context, now time.Time, ttl time.Duration, reason string) ([]Request, error)
	Audit(ctx context.Context, e audit.Entry) error
	Credit(ctx context.Context, account string, amount int) error
	// Debit takes amount from account; false (nothing changed) when it holds less.
	Debit(ctx context.Context, account string, amount int) (bool, error)
}

// Repo is the storage port; internal/issue/pgrepo implements it.
type Repo interface {
	Get(ctx context.Context, id string) (Request, bool, error)
	List(ctx context.Context, f Filter) ([]Request, error)
	Accounts(ctx context.Context) ([]Account, error)
	Campaigns(ctx context.Context, status string, limit int) ([]Campaign, error)
	// Account is a budget or sponsor account; false when there is none with that id.
	Account(ctx context.Context, id string) (AccountDetail, bool, error)
	// Campaign is one campaign with its summary, sponsor's balance and refund requests; false when unknown.
	Campaign(ctx context.Context, id string) (CampaignDetail, bool, error)
	InTx(ctx context.Context, fn func(tx Tx) error) error
}

type Service struct {
	repo Repo
	now  func() time.Time
}

func NewService(repo Repo, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, now: now}
}

// ErrUnknownAccount: a refund (or move) names a sponsor account no purchase has added.
var ErrUnknownAccount = apperr.Validation("unknown sponsor account: record the sponsor's purchase (issue) first")

var (
	errNotFound         = apperr.New(apperr.NotFound, "NOT_FOUND", "issue request not found")
	errDecided          = apperr.New(apperr.Conflict, "ALREADY_DECIDED", "this issue request was already decided")
	errExpired          = apperr.New(apperr.Conflict, "ISSUE_EXPIRED", "this issue request expired: nobody decided it within 72 h")
	errSameApprover     = apperr.New(apperr.Forbidden, "SAME_APPROVER", "a second person must approve this issue request")
	errInsufficient     = apperr.New(apperr.Invalid, "INSUFFICIENT_BALANCE", "the account holds fewer points than this request takes; it cannot go below 0")
	errApproverRequired = apperr.Validation("approver is required")
)

// Prepare checks n and returns the row it stores (pending, amount signed, LAK computed).
func Prepare(n NewRequest) (Request, error) {
	if err := audit.ValidReason(n.Reason); err != nil {
		return Request{}, err
	}
	switch {
	case n.RequestedBy == "":
		return Request{}, apperr.Validation("requester is required")
	case n.Amount <= 0 || n.Amount > MaxAmount:
		return Request{}, apperr.Validation("amount must be from 1 to 10,000,000 points")
	}
	to, err := ledger.ParseAccount(n.AccountID)
	if err != nil {
		return Request{}, apperr.Validation("account_id is not a budget or sponsor account")
	}
	r := Request{Kind: n.Kind, AccountID: to.String(), Amount: n.Amount, Reason: strings.TrimSpace(n.Reason), RequestedBy: n.RequestedBy, Status: StatusPending}
	switch n.Kind {
	case KindIssue:
		if n.FromAccount != "" || (to.Kind != ledger.KindSponsor && !budget(to, true)) {
			return Request{}, apperr.Validation("issue goes into a budget or a sponsor account, from nowhere")
		}
		if to.Kind == ledger.KindSponsor {
			r.LAKPaid = int64(n.Amount) * LAKPerSponsorPoint
		}
	case KindRefund:
		if n.FromAccount != "" || to.Kind != ledger.KindSponsor {
			return Request{}, apperr.Validation("refund takes unused points out of a sponsor account")
		}
		r.Amount, r.LAKPaid = -n.Amount, int64(n.Amount)*LAKPerSponsorPoint
	case KindReserveTopup:
		if (n.FromAccount != "" && n.FromAccount != reserve) || !budget(to, false) {
			return Request{}, apperr.Validation("reserve_topup moves budget:reserve into a category budget")
		}
		r.FromAccount = reserve
	case KindReclass:
		from, err := ledger.ParseAccount(n.FromAccount)
		if err != nil || !budget(from, false) || !budget(to, true) || from == to {
			return Request{}, apperr.Validation("reclass moves one category budget into another budget")
		}
		r.FromAccount = from.String()
	default:
		return Request{}, apperr.Validation("kind must be one of " + strings.Join(Kinds, ", "))
	}
	return r, nil
}

var reserve = "budget:" + ledger.BudgetReserve

// budget: a seeded budget account; the reserve only when withReserve.
func budget(a ledger.Account, withReserve bool) bool {
	return a.Kind == ledger.KindBudget && (slices.Contains(ledger.CategoryBudgets, a.Name) || withReserve && a.Name == ledger.BudgetReserve)
}

// Request records n as pending. Nothing moves until a second person approves it.
func (s *Service) Request(ctx context.Context, n NewRequest) (Request, error) {
	r, err := Prepare(n)
	if err != nil {
		return Request{}, err
	}
	r.CreatedAt = s.now().UTC()
	var out Request
	err = s.repo.InTx(ctx, func(tx Tx) error {
		// Only a purchase adds a sponsor account; any other request names an existing account
		// (Insert answers ErrUnknownAccount otherwise).
		if r.Kind == KindIssue && strings.HasPrefix(r.AccountID, "sponsor:") {
			if err := tx.EnsureSponsorAccount(ctx, r.AccountID); err != nil {
				return err
			}
		}
		out, err = tx.Insert(ctx, r)
		if err != nil {
			return err
		}
		return tx.Audit(ctx, entry(out, out.RequestedBy, "issue.requested", out.Reason, nil, out.CreatedAt))
	})
	return out, err
}

// Approve moves the points of a pending request; never by its requester. Approving an approved
// request returns it unchanged (the move happened once, with the status change).
func (s *Service) Approve(ctx context.Context, id, approver string) (Request, error) {
	if approver == "" {
		return Request{}, errApproverRequired
	}
	now := s.now().UTC()
	return s.decide(ctx, id, now, true, func(tx Tx, r Request) (Request, error) {
		if approver == r.RequestedBy {
			return Request{}, errSameApprover
		}
		for _, d := range Deltas(r) {
			if d.Amount > 0 {
				if err := tx.Credit(ctx, d.Account, d.Amount); err != nil {
					return Request{}, err
				}
				continue
			}
			ok, err := tx.Debit(ctx, d.Account, -d.Amount)
			if err != nil {
				return Request{}, err
			}
			if !ok {
				return Request{}, errInsufficient
			}
		}
		before := r
		r.Status, r.DecidedBy, r.DecidedAt = StatusApproved, approver, &now
		r, err := tx.Decide(ctx, r)
		if err != nil {
			return Request{}, err
		}
		return r, tx.Audit(ctx, entry(r, approver, "issue.approved", r.Reason, &before, now))
	})
}

// Delta is one account change of an approved request.
type Delta struct {
	Account string
	Amount  int
}

// Deltas are the balance changes r makes when approved, in account order (the lock order, so two
// approvals touching the same two budgets cannot deadlock). They add up to r.Amount: 0 for a
// top-up or reclass, the points issued or refunded otherwise.
func Deltas(r Request) []Delta {
	d := []Delta{{Account: r.AccountID, Amount: r.Amount}}
	if r.FromAccount != "" {
		d = append(d, Delta{Account: r.FromAccount, Amount: -r.Amount})
	}
	slices.SortFunc(d, func(a, b Delta) int { return cmp.Compare(a.Account, b.Account) })
	return d
}

// Reject closes a pending request without moving anything. Closed by its own requester it is
// withdrawn, by anyone else rejected.
func (s *Service) Reject(ctx context.Context, id, actor, reason string) (Request, error) {
	if err := audit.ValidReason(reason); err != nil {
		return Request{}, err
	}
	if actor == "" {
		return Request{}, errApproverRequired
	}
	now := s.now().UTC()
	return s.decide(ctx, id, now, false, func(tx Tx, r Request) (Request, error) {
		status, action := StatusRejected, "issue.rejected"
		if actor == r.RequestedBy {
			status, action = StatusWithdrawn, "issue.withdrawn"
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

// Get and List first expire every stale pending request, so none is shown as still open.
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

// Accounts lists every budget and sponsor account with the points it holds.
func (s *Service) Accounts(ctx context.Context) ([]Account, error) { return s.repo.Accounts(ctx) }

var errAccountNotFound = apperr.New(apperr.NotFound, "NOT_FOUND", "account not found")

// Account is one budget or sponsor account with its slices. A malformed id is a validation error;
// a well-formed one that is not a budget or sponsor account is not found.
func (s *Service) Account(ctx context.Context, id string) (AccountDetail, error) {
	if _, err := ledger.ParseAccount(id); err != nil {
		return AccountDetail{}, apperr.Validation("account id is not an account key")
	}
	a, ok, err := s.repo.Account(ctx, id)
	if err == nil && !ok {
		err = errAccountNotFound
	}
	return a, err
}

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

// decide locks request id and runs fn on it while it is pending. An approved request is returned
// unchanged when retryApproved, else refused. A pending request past RequestTTL is stored as
// expired (that commits) and the decision is refused with ISSUE_EXPIRED.
func (s *Service) decide(ctx context.Context, id string, now time.Time, retryApproved bool, fn func(Tx, Request) (Request, error)) (Request, error) {
	var out Request
	var expired bool
	err := s.repo.InTx(ctx, func(tx Tx) error {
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
func (r Request) ExpiresAt() time.Time { return r.CreatedAt.Add(RequestTTL) }

func expire(ctx context.Context, tx Tx, r Request, now time.Time) error {
	at := r.ExpiresAt()
	r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = StatusExpired, SystemActor, &at, ExpiredReason
	r, err := tx.Decide(ctx, r)
	if err != nil {
		return err
	}
	return auditExpiry(ctx, tx, r, now)
}

func auditExpiry(ctx context.Context, tx Tx, r Request, now time.Time) error {
	before := r
	before.Status, before.DecidedBy, before.DecidedAt, before.DecisionReason = StatusPending, "", nil, ""
	return tx.Audit(ctx, entry(r, SystemActor, "issue.expired", ExpiredReason, &before, now))
}

// entry is the audit row for a change of r; before is nil when r is new.
func entry(r Request, actor, action, reason string, before *Request, at time.Time) audit.Entry {
	e := audit.Entry{Actor: actor, Action: action, SubjectType: subjectType, SubjectID: r.ID, Reason: reason, After: r, At: at}
	if before != nil {
		e.Before = *before
	}
	return e
}
