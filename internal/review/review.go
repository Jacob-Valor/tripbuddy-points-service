// Package review is the staff review queue (intent 0039; Spec §1.3, §4.4): flagged reviews and the
// [10%] spot-check of approved ones, approved or rejected by staff with an audit row. The ledger
// owns the review rows and their points (ledger.Service.DecideReview); this module owns who may
// decide, the reason and the audit row, all in the ledger's transaction.
package review

import (
	"context"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// DefaultApproveReason is the audit reason of an approval sent without one.
const DefaultApproveReason = "approved in the review queue"

// Audit actions and subject of a decision.
const (
	ActionApproved = "review.approved"
	ActionRejected = "review.rejected"
	subjectType    = "review"
)

// Ledger is what the queue reads from ledger.Service.
type Ledger interface {
	Reviews(ctx context.Context, f ledger.ReviewFilter) ([]ledger.Review, error)
	ReviewByID(ctx context.Context, id string) (ledger.Review, error)
	ReviewPaused(ctx context.Context) (bool, error)
}

// Tx is one staff decision's transaction: the ledger's review decision and the audit row.
type Tx interface {
	Decide(ctx context.Context, d ledger.ReviewDecision) (ledger.ReviewDecided, error)
	Audit(ctx context.Context, e audit.Entry) error
}

// Repo opens the decision transaction; internal/review/pgrepo implements it.
type Repo interface {
	InTx(ctx context.Context, fn func(tx Tx) error) error
}

type Service struct {
	led  Ledger
	repo Repo
	now  func() time.Time
}

func NewService(led Ledger, repo Repo, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{led: led, repo: repo, now: now}
}

func (s *Service) List(ctx context.Context, f ledger.ReviewFilter) ([]ledger.Review, error) {
	return s.led.Reviews(ctx, f)
}

func (s *Service) Get(ctx context.Context, id string) (ledger.Review, error) {
	return s.led.ReviewByID(ctx, id)
}

// Approve pays a flagged review or marks a spot-check item checked.
func (s *Service) Approve(ctx context.Context, id, actor, reason string) (ledger.ReviewDecided, error) {
	if strings.TrimSpace(reason) == "" {
		reason = DefaultApproveReason
	}
	return s.decide(ctx, ledger.ReviewDecision{ReviewID: id, Approve: true, Actor: actor, Reason: reason})
}

// Reject refuses a flagged review or takes back a spot-checked one; a reason is required.
func (s *Service) Reject(ctx context.Context, id, actor, reason string) (ledger.ReviewDecided, error) {
	return s.decide(ctx, ledger.ReviewDecision{ReviewID: id, Actor: actor, Reason: reason})
}

func (s *Service) decide(ctx context.Context, d ledger.ReviewDecision) (ledger.ReviewDecided, error) {
	if e := audit.ValidReason(d.Reason); e != nil {
		return ledger.ReviewDecided{}, e
	}
	d.Reason = strings.TrimSpace(d.Reason)
	// Read before the transaction, as the event path reads its switches.
	paused, err := s.led.ReviewPaused(ctx)
	if err != nil {
		return ledger.ReviewDecided{}, err
	}
	d.Paused = paused
	var out ledger.ReviewDecided
	err = s.repo.InTx(ctx, func(tx Tx) error {
		var err error
		if out, err = tx.Decide(ctx, d); err != nil {
			return err
		}
		action := ActionRejected
		if d.Approve {
			action = ActionApproved
		}
		return tx.Audit(ctx, audit.Entry{
			Actor: d.Actor, Action: action, SubjectType: subjectType, SubjectID: d.ReviewID, Reason: d.Reason,
			Before: snapshot(out.Before, out.Queue), After: snapshot(out.After, out.Queue), At: s.now().UTC(),
		})
	})
	return out, err
}

// auditView is what the audit row keeps of a review: its state, not its content (there is none).
type auditView struct {
	Queue     string `json:"queue"`
	Status    string `json:"status"`
	Outcome   string `json:"outcome"`
	UserID    string `json:"user_id"`
	Points    int    `json:"points"`
	Paid      int    `json:"paid"`
	TakenBack int    `json:"taken_back"`
	EntryID   *int64 `json:"entry_id,omitempty"`
}

func snapshot(r ledger.Review, queue string) auditView {
	return auditView{Queue: queue, Status: r.Status, Outcome: r.Outcome, UserID: r.UserID, Points: r.Points,
		Paid: r.Paid, TakenBack: r.TakenBack, EntryID: r.EntryID}
}
