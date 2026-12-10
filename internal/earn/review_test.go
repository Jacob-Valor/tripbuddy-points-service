package earn_test

import (
	"fmt"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

func hashes(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%064x", i+1)
	}
	return out
}

// TestDecideReview is the table of Spec §1.3 / Business §3 Create · Review (intent 0050).
func TestDecideReview(t *testing.T) {
	full := earn.ReviewCreated{ReviewID: "r1", UserID: "u1", PlaceID: "pl1", PhoneVerified: true, Stars: 5,
		TextLength: 30, PhotoSHA256: hashes(4), Visited: true}
	with := func(f func(*earn.ReviewCreated)) earn.ReviewCreated { c := full; f(&c); return c }
	starsOnly := with(func(c *earn.ReviewCreated) { c.TextLength, c.PhotoSHA256, c.Visited = 29, hashes(3), false })

	tests := []struct {
		name      string
		review    earn.ReviewCreated
		state     earn.ReviewState
		outcome   string
		points    int
		amount    int
		qualified bool
	}{
		{"full review: 5 + 10 + 15 + 10", full, earn.ReviewState{}, earn.OutcomeAwarded, 40, 40, true},
		{"stars only: text 29, 3 photos, not visited", starsOnly, earn.ReviewState{}, earn.OutcomeAwarded, 5, 5, true},
		{"one video counts as the media bonus", with(func(c *earn.ReviewCreated) { c.PhotoSHA256, c.VideoSHA256 = nil, hashes(1) }), earn.ReviewState{}, earn.OutcomeAwarded, 40, 40, true},
		{"text exactly 30 earns the text bonus", with(func(c *earn.ReviewCreated) { c.PhotoSHA256, c.Visited = nil, false }), earn.ReviewState{}, earn.OutcomeAwarded, 15, 15, true},
		{"phone unverified", with(func(c *earn.ReviewCreated) { c.PhoneVerified = false }), earn.ReviewState{}, earn.OutcomePhoneUnverified, 40, 0, false},
		{"own venue", full, earn.ReviewState{OwnVenue: true}, earn.OutcomeOwnVenue, 40, 0, false},
		{"place reviewed in the last 30 days", full, earn.ReviewState{PlaceReviewed: true}, earn.OutcomePlaceReviewLimit, 40, 0, false},
		{"3rd review of the day", full, earn.ReviewState{ReviewsOnDay: 2}, earn.OutcomeAwarded, 40, 40, true},
		{"4th review of the day", full, earn.ReviewState{ReviewsOnDay: 3}, earn.OutcomeDailyReviewLimit, 40, 0, false},
		{"cap clamps 40 to 15", full, earn.ReviewState{EarnedCounting: 135}, earn.OutcomeAwarded, 40, 15, true},
		{"cap reached", full, earn.ReviewState{EarnedCounting: 150}, earn.OutcomeDailyCapReached, 40, 0, false},
		{"over cap", full, earn.ReviewState{EarnedCounting: 170}, earn.OutcomeDailyCapReached, 40, 0, false},
		{"own venue wins over the limits", full, earn.ReviewState{OwnVenue: true, ReviewsOnDay: 3}, earn.OutcomeOwnVenue, 40, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := earn.Default.DecideReview(tc.review, tc.state)
			if d.Outcome != tc.outcome || d.Points != tc.points || d.Amount != tc.amount || d.Qualified != tc.qualified {
				t.Errorf("got %+v, want outcome %s points %d amount %d qualified %v", d, tc.outcome, tc.points, tc.amount, tc.qualified)
			}
		})
	}
}

// The spot-check sample is stable per review id and close to SpotCheckPercent over many ids.
func TestSpotCheckSample(t *testing.T) {
	r := earn.DefaultReview
	n := 0
	first := map[string]bool{}
	for i := range 10000 {
		id := fmt.Sprintf("r_%d", i)
		first[id] = r.SpotCheck(id)
	}
	for id, in := range first {
		if r.SpotCheck(id) != in {
			t.Fatalf("%s not stable", id)
		}
		if in {
			n++
		}
	}
	if n < 900 || n > 1100 {
		t.Errorf("%d of 10000 sampled, want about 1000", n)
	}
	none := r
	none.SpotCheckPercent = 0
	all := r
	all.SpotCheckPercent = 100
	if none.SpotCheck("r_1") || !all.SpotCheck("r_1") {
		t.Error("0% samples something or 100% misses one")
	}
}

func TestReviewRuleKeys(t *testing.T) {
	if got := earn.ReviewRuleKey("310", "42"); got != "review:310:earn:42:1" {
		t.Errorf("earn key %s", got)
	}
	if got := earn.ReviewTakeBackRuleKey("310", "42"); got != "review:310:take_back:42:1" {
		t.Errorf("take-back key %s", got)
	}
	if got := earn.RuleSwitchKey(earn.RuleReview); got != "earn.rule.review" {
		t.Errorf("switch %s", got)
	}
}
