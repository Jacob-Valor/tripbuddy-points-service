package creatorcash

import (
	"context"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Post is a creator_posts row: the fixed facts of a post and its once-decided eligibility (req. 7).
type Post struct {
	PostID             string
	UserID             string
	Metric             string
	PostedAt           time.Time
	Eligible           bool
	EligibilityBasis   string
	EligibilityVersion int64 // 0 when no snapshot was in force
}

// Eligibility is 0041's answer (creator.EligibleOn) for the Lao day of posted_at, as the adapter
// reads it: basis founding, target or none, and the snapshot's version (0 when none).
type Eligibility struct {
	Eligible bool
	Basis    string
	Version  int64
}

// Day is one decided post day as it is stored (creator_post_days, plus its post_day row).
type Day struct {
	PostID, UserID, Metric string
	EarnDay                time.Time
	Outcome                string
	Rate                   Rate
	Quantity               int64
	// AmountLAK is the post_day amount: floor(Quantity × Rate) for a counted day, else 0. A row is
	// written only when it is > 0 (the post_day sign CHECK).
	AmountLAK int64
	EventID   string
	CreatedAt time.Time
}

// ViewsTx is the event transaction as the views rule needs it; creatorcash/pgrepo implements it.
// Lock order (req. 17): the month lock (shared) and then the creators row, both after the ledger's
// inbound_events row.
type ViewsTx interface {
	LockMonthShared(ctx context.Context, month time.Time) error
	// LockCreator locks the user's creators row; false when there is none (nothing is inserted).
	LockCreator(ctx context.Context, userID string) (bool, error)
	Post(ctx context.Context, postID string) (Post, bool, error)
	// Count is the quantity stored for this revision.
	Count(ctx context.Context, postID string, day time.Time, revision int64) (int64, bool, error)
	MonthClosed(ctx context.Context, month time.Time) (bool, error)
	DayDecided(ctx context.Context, postID string, day time.Time) (bool, error)
	MaxRevision(ctx context.Context, postID string, day time.Time) (int64, error)
	// EligibleOn is 0041's EligibleOn over the snapshot in force on day.
	EligibleOn(ctx context.Context, userID string, day time.Time) (Eligibility, error)
	UserBanned(ctx context.Context, userID string) (bool, error)
	InsertPost(ctx context.Context, p Post, eventID string, at time.Time) error
	InsertCount(ctx context.Context, postID string, day time.Time, revision, quantity int64, eventID string, at time.Time) error
	// InsertDay stores the decision and, when AmountLAK > 0, its post_day row.
	InsertDay(ctx context.Context, d Day) error
}

// Result is what the event answers: the outcome and the post_day amount in LAK (0 when none).
type Result struct {
	Outcome   string
	AmountLAK int64
}

// Views applies creator.views_qualified with the rates the binary was started with.
type Views struct {
	rates Rates
}

func NewViews(r Rates) *Views { return &Views{rates: r} }

// Apply runs one count inside the event transaction (req. 3-10, 17). paused is the creator.earn
// switch, read before the transaction.
func (s *Views) Apply(ctx context.Context, tx ViewsTx, eventID string, receivedAt time.Time, paused bool, data []byte) (Result, error) {
	v, err := Validate(data, receivedAt)
	if err != nil {
		return Result{}, err
	}
	month := MonthOf(v.EarnDay)
	if err := tx.LockMonthShared(ctx, month); err != nil {
		return Result{}, err
	}
	if _, err := tx.LockCreator(ctx, v.UserID); err != nil {
		return Result{}, err
	}
	post, known, err := tx.Post(ctx, v.PostID)
	if err != nil {
		return Result{}, err
	}
	if known && (post.UserID != v.UserID || post.Metric != v.Metric || !post.PostedAt.Equal(v.PostedAt)) {
		return Result{}, apperr.Validation("data.user_id, data.metric and data.posted_at must match the post's first count")
	}
	q, stored, err := tx.Count(ctx, v.PostID, v.EarnDay, v.Revision)
	if err != nil {
		return Result{}, err
	}
	if stored {
		if q != v.Quantity {
			return Result{}, apperr.Validation("data.revision is already stored with a different quantity")
		}
		return Result{Outcome: OutcomeAlreadyProcessed}, nil
	}
	closed, err := tx.MonthClosed(ctx, month)
	if err != nil || closed {
		return Result{Outcome: OutcomeMonthClosed}, err
	}
	now := receivedAt.UTC()
	decided, err := tx.DayDecided(ctx, v.PostID, v.EarnDay)
	if err != nil {
		return Result{}, err
	}
	if decided {
		top, err := tx.MaxRevision(ctx, v.PostID, v.EarnDay)
		if err != nil {
			return Result{}, err
		}
		res := Result{Outcome: OutcomeStaleRevision}
		if v.Revision > top {
			res.Outcome = OutcomeRevised
		}
		return res, tx.InsertCount(ctx, v.PostID, v.EarnDay, v.Revision, v.Quantity, eventID, now)
	}
	if !known {
		e, err := tx.EligibleOn(ctx, v.UserID, earn.LaoDay(v.PostedAt))
		if err != nil {
			return Result{}, err
		}
		post = Post{PostID: v.PostID, UserID: v.UserID, Metric: v.Metric, PostedAt: v.PostedAt,
			Eligible: e.Eligible, EligibilityBasis: e.Basis, EligibilityVersion: e.Version}
		if err := tx.InsertPost(ctx, post, eventID, now); err != nil {
			return Result{}, err
		}
	}
	if err := tx.InsertCount(ctx, v.PostID, v.EarnDay, v.Revision, v.Quantity, eventID, now); err != nil {
		return Result{}, err
	}
	banned := false
	if !paused {
		if banned, err = tx.UserBanned(ctx, v.UserID); err != nil {
			return Result{}, err
		}
	}
	outcome := Decide(paused, banned, post.Eligible, InWindow(v.EarnDay, v.PostedAt))
	rate := s.rates.For(v.Metric)
	var amount int64
	if outcome == OutcomeCounted {
		amount = Amount(v.Quantity, rate)
	}
	err = tx.InsertDay(ctx, Day{PostID: v.PostID, UserID: v.UserID, Metric: v.Metric, EarnDay: v.EarnDay, Outcome: outcome,
		Rate: rate, Quantity: v.Quantity, AmountLAK: amount, EventID: eventID, CreatedAt: now})
	return Result{Outcome: outcome, AmountLAK: amount}, err
}

// Decide is the first outcome that applies to a day's first count (req. 4.4).
func Decide(paused, banned, eligible, inWindow bool) string {
	switch {
	case paused:
		return OutcomePaused
	case banned:
		return OutcomeUserBanned
	case !eligible:
		return OutcomeNotEligible
	case !inWindow:
		return OutcomeOutsideWindow
	}
	return OutcomeCounted
}
