package earn_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

func TestDecideCampaign(t *testing.T) {
	starts := time.Date(2026, 12, 19, 17, 0, 0, 0, time.UTC) // 2026-12-20 00:00 Vientiane
	ends := starts.Add(10 * 24 * time.Hour)
	rule := earn.CampaignRule{StartsAt: starts, EndsAt: ends, PointsPerAction: 10, QuotaPerUserDay: 25}
	ended := rule
	ended.Ended = true
	tests := []struct {
		name     string
		rule     earn.CampaignRule
		occurred time.Time
		paid     int
		outcome  string
		amount   int
	}{
		{"first action", rule, starts, 0, earn.OutcomeAwarded, 10},
		{"before the start", rule, starts.Add(-time.Second), 0, earn.OutcomeOutsideWindow, 0},
		{"last instant", rule, ends.Add(-time.Microsecond), 0, earn.OutcomeAwarded, 10},
		{"at the end (exclusive)", rule, ends, 0, earn.OutcomeOutsideWindow, 0},
		{"ended beats the window", ended, ends, 0, earn.OutcomeCampaignEnded, 0},
		{"ended inside the window", ended, starts, 0, earn.OutcomeCampaignEnded, 0},
		{"partial last action", rule, starts, 20, earn.OutcomeAwarded, 5},
		{"quota reached", rule, starts, 25, earn.OutcomeDailyQuotaReached, 0},
		{"quota passed", rule, starts, 30, earn.OutcomeDailyQuotaReached, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := earn.DecideCampaign(tc.rule, tc.occurred, tc.paid)
			if got.Outcome != tc.outcome || got.Amount != tc.amount {
				t.Errorf("got %+v, want %s %d", got, tc.outcome, tc.amount)
			}
		})
	}
}

// The quota day is the Lao day of occurred_at: 23:59:59 and 00:00 Vientiane are two days.
func TestCampaignQuotaDayIsLao(t *testing.T) {
	late := time.Date(2026, 12, 20, 16, 59, 59, 0, time.UTC) // 23:59:59 on the 20th in Vientiane
	if a, b := earn.LaoDay(late), earn.LaoDay(late.Add(time.Second)); a.Equal(b) || a.Day() != 20 || b.Day() != 21 {
		t.Errorf("Lao days %v %v", a, b)
	}
	if got := earn.CampaignRuleKey("chk_8812", "u_42"); got != "campaign:chk_8812:earn:u_42:1" {
		t.Errorf("rule key %s", got)
	}
}
