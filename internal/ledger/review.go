package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const (
	EventReviewCreated = "review.created"
	EventReviewDeleted = "review.deleted"

	SourceReview         = "review"
	ReasonReview         = "Review"
	ReasonReel           = "Reel"
	ReasonReviewDeleted  = "ReviewDeleted"
	ReasonReviewRejected = "ReviewRejected"

	// DecisionReviewDeleted is the outcome of a tombstone: a review.deleted processed before its
	// review.created, so the late review.created earns nothing (already_processed).
	DecisionReviewDeleted = "review_deleted"
)

// Review statuses (the reviews.status CHECK says the same).
const (
	ReviewRefused  = "refused"  // decided without points
	ReviewFlagged  = "flagged"  // the automatic check flagged it: waits for staff
	ReviewApproved = "approved" // paid (or approved with nothing to pay); spot-checked when sampled
	ReviewRejected = "rejected" // staff rejected it: never paid, or taken back
	ReviewDeleted  = "deleted"  // the user deleted it
)

// ReviewOutcomes are the outcomes a reviews row can hold (the reviews.outcome CHECK says the same).
var ReviewOutcomes = []string{
	earn.OutcomePaused, earn.OutcomeUserBanned, earn.OutcomeNotEligible, earn.OutcomeDeletionPending, earn.OutcomeUnderAge,
	earn.OutcomeAgeUnknown, earn.OutcomeTestGroup, earn.OutcomePhoneUnverified, earn.OutcomeOwnVenue,
	earn.OutcomePlaceReviewLimit, earn.OutcomeDailyReviewLimit, earn.OutcomeDailyCapReached, earn.OutcomeAwarded,
	earn.OutcomeHeldForReview, DecisionReviewDeleted,
}

// ReviewStatuses lists them in the contract's order (admin.openapi.json ReviewStatus).
var ReviewStatuses = []string{ReviewRefused, ReviewFlagged, ReviewApproved, ReviewRejected, ReviewDeleted}

// Queue kinds of the staff review queue.
const (
	QueueFlagged   = "flagged"
	QueueSpotCheck = "spot_check"
)

// ReviewQueues lists them in the contract's order (admin.openapi.json ReviewQueue).
var ReviewQueues = []string{QueueFlagged, QueueSpotCheck}

// Review is one reviews row: the decision, the automatic check and the queue state.
type Review struct {
	ReviewID       string     `json:"review_id"`
	UserID         string     `json:"user_id"`
	PlaceID        string     `json:"place_id,omitempty"`
	VendorID       string     `json:"vendor_id,omitempty"`
	WrittenAt      time.Time  `json:"written_at"`
	ActionDay      time.Time  `json:"-"`
	Stars          int        `json:"stars"`
	TextLength     int        `json:"text_length"`
	TextSHA256     string     `json:"-"`
	PhotoCount     int        `json:"photo_count"`
	VideoCount     int        `json:"video_count"`
	Visited        bool       `json:"visited"`
	Qualified      bool       `json:"qualified"`
	Points         int        `json:"points"`
	Outcome        string     `json:"outcome"`
	Status         string     `json:"status"`
	Flags          []string   `json:"flags"`
	SpotCheck      bool       `json:"spot_check"`
	SpotCheckedAt  *time.Time `json:"spot_checked_at,omitempty"`
	QueuedAt       *time.Time `json:"queued_at,omitempty"`
	EntryID        *int64     `json:"entry_id,omitempty"`
	Paid           int        `json:"paid"`
	TakenBack      int        `json:"taken_back"`
	WrittenOff     int        `json:"written_off"`
	DecidedBy      string     `json:"decided_by,omitempty"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	DecisionReason string     `json:"decision_reason,omitempty"`
	// DueAt and Overdue are computed when the review is read (WithDue), never stored: when a queue
	// item is due for a staff decision and whether that time has passed. DueAt is nil out of the queue.
	DueAt   *time.Time `json:"due_at,omitempty"`
	Overdue bool       `json:"overdue"`
	EventID string     `json:"-"`
	// Media are the file hashes of the event; written to review_media with the row, never read back.
	Media []string `json:"-"`
}

// Queue is the staff queue the review waits in, "" when it waits in none.
func (r Review) Queue() string {
	switch {
	case r.Status == ReviewFlagged:
		return QueueFlagged
	case r.Status == ReviewApproved && r.SpotCheck && r.SpotCheckedAt == nil:
		return QueueSpotCheck
	}
	return ""
}

// Due is when a queue item is due for a staff decision (Spec §4.4): a flagged review FlaggedDueAfter
// after it was queued (past it, escalated), a spot-check item SpotCheckDueAfter after the review was
// written (so a rejection still hits locked points). Nil when the review waits in no queue.
func (r Review) Due(s earn.ReviewSettings) *time.Time {
	var due time.Time
	switch r.Queue() {
	case QueueFlagged:
		if r.QueuedAt == nil {
			return nil
		}
		due = r.QueuedAt.Add(s.FlaggedDueAfter)
	case QueueSpotCheck:
		due = r.WrittenAt.Add(s.SpotCheckDueAfter)
	default:
		return nil
	}
	return &due
}

// WithDue sets DueAt and Overdue at now: overdue once now is after the due time (the monitor's
// review_escalated and review_spotcheck_late use the same strict "more than").
func (r Review) WithDue(s earn.ReviewSettings, now time.Time) Review {
	r.DueAt = r.Due(s)
	r.Overdue = r.DueAt != nil && now.After(*r.DueAt)
	return r
}

// ReviewTx is what the review rules read and write inside the event or staff transaction.
type ReviewTx interface {
	// Review reads a review row; LockReview also locks it (after the wallet: lock order wallet → review).
	Review(ctx context.Context, reviewID string) (Review, bool, error)
	LockReview(ctx context.Context, reviewID string) (Review, bool, error)
	// InsertReview stores a new row and its media hashes.
	InsertReview(ctx context.Context, r Review) error
	// UpdateReview stores the status, outcome, payment and decision fields of r.
	UpdateReview(ctx context.Context, r Review) error
	// ReviewSlots counts the user's qualified reviews on day and reports a qualified review of
	// placeID written inside (from, to).
	ReviewSlots(ctx context.Context, userID string, day time.Time, placeID string, from, to time.Time) (onDay int, placeReviewed bool, err error)
	// ReviewTextUsed reports another review with this text hash written inside (from, to).
	ReviewTextUsed(ctx context.Context, reviewID, textSHA256 string, from, to time.Time) (bool, error)
	// ReviewMediaUsed reports one of hashes in another review of the same user.
	ReviewMediaUsed(ctx context.Context, userID, reviewID string, hashes []string) (bool, error)
	// ActiveVendorStaff reports an active vendor_staff row (Spec §4.1).
	ActiveVendorStaff(ctx context.Context, vendorID, userID string) (bool, error)
}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// reviewPauseKeys are the kill switches that pause review earning: the review rule and the
// category it pays.
var reviewPauseKeys = []string{earn.RuleSwitchKey(earn.RuleReview), earn.CategorySwitchKey(earn.CategoryCreate)}

// ReviewPaused reports whether review earning is switched off now (a staff approval refuses then).
func (s *Service) ReviewPaused(ctx context.Context) (bool, error) {
	off, err := s.switches.Off(ctx, reviewPauseKeys...)
	return len(off) > 0, err
}

func (s *Service) prepareReview(ctx context.Context, ev Event) (applyFn, error) {
	var c earn.ReviewCreated
	if err := json.Unmarshal(ev.Data, &c); err != nil {
		return nil, apperr.Validation("data is not a valid review.created payload")
	}
	if err := s.validReview(c); err != nil {
		return nil, err
	}
	// Read before the transaction: a switch applies to events received after its change commits.
	paused, err := s.ReviewPaused(ctx)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) { return s.applyReview(ctx, tx, ev, c, paused) }, nil
}

func (s *Service) validReview(c earn.ReviewCreated) error {
	switch {
	case c.ReviewID == "" || c.UserID == "" || c.PlaceID == "":
		return apperr.Validation("data.review_id, data.user_id and data.place_id are required")
	case c.Stars < 1 || c.Stars > 5:
		return apperr.Validation("data.stars must be between 1 and 5")
	case c.TextLength < 0:
		return apperr.Validation("data.text_length must be >= 0")
	case c.TextSHA256 != "" && !sha256Hex.MatchString(c.TextSHA256):
		return apperr.Validation("data.text_sha256 must be 64 lowercase hex characters")
	case len(c.PhoneID) > MaxIDLen || len(c.DeviceID) > MaxIDLen:
		return apperr.Validation(fmt.Sprintf("data.phone_id and data.device_id must be at most %d bytes", MaxIDLen))
	}
	for _, list := range [][]string{c.PhotoSHA256, c.VideoSHA256} {
		if len(list) > s.settings.Review.MaxMedia {
			return apperr.Validation(fmt.Sprintf("data.photo_sha256 and data.video_sha256 hold at most %d hashes each", s.settings.Review.MaxMedia))
		}
		for _, h := range list {
			if !sha256Hex.MatchString(h) {
				return apperr.Validation("data.photo_sha256 and data.video_sha256 hold 64 lowercase hex characters each")
			}
		}
	}
	return nil
}

// applyReview decides one review under the user's wallet lock (Spec §1.3): refusals as posts,
// then the review rules, then the automatic check. An unflagged qualified review is paid at once,
// locked until written_at + [7 days]; a flagged one waits for staff.
func (s *Service) applyReview(ctx context.Context, tx Tx, ev Event, c earn.ReviewCreated, paused bool) (EventResult, error) {
	written := ev.OccurredAt.UTC()
	day := earn.LaoDay(written)
	res := EventResult{EventID: ev.EventID, Type: ev.Type, ActionDay: day.Format(time.DateOnly), RuleKey: earn.ReviewRuleKey(c.ReviewID, c.UserID)}

	w, err := tx.LockWallet(ctx, c.UserID)
	if err != nil {
		return res, err
	}
	decided, err := reviewDecided(ctx, tx, c)
	if err != nil {
		return res, err
	}
	if decided { // by an earlier event (or deleted first): edits earn nothing extra (Spec §1.3)
		res.Outcome = earn.OutcomeAlreadyProcessed
		return res, s.complete(ctx, tx, res)
	}
	r := newReview(ev, c, written, day)
	if err := s.judgeReview(ctx, tx, c, w, paused, &r); err != nil {
		return res, err
	}
	if r.Status == ReviewApproved {
		booked, err := s.payReview(ctx, tx, c, &r, &res)
		if err != nil {
			return res, err
		}
		if booked { // the entry predates the reviews row
			res.Outcome = earn.OutcomeAlreadyProcessed
			return res, s.complete(ctx, tx, res)
		}
	}
	res.Outcome = r.Outcome
	if err := tx.InsertReview(ctx, r); err != nil {
		return res, err
	}
	return res, s.complete(ctx, tx, res)
}

// reviewDecided reports a reviews row for the review already; one of another user is refused.
func reviewDecided(ctx context.Context, tx Tx, c earn.ReviewCreated) (bool, error) {
	prior, ok, err := tx.Review(ctx, c.ReviewID)
	if err != nil || !ok {
		return false, err
	}
	if prior.UserID != c.UserID {
		return false, apperr.Validation("data.review_id belongs to another user")
	}
	return true, nil
}

// newReview is the undecided reviews row of the event, its media hashes sorted and deduplicated.
func newReview(ev Event, c earn.ReviewCreated, written, day time.Time) Review {
	media := slices.Concat(c.PhotoSHA256, c.VideoSHA256)
	slices.Sort(media)
	media = slices.Compact(media)
	return Review{
		ReviewID: c.ReviewID, UserID: c.UserID, PlaceID: c.PlaceID, VendorID: c.VendorID, WrittenAt: written, ActionDay: day,
		Stars: c.Stars, TextLength: c.TextLength, TextSHA256: c.TextSHA256, PhotoCount: len(c.PhotoSHA256),
		VideoCount: len(c.VideoSHA256), Visited: c.Visited, Status: ReviewRefused, Flags: []string{}, EventID: ev.EventID, Media: media,
	}
}

// judgeReview fills r's decision: a kill switch or the author's state (EarnRefusal: ban,
// eligibility, deletion, age, test group) refuses the review as it refuses a post; otherwise the
// review rules and the automatic check decide.
func (s *Service) judgeReview(ctx context.Context, tx Tx, c earn.ReviewCreated, w Wallet, paused bool, r *Review) error {
	var err error
	r.Outcome, err = s.EarnRefusal(ctx, tx, EarnCheck{UserID: c.UserID, Paused: paused, Day: r.ActionDay, MinAge: earn.AgePoints, Wallet: w, Now: s.now().UTC()})
	if err != nil || r.Outcome != "" {
		return err
	}
	return s.decideReview(ctx, tx, c, r)
}

// payReview posts an approved review's earn into r and res and samples it for the spot check.
// booked reports an entry that predates the reviews row: nothing is filled then.
func (s *Service) payReview(ctx context.Context, tx Tx, c earn.ReviewCreated, r *Review, res *EventResult) (booked bool, err error) {
	posted, err := s.PostEntry(ctx, tx, s.reviewEarn(*r, r.Points, c.PhoneID, c.DeviceID))
	if err != nil || posted.Duplicate {
		return posted.Duplicate, err
	}
	r.EntryID, r.Paid = &posted.Entry.ID, posted.Amount
	res.EntryID, res.Amount = r.EntryID, posted.Amount
	if s.settings.Review.SpotCheck(r.ReviewID) {
		now := s.now().UTC()
		r.SpotCheck, r.QueuedAt = true, &now
	}
	return false, nil
}

// decideReview runs the review rules and the automatic check, filling r's decision.
func (s *Service) decideReview(ctx context.Context, tx Tx, c earn.ReviewCreated, r *Review) error {
	rs := s.settings.Review
	var st earn.ReviewState
	var err error
	if c.VendorID != "" {
		if st.OwnVenue, err = tx.ActiveVendorStaff(ctx, c.VendorID, c.UserID); err != nil {
			return err
		}
	}
	if st.ReviewsOnDay, st.PlaceReviewed, err = tx.ReviewSlots(ctx, c.UserID, r.ActionDay, c.PlaceID,
		r.WrittenAt.Add(-rs.PlaceWindow), r.WrittenAt.Add(rs.PlaceWindow)); err != nil {
		return err
	}
	if st.EarnedCounting, err = tx.SumCountingEarnOnDay(ctx, c.UserID, r.ActionDay, s.settings.CountingCategories); err != nil {
		return err
	}
	dec := s.settings.DecideReview(c, st)
	r.Outcome, r.Qualified, r.Points = dec.Outcome, dec.Qualified, dec.Amount
	if !dec.Qualified {
		return nil
	}
	if c.TextSHA256 != "" && c.TextLength >= rs.MinTextLength {
		dup, err := tx.ReviewTextUsed(ctx, c.ReviewID, c.TextSHA256, r.WrittenAt.Add(-rs.DuplicateTextWindow), r.WrittenAt.Add(rs.DuplicateTextWindow))
		if err != nil {
			return err
		}
		if dup {
			r.Flags = append(r.Flags, earn.FlagDuplicateText)
		}
	}
	if len(r.Media) > 0 {
		reused, err := tx.ReviewMediaUsed(ctx, c.UserID, c.ReviewID, r.Media)
		if err != nil {
			return err
		}
		if reused {
			r.Flags = append(r.Flags, earn.FlagPhotoReused)
		}
	}
	if len(r.Flags) > 0 {
		now := s.now().UTC()
		r.Status, r.Outcome, r.QueuedAt = ReviewFlagged, earn.OutcomeHeldForReview, &now
		return nil
	}
	r.Status = ReviewApproved
	return nil
}

// reviewEarn is a review's earn entry: category create, its written day, locked until written_at +
// [7 days] (Spec B.1 "reviews: written_at + 7 × 24 h").
func (s *Service) reviewEarn(r Review, amount int, phoneID, deviceID string) NewEntry {
	spendable := r.WrittenAt.Add(s.settings.Review.Lock)
	return NewEntry{
		UserID: r.UserID, Type: TypeEarn, Category: earn.CategoryCreate, Amount: amount,
		RuleKey: earn.ReviewRuleKey(r.ReviewID, r.UserID), ActionDay: r.ActionDay, FundedBy: FundedTripbuddy,
		SpendableAfter: &spendable, Reason: ReasonReview, SourceType: SourceReview, SourceID: r.ReviewID,
		PhoneID: phoneID, DeviceID: deviceID,
	}
}
