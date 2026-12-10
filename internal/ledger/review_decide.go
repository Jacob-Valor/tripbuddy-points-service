package ledger

import (
	"context"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Error codes of the staff review queue (intent 0050).
const (
	CodeReviewNotFound   = "REVIEW_NOT_FOUND"
	CodeReviewNotInQueue = "REVIEW_NOT_IN_QUEUE"
	CodeEarnPaused       = "EARN_PAUSED"
)

// List page sizes of the review queue; the contract's `limit` maximum says the same.
const (
	DefaultReviewLimit = 50
	MaxReviewLimit     = 200
)

// ReviewDecision is one staff decision on a queue item. Paused is whether review earning was
// switched off when the request came in (Service.ReviewPaused, read before the transaction).
type ReviewDecision struct {
	ReviewID string
	Approve  bool
	Actor    string
	Reason   string
	Paused   bool
}

// ReviewDecided is the decision as stored, with the review before and after it.
type ReviewDecided struct {
	Before     Review
	After      Review
	Queue      string // the queue the item was in
	Outcome    string // approved flagged: awarded or why nothing was paid; reject: taken_back or not_earned
	Amount     int    // points moved, signed
	WrittenOff int
}

// DecideReview applies a staff decision on a review queue item inside tx, which the caller (the
// review module's adapter) opened and in which it also writes the audit row. Lock order is the
// event path's: the user's wallet, then the review row.
//   - flagged, approve: refused if the user may not earn now (EarnRefusal); else the stored points,
//     re-clamped to what is left under the day's cap, paid as at receipt (Spec §1.3).
//   - flagged, reject: never paid.
//   - spot-check, approve: marked checked.
//   - spot-check, reject: the entry taken back whatever its lock (Spec §3.1, §4.4).
func (s *Service) DecideReview(ctx context.Context, tx Tx, d ReviewDecision) (ReviewDecided, error) {
	r, ok, err := tx.Review(ctx, d.ReviewID)
	if err != nil {
		return ReviewDecided{}, err
	}
	if !ok || r.Outcome == DecisionReviewDeleted {
		return ReviewDecided{}, apperr.New(apperr.NotFound, CodeReviewNotFound, "Review not found")
	}
	w, err := tx.LockWallet(ctx, r.UserID)
	if err != nil {
		return ReviewDecided{}, err
	}
	if r, _, err = tx.LockReview(ctx, d.ReviewID); err != nil {
		return ReviewDecided{}, err
	}
	out := ReviewDecided{Before: r, Queue: r.Queue()}
	now := s.now().UTC()
	switch {
	case out.Queue == "":
		return ReviewDecided{}, apperr.New(apperr.Conflict, CodeReviewNotInQueue, "This review is not waiting in the review queue")
	case out.Queue == QueueFlagged && d.Approve:
		if d.Paused {
			return ReviewDecided{}, apperr.New(apperr.Conflict, CodeEarnPaused, "Review earning is switched off; approve it after the switch is on again")
		}
		if err := s.payFlagged(ctx, tx, w, &r, &out); err != nil {
			return ReviewDecided{}, err
		}
		r.Status = ReviewApproved
	case out.Queue == QueueFlagged:
		r.Status, out.Outcome = ReviewRejected, OutcomeNotEarned
	case d.Approve:
		r.SpotCheckedAt = &now
	default:
		tb, err := s.takeBackReview(ctx, tx, &r, now, false, ReasonReviewRejected)
		if err != nil {
			return ReviewDecided{}, err
		}
		r.Status, r.SpotCheckedAt = ReviewRejected, &now
		out.Outcome, out.Amount, out.WrittenOff = tb.outcome, tb.amount, tb.writtenOff
	}
	r.DecidedBy, r.DecidedAt, r.DecisionReason = d.Actor, &now, d.Reason
	if err := tx.UpdateReview(ctx, r); err != nil {
		return ReviewDecided{}, err
	}
	out.After = r
	return out, nil
}

// payFlagged pays an approved flagged review: refused when the author may not earn now
// (EarnRefusal: ban, eligibility, deletion, age on the written day, test group), else the stored
// points clamped to the room left on the review's written day.
func (s *Service) payFlagged(ctx context.Context, tx Tx, w Wallet, r *Review, out *ReviewDecided) error {
	refused, err := s.EarnRefusal(ctx, tx, EarnCheck{UserID: r.UserID, Day: r.ActionDay, MinAge: earn.AgePoints, Wallet: w, Now: s.now().UTC()})
	if err != nil {
		return err
	}
	if refused != "" {
		r.Outcome, out.Outcome = refused, refused
		return nil
	}
	earned, err := tx.SumCountingEarnOnDay(ctx, r.UserID, r.ActionDay, s.settings.CountingCategories)
	if err != nil {
		return err
	}
	amount := min(r.Points, max(s.settings.DailyCap-earned, 0))
	if amount == 0 {
		r.Outcome, out.Outcome = earn.OutcomeDailyCapReached, earn.OutcomeDailyCapReached
		return nil
	}
	posted, err := s.PostEntry(ctx, tx, s.reviewEarn(*r, amount, "", ""))
	if err != nil {
		return err
	}
	if posted.Duplicate {
		return apperr.New(apperr.Conflict, CodeReviewNotInQueue, "This review was already paid")
	}
	r.EntryID, r.Paid, r.Outcome = &posted.Entry.ID, posted.Amount, earn.OutcomeAwarded
	out.Outcome, out.Amount = earn.OutcomeAwarded, posted.Amount
	return nil
}

// ReviewFilter selects queue items: Kind "" for both queues, else QueueFlagged or QueueSpotCheck.
type ReviewFilter struct {
	Kind  string
	Limit int
}

// ReviewQueueQuery is what the queue read needs: the filter and the due rule (Review.Due) it sorts by.
type ReviewQueueQuery struct {
	Kind                               string
	Limit                              int
	FlaggedDueAfter, SpotCheckDueAfter time.Duration
}

// Reviews lists the staff review queue, earliest due first (Review.Due), with DueAt and Overdue.
func (s *Service) Reviews(ctx context.Context, f ReviewFilter) ([]Review, error) {
	if f.Kind != "" && f.Kind != QueueFlagged && f.Kind != QueueSpotCheck {
		return nil, apperr.Validation("kind must be flagged or spot_check")
	}
	switch {
	case f.Limit == 0:
		f.Limit = DefaultReviewLimit
	case f.Limit < 0:
		return nil, apperr.Validation("limit must be between 1 and 200")
	case f.Limit > MaxReviewLimit:
		f.Limit = MaxReviewLimit
	}
	var out []Review
	err := s.repo.InSnapshot(ctx, func(r Reader) error {
		var err error
		out, err = r.ReviewQueue(ctx, ReviewQueueQuery{Kind: f.Kind, Limit: f.Limit,
			FlaggedDueAfter: s.settings.Review.FlaggedDueAfter, SpotCheckDueAfter: s.settings.Review.SpotCheckDueAfter})
		return err
	})
	if out == nil {
		out = []Review{}
	}
	now := s.now()
	for i := range out {
		out[i] = out[i].WithDue(s.settings.Review, now)
	}
	return out, err
}

// ReviewByID reads one review (any status); a tombstone or an unknown id is REVIEW_NOT_FOUND.
func (s *Service) ReviewByID(ctx context.Context, id string) (Review, error) {
	var (
		r  Review
		ok bool
	)
	err := s.repo.InSnapshot(ctx, func(rd Reader) error {
		var err error
		r, ok, err = rd.Review(ctx, id)
		return err
	})
	if err != nil {
		return Review{}, err
	}
	if !ok || r.Outcome == DecisionReviewDeleted {
		return Review{}, apperr.New(apperr.NotFound, CodeReviewNotFound, "Review not found")
	}
	return r.WithDue(s.settings.Review, s.now()), nil
}
