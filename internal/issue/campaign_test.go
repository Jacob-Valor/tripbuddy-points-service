package issue_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
)

func campaign(account string) issue.NewCampaign {
	return issue.NewCampaign{SponsorAccount: account, Activity: "post", QuotaPerUserDay: 20,
		StartsAt: at, EndsAt: at.Add(30 * 24 * time.Hour), CreatedBy: "bd_a"}
}

func TestCreateCampaignChecks(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	ctx := context.Background()
	for name, edit := range map[string]func(*issue.NewCampaign){
		"budget account":   func(n *issue.NewCampaign) { n.SponsorAccount = "budget:content" },
		"bad activity":     func(n *issue.NewCampaign) { n.Activity = "Post!" },
		"no quota":         func(n *issue.NewCampaign) { n.QuotaPerUserDay = 0 },
		"quota typo":       func(n *issue.NewCampaign) { n.QuotaPerUserDay = issue.MaxQuotaPerUserDay + 1 },
		"ends before":      func(n *issue.NewCampaign) { n.EndsAt = n.StartsAt },
		"no start":         func(n *issue.NewCampaign) { n.StartsAt = time.Time{} },
		"no creator":       func(n *issue.NewCampaign) { n.CreatedBy = "" },
		"not an account":   func(n *issue.NewCampaign) { n.SponsorAccount = "s_cola" },
		"user account key": func(n *issue.NewCampaign) { n.SponsorAccount = "user:noy:sponsor:s_cola" },
	} {
		n := campaign("sponsor:s_cola")
		edit(&n)
		if _, err := s.CreateCampaign(ctx, n); code(err) != "VALIDATION_ERROR" {
			t.Errorf("%s: %v", name, err)
		}
	}
	c, err := s.CreateCampaign(ctx, campaign("sponsor:s_cola"))
	if err != nil || c.Status != issue.CampaignActive || c.CreatedBy != "bd_a" {
		t.Fatalf("create: %+v %v", c, err)
	}
	if _, err := s.CreateCampaign(ctx, campaign("sponsor:s_cola")); code(err) != "CAMPAIGN_RUNNING" {
		t.Errorf("second active campaign: %v", err)
	}
	if list, err := s.Campaigns(ctx, issue.CampaignActive); err != nil || len(list) != 1 {
		t.Errorf("list = %+v %v", list, err)
	}
}

// TestCampaignEndRefundsExactlyTheUnusedPoints: the refund asks for what the sponsor account holds
// when the campaign ends, needs a second person, and moves exactly that.
func TestCampaignEndRefundsExactlyTheUnusedPoints(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	ctx := context.Background()
	m.balances["sponsor:s_cola"] = 960 // 1,000 bought, 40 earned by users
	m.sponsors["sponsor:s_cola"] = true
	c, err := s.CreateCampaign(ctx, campaign("sponsor:s_cola"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.EndCampaign(ctx, c.ID, "bd_a", "no"); code(err) != audit.CodeReasonRequired {
		t.Errorf("short reason: %v", err)
	}
	end, err := s.EndCampaign(ctx, c.ID, "bd_a", "campaign over")
	if err != nil {
		t.Fatal(err)
	}
	r := end.Refund
	if r == nil || r.Kind != issue.KindRefund || r.Amount != -960 || r.LAKPaid != 960*issue.LAKPerSponsorPoint ||
		r.Status != issue.StatusPending || r.RequestedBy != "bd_a" || end.Campaign.RefundID != r.ID || end.Campaign.Status != issue.CampaignEnded {
		t.Fatalf("ended = %+v refund %+v", end.Campaign, r)
	}
	if m.balances["sponsor:s_cola"] != 960 {
		t.Fatal("ending moved points before the refund was approved")
	}
	if _, err := s.Approve(ctx, r.ID, "bd_a"); code(err) != "SAME_APPROVER" {
		t.Errorf("refund approved by who ended the campaign: %v", err)
	}
	if _, err := s.Approve(ctx, r.ID, "finance_a"); err != nil {
		t.Fatal(err)
	}
	if m.balances["sponsor:s_cola"] != 0 {
		t.Errorf("sponsor holds %d after the refund", m.balances["sponsor:s_cola"])
	}
	if _, err := s.EndCampaign(ctx, c.ID, "bd_a", "campaign over"); code(err) != "CAMPAIGN_ENDED" {
		t.Errorf("end twice: %v", err)
	}
	if _, err := s.EndCampaign(ctx, "nope", "bd_a", "campaign over"); code(err) != "NOT_FOUND" {
		t.Errorf("unknown: %v", err)
	}
	if _, err := s.EndCampaign(ctx, c.ID, "", "campaign over"); code(err) != "VALIDATION_ERROR" {
		t.Errorf("no actor: %v", err)
	}
	// A campaign whose sponsor account is empty ends without a refund.
	c2, err := s.CreateCampaign(ctx, campaign("sponsor:s_cola"))
	if err != nil {
		t.Fatal(err)
	}
	end, err = s.EndCampaign(ctx, c2.ID, "bd_a", "budget used up")
	if err != nil || end.Refund != nil || end.Campaign.RefundID != "" {
		t.Errorf("empty end: %+v %v", end, err)
	}
}
