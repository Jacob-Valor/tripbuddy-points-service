package earn

import (
	"fmt"
	"time"
)

// Lao is Asia/Vientiane: fixed UTC+7, no DST. A fixed zone avoids depending on tzdata in the image.
var Lao = time.FixedZone("Asia/Vientiane", 7*60*60)

// LaoDay returns the Lao calendar date of t as midnight UTC of that date.
func LaoDay(t time.Time) time.Time {
	y, m, d := t.In(Lao).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// LaoMidnight returns the first instant of t's Lao day.
func LaoMidnight(t time.Time) time.Time {
	y, m, d := t.In(Lao).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, Lao)
}

// LaoMonthBounds returns the first instant of the Lao month named by month's year and month, and
// the first instant of the next one.
func LaoMonthBounds(month time.Time) (start, end time.Time) {
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, Lao)
	return first.UTC(), first.AddDate(0, 1, 0).UTC()
}

// PreviousLaoMonth is the Lao month before the one now falls in, as a UTC date.
func PreviousLaoMonth(now time.Time) time.Time {
	y, m, _ := now.In(Lao).Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
}

// PostCreated is the data of a post.created event.
type PostCreated struct {
	PostID        string `json:"post_id"`
	UserID        string `json:"user_id"`
	PlaceTagged   bool   `json:"place_tagged"`
	NewMediaCount int    `json:"new_media_count"`
	CaptionLength int    `json:"caption_length"`
	PhoneVerified bool   `json:"phone_verified"`
	// Kind is KindPost (also when empty) or KindReel: a reel is a post with the same rules; only
	// the entry's reason differs (intent 0050).
	Kind string `json:"kind,omitempty"`
	// Optional until the app sends them (Spec B.1 gap, draft 13); stored on the entry, not rules.
	PhoneID  string `json:"phone_id,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
}

// DayState is what the ledger already holds for the user's Lao day.
type DayState struct {
	QualifiedPostsBefore int // posts that qualified earlier this day, excluding this one
	EarnedCounting       int // points already earned today in counting categories
}

// Decision outcome codes.
const (
	OutcomeAwarded          = "awarded"
	OutcomePhoneUnverified  = "phone_unverified"
	OutcomeNoPlaceTag       = "no_place_tag"
	OutcomeNoNewMedia       = "no_new_media"
	OutcomeCaptionTooShort  = "caption_too_short"
	OutcomeDailyPostLimit   = "daily_post_limit"
	OutcomeDailyCapReached  = "daily_cap_reached"
	OutcomeAlreadyProcessed = "already_processed"
	// OutcomePaused: a kill switch (earn.rule.post or earn.category.create) was off; set by the ledger.
	OutcomePaused = "paused"
	// OutcomeUserBanned: the author is banned (user.banned, T4); set by the ledger after the
	// kill-switch check.
	OutcomeUserBanned = "user_banned"
	// OutcomeNotEligible: the author may not earn (user.earning_changed can_earn=false: staff
	// account, vendor or sponsor member; intent 0018); set by the ledger after the ban check.
	OutcomeNotEligible = "not_eligible"
)

// PostDecision is the earn decision for one post.
type PostDecision struct {
	Qualified      bool // counts as a qualified post of the day (even when it earns 0)
	Amount         int
	Outcome        string
	SpendableAfter time.Time // write time + PostLock (Spec B.1: created_at + 7d)
}

// PostRuleKey is the B.1 rule_key of a post's earn entry.
func PostRuleKey(postID, userID string) string {
	return fmt.Sprintf("post:%s:earn:%s:1", postID, userID)
}

// PostTakeBackRuleKey is the B.1 rule_key of the take-back of a deleted post's earn entry: one per
// post, so a second post.deleted takes nothing again.
func PostTakeBackRuleKey(postID, userID string) string {
	return fmt.Sprintf("post:%s:take_back:%s:1", postID, userID)
}

// DecidePost applies Business §3 Create/Post and Spec §1.2 to a post that is being written to the
// ledger at writtenAt, given what the user's Lao day already holds.
func (s Settings) DecidePost(p PostCreated, writtenAt time.Time, day DayState) PostDecision {
	d := PostDecision{SpendableAfter: writtenAt.Add(s.PostLock)}
	switch {
	case !p.PhoneVerified:
		d.Outcome = OutcomePhoneUnverified
		return d
	case !p.PlaceTagged:
		d.Outcome = OutcomeNoPlaceTag
		return d
	case p.NewMediaCount < 1:
		d.Outcome = OutcomeNoNewMedia
		return d
	case p.CaptionLength < s.MinCaptionLength:
		d.Outcome = OutcomeCaptionTooShort
		return d
	}
	d.Qualified = true
	n := day.QualifiedPostsBefore + 1
	points := 0
	for _, b := range s.PostBrackets {
		if n >= b.From && n <= b.To {
			points = b.Points
			break
		}
	}
	if points == 0 {
		d.Outcome = OutcomeDailyPostLimit
		return d
	}
	room := max(s.DailyCap-day.EarnedCounting, 0)
	d.Amount = min(points, room)
	if d.Amount == 0 {
		d.Outcome = OutcomeDailyCapReached
		return d
	}
	d.Outcome = OutcomeAwarded
	return d
}
