package earn

import (
	"fmt"
	"time"
)

// RuleSponsorActivity is the earn rule of campaign.activity_completed (intent 0037); its kill
// switch RuleSwitchKey(RuleSponsorActivity) is seeded off by migration 00028.
const RuleSponsorActivity = "sponsor_activity"

// Campaign earn outcomes, next to the shared ones (awarded, already_processed, paused, user_banned,
// not_eligible, deletion_pending, under_age, age_unknown, test_group). The campaign_decisions.outcome CHECK lists every decided one (db vocabulary test).
const (
	OutcomeCampaignEnded     = "campaign_ended"
	OutcomeOutsideWindow     = "outside_window"
	OutcomeDailyQuotaReached = "daily_quota_reached"
	OutcomeSponsorEmpty      = "sponsor_empty"
)

// CampaignOutcomes are the outcomes a campaign decision row stores.
var CampaignOutcomes = []string{OutcomePaused, OutcomeUserBanned, OutcomeNotEligible, OutcomeDeletionPending,
	OutcomeUnderAge, OutcomeAgeUnknown, OutcomeTestGroup, OutcomeCampaignEnded,
	OutcomeOutsideWindow, OutcomeDailyQuotaReached, OutcomeSponsorEmpty, OutcomeAwarded}

// CampaignActivity is the data of a campaign.activity_completed event.
type CampaignActivity struct {
	CampaignID string `json:"campaign_id"`
	Activity   string `json:"activity"`
	ActivityID string `json:"activity_id"`
	UserID     string `json:"user_id"`
	PhoneID    string `json:"phone_id,omitempty"`
	DeviceID   string `json:"device_id,omitempty"`
}

// CampaignRule is what a campaign row says about paying one action.
type CampaignRule struct {
	Ended           bool
	StartsAt        time.Time // inclusive
	EndsAt          time.Time // exclusive
	PointsPerAction int
	QuotaPerUserDay int
}

// CampaignDecision is the rule's answer before the sponsor draw: an outcome, and the amount to draw
// when it is awarded.
type CampaignDecision struct {
	Outcome string
	Amount  int
}

// CampaignRuleKey is the B.1 rule_key of a campaign earn: one per completed action and user.
func CampaignRuleKey(activityID, userID string) string {
	return fmt.Sprintf("campaign:%s:earn:%s:1", activityID, userID)
}

// DecideCampaign applies intent 0037 req. 3-4 to an action that occurred at occurred, given what the
// user already received from the campaign on that Lao day: an ended campaign, then the window, then
// the quota; the last action of a day may pay less than PointsPerAction (clamped at the quota).
func DecideCampaign(c CampaignRule, occurred time.Time, paidToday int) CampaignDecision {
	switch {
	case c.Ended:
		return CampaignDecision{Outcome: OutcomeCampaignEnded}
	case occurred.Before(c.StartsAt) || !occurred.Before(c.EndsAt):
		return CampaignDecision{Outcome: OutcomeOutsideWindow}
	}
	amount := min(c.PointsPerAction, c.QuotaPerUserDay-paidToday)
	if amount <= 0 {
		return CampaignDecision{Outcome: OutcomeDailyQuotaReached}
	}
	return CampaignDecision{Outcome: OutcomeAwarded, Amount: amount}
}
