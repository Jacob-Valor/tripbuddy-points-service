package earn

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"time"
)

// RuleReview is the earn rule of review.created (intent 0050); its kill switch is
// RuleSwitchKey(RuleReview).
const RuleReview = "review"

// Post kinds of post.created (intent 0050): a reel is a post with the same rules.
const (
	KindPost = "post"
	KindReel = "reel"
)

// Review outcomes (intent 0050), next to the shared ones (awarded, already_processed, paused,
// user_banned, not_eligible, phone_unverified, daily_cap_reached).
const (
	// OutcomeOwnVenue: the reviewer is active staff of the reviewed place's vendor (Spec §4.1).
	OutcomeOwnVenue = "own_venue"
	// OutcomePlaceReviewLimit: a qualified review of the same place within ReviewPlaceWindow.
	OutcomePlaceReviewLimit = "place_review_limit"
	// OutcomeDailyReviewLimit: ReviewsPerDay qualified reviews already on the Lao day.
	OutcomeDailyReviewLimit = "daily_review_limit"
	// OutcomeHeldForReview: the automatic check flagged it; staff decide (Spec §1.3, §4.4).
	OutcomeHeldForReview = "held_for_review"
)

// Flags of the automatic review check (the reviews.flags CHECK says the same).
const (
	FlagDuplicateText = "duplicate_text"
	FlagPhotoReused   = "photo_reused"
)

// ReviewFlags lists the flags in the contract's order (admin.openapi.json ReviewFlag).
var ReviewFlags = []string{FlagDuplicateText, FlagPhotoReused}

// ReviewSettings are Spec Appendix A "Earn · Create" review values.
type ReviewSettings struct {
	StarsPoints, TextPoints, MediaPoints, VisitedPoints int
	MinTextLength                                       int // characters for TextPoints
	MinPhotos                                           int // photos for MediaPoints (or one video)
	PerDay                                              int // reviews with points per Lao day
	PlaceWindow                                         time.Duration
	Lock                                                time.Duration // from writing (Spec B.1)
	DuplicateTextWindow                                 time.Duration
	SpotCheckPercent                                    int
	// FlaggedDueAfter: a flagged review is due for a staff decision this long after it was queued;
	// past it the item is escalated (Spec §4.4 "If items wait > 48 h … the rest are escalated").
	FlaggedDueAfter time.Duration
	// SpotCheckDueAfter: a spot-check item is due this long after the review was written, so a
	// rejection still hits locked points (Spec §4.4 "within [5] days of writing"; Lock is 7 days).
	SpotCheckDueAfter time.Duration
	// MaxMedia caps each hash list of one event.
	MaxMedia int
}

// DefaultReview is Spec Appendix A.
var DefaultReview = ReviewSettings{
	StarsPoints: 5, TextPoints: 10, MediaPoints: 15, VisitedPoints: 10,
	MinTextLength: 30, MinPhotos: 4, PerDay: 3,
	PlaceWindow: 30 * 24 * time.Hour, Lock: 7 * 24 * time.Hour, DuplicateTextWindow: 30 * 24 * time.Hour,
	SpotCheckPercent: 10, FlaggedDueAfter: 48 * time.Hour, SpotCheckDueAfter: 5 * 24 * time.Hour, MaxMedia: 20,
}

// ReviewCreated is the data of a review.created event. The backend sends hashes, never content.
type ReviewCreated struct {
	ReviewID      string   `json:"review_id"`
	UserID        string   `json:"user_id"`
	PlaceID       string   `json:"place_id"`
	VendorID      string   `json:"vendor_id,omitempty"`
	PhoneVerified bool     `json:"phone_verified"`
	Stars         int      `json:"stars"`
	TextLength    int      `json:"text_length"`
	TextSHA256    string   `json:"text_sha256,omitempty"`
	PhotoSHA256   []string `json:"photo_sha256"`
	VideoSHA256   []string `json:"video_sha256"`
	Visited       bool     `json:"visited"`
	PhoneID       string   `json:"phone_id,omitempty"`
	DeviceID      string   `json:"device_id,omitempty"`
}

// ReviewState is what the ledger already holds for the review's user, place and Lao day.
type ReviewState struct {
	OwnVenue       bool // active vendor_staff of the place's vendor
	PlaceReviewed  bool // a qualified review of the place within PlaceWindow
	ReviewsOnDay   int  // qualified reviews already on the Lao day
	EarnedCounting int  // points already earned that day in counting categories
}

// ReviewDecision is the earn decision for one review before the automatic check.
type ReviewDecision struct {
	Qualified bool // holds a daily and a place slot
	Points    int  // what the review is worth (before the cap)
	Amount    int  // what it earns (after the cap)
	Outcome   string
}

// ReviewPoints is Spec §1.3: stars, text, 4 photos or a video, Visited.
func (r ReviewSettings) ReviewPoints(c ReviewCreated) int {
	p := r.StarsPoints
	if c.TextLength >= r.MinTextLength {
		p += r.TextPoints
	}
	if len(c.PhotoSHA256) >= r.MinPhotos || len(c.VideoSHA256) >= 1 {
		p += r.MediaPoints
	}
	if c.Visited {
		p += r.VisitedPoints
	}
	return p
}

// DecideReview applies Spec §1.3 and Business §3 Create/Review to a review, given what the user
// already holds. The kill switch, ban and eligibility are checked by the ledger before it.
func (s Settings) DecideReview(c ReviewCreated, st ReviewState) ReviewDecision {
	r := s.Review
	d := ReviewDecision{Points: r.ReviewPoints(c)}
	switch {
	case !c.PhoneVerified:
		d.Outcome = OutcomePhoneUnverified
	case st.OwnVenue:
		d.Outcome = OutcomeOwnVenue
	case st.PlaceReviewed:
		d.Outcome = OutcomePlaceReviewLimit
	case st.ReviewsOnDay >= r.PerDay:
		d.Outcome = OutcomeDailyReviewLimit
	default:
		d.Amount = min(d.Points, max(s.DailyCap-st.EarnedCounting, 0))
		if d.Amount == 0 {
			d.Outcome = OutcomeDailyCapReached
			return d
		}
		d.Qualified, d.Outcome = true, OutcomeAwarded
	}
	return d
}

// SpotCheck reports whether an approved review is in the staff spot-check sample (Spec §1.3
// [10%]): derived from the review id, so a retry or a replay always gives the same answer.
func (r ReviewSettings) SpotCheck(reviewID string) bool {
	sum := sha256.Sum256([]byte("spot:" + reviewID))
	return binary.BigEndian.Uint64(sum[:8])%100 < uint64(r.SpotCheckPercent) //nolint:gosec // percent is 0..100
}

// ReviewRuleKey is the B.1 rule_key of a review's earn entry.
func ReviewRuleKey(reviewID, userID string) string {
	return fmt.Sprintf("review:%s:earn:%s:1", reviewID, userID)
}

// ReviewTakeBackRuleKey is the rule_key of the one take-back of a review (deleted or rejected).
func ReviewTakeBackRuleKey(reviewID, userID string) string {
	return fmt.Sprintf("review:%s:take_back:%s:1", reviewID, userID)
}
