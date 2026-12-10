// Package creatorcash is creator pay from qualified views and clicks (intent 0042; later 0044's
// guarantee): creator.views_qualified validation, the rule order and the 60-day window, the rates
// and their config check, the month close math (cap, budget, hold) and the read views. Pure: no
// SQL or HTTP; storage goes through ports implemented in internal/creatorcash/pgrepo.
package creatorcash

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

const (
	// Metrics, fixed per post (00014's metric CHECK).
	MetricReel  = "reel_views_40s"
	MetricPhoto = "photo_clicks_10s"

	// Outcomes of creator.views_qualified (req. 4). The last five decide a day (creator_post_days).
	OutcomeAlreadyProcessed = "already_processed"
	OutcomeMonthClosed      = "month_closed"
	OutcomeRevised          = "revised"
	OutcomeStaleRevision    = "stale_revision"
	OutcomePaused           = "paused"
	OutcomeUserBanned       = "user_banned"
	OutcomeNotEligible      = "not_eligible"
	OutcomeOutsideWindow    = "outside_window"
	OutcomeCounted          = "counted"

	// SwitchKey stops new creator cash earning (req. 21); seeded off by migration 00030.
	SwitchKey = "creator.earn"

	// MaxPostIDLen bounds post_id in bytes, MaxQuantity a day's count (req. 2).
	MaxPostIDLen = 128
	MaxQuantity  = 1_000_000
	// WindowDays: day 1 is the Lao day of posted_at, the last paid day is day 60 (req. 8).
	WindowDays = 60

	// Kinds of creator_earnings (migration 00030, req. 22); this module writes post_day and
	// month_close here, the rest belong to 0043-0046.
	KindPostDay        = "post_day"
	KindMonthClose     = "month_close"
	KindHoldRelease    = "hold_release"
	KindGuaranteeTopup = "guarantee_topup"
)

// Metrics and DayOutcomes are the vocabularies the migration CHECKs repeat (db vocabulary test).
var (
	Metrics     = []string{MetricReel, MetricPhoto}
	DayOutcomes = []string{OutcomePaused, OutcomeUserBanned, OutcomeNotEligible, OutcomeOutsideWindow, OutcomeCounted}
	Outcomes    = append([]string{OutcomeAlreadyProcessed, OutcomeMonthClosed, OutcomeRevised, OutcomeStaleRevision}, DayOutcomes...)
	Kinds       = []string{KindPostDay, "migration", KindMonthClose, "payout", "fraud_deduction", "adjustment", KindHoldRelease, KindGuaranteeTopup, "to_points"}
)

// Count is the checked data of one creator.views_qualified (req. 1-2). EarnDay is the Lao date as
// midnight UTC.
type Count struct {
	PostID   string
	UserID   string
	Metric   string
	Quantity int64
	EarnDay  time.Time
	PostedAt time.Time
	Revision int64
}

type wireCount struct {
	PostID   *string          `json:"post_id"`
	UserID   *string          `json:"user_id"`
	Metric   *string          `json:"metric"`
	Quantity *json.RawMessage `json:"quantity"`
	EarnDay  *string          `json:"earn_day"`
	PostedAt *string          `json:"posted_at"`
	Revision *json.RawMessage `json:"revision"`
}

// Validate checks the data of a creator.views_qualified received at receivedAt (req. 2-3): a
// malformed payload or a field outside its rule is a 422 VALIDATION_ERROR. Unknown fields are
// ignored (forward compatible, as the other event schemas).
func Validate(data []byte, receivedAt time.Time) (Count, error) {
	var w wireCount
	if err := json.Unmarshal(data, &w); err != nil {
		return Count{}, invalid("data is not a valid creator.views_qualified payload")
	}
	var v Count
	switch {
	case w.PostID == nil || *w.PostID == "" || len(*w.PostID) > MaxPostIDLen:
		return Count{}, invalid("data.post_id is required, 1 to %d bytes", MaxPostIDLen)
	case w.UserID == nil || *w.UserID == "":
		return Count{}, invalid("data.user_id is required")
	case w.Metric == nil || (*w.Metric != MetricReel && *w.Metric != MetricPhoto):
		return Count{}, invalid("data.metric must be %s or %s", MetricReel, MetricPhoto)
	}
	v.PostID, v.UserID, v.Metric = *w.PostID, *w.UserID, *w.Metric
	q, ok := integer(w.Quantity)
	if !ok || q < 0 || q > MaxQuantity {
		return Count{}, invalid("data.quantity must be an integer from 0 to %d", MaxQuantity)
	}
	v.Quantity = q
	rev, ok := integer(w.Revision)
	if !ok || rev < 1 || rev > math.MaxInt32 {
		return Count{}, invalid("data.revision must be an integer >= 1")
	}
	v.Revision = rev
	if w.PostedAt == nil {
		return Count{}, invalid("data.posted_at is required (RFC 3339 with offset)")
	}
	posted, err := time.Parse(time.RFC3339, *w.PostedAt)
	if err != nil {
		return Count{}, invalid("data.posted_at must be RFC 3339 with offset")
	}
	v.PostedAt = posted.UTC()
	if w.EarnDay == nil {
		return Count{}, invalid("data.earn_day is required (YYYY-MM-DD)")
	}
	day, err := time.Parse(time.DateOnly, *w.EarnDay)
	if err != nil {
		return Count{}, invalid("data.earn_day must be YYYY-MM-DD")
	}
	v.EarnDay = day
	if !day.Before(earn.LaoDay(receivedAt)) {
		return Count{}, invalid("data.earn_day must be a Lao day that is over (before %s)", earn.LaoDay(receivedAt).Format(time.DateOnly))
	}
	if day.Before(earn.LaoDay(v.PostedAt)) {
		return Count{}, invalid("data.earn_day must not be before the Lao day of posted_at")
	}
	return v, nil
}

// integer reads a JSON integer; a fraction, a string or null is not one.
func integer(raw *json.RawMessage) (int64, bool) {
	if raw == nil || bytes.Equal(bytes.TrimSpace(*raw), []byte("null")) {
		return 0, false
	}
	var n int64
	if err := json.Unmarshal(*raw, &n); err != nil {
		return 0, false
	}
	return n, true
}

func invalid(format string, args ...any) error {
	return apperr.Validation(fmt.Sprintf(format, args...))
}

// DayNumber is earnDay's day of the post's window: 1 on the Lao day of postedAt.
func DayNumber(earnDay, postedAt time.Time) int {
	return int(earnDay.Sub(earn.LaoDay(postedAt))/(24*time.Hour)) + 1
}

// InWindow: day 1 to day 60, inclusive (req. 8).
func InWindow(earnDay, postedAt time.Time) bool {
	n := DayNumber(earnDay, postedAt)
	return n >= 1 && n <= WindowDays
}

// MonthOf is the first day of earnDay's month (a Lao date, so its own calendar month).
func MonthOf(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// PostDayKey is the post_day idempotency key (req. 6).
func PostDayKey(postID string, day time.Time) string {
	return "post_day:" + postID + ":" + day.Format(time.DateOnly)
}

// MonthCloseKey is the month_close idempotency key (00014:246-249).
func MonthCloseKey(userID string, month time.Time) string {
	return "month_close:" + userID + ":" + month.Format("2006-01")
}
