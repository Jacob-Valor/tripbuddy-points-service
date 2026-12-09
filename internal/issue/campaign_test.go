package issue_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
)

func campaign(account string) issue.NewCampaign {
	return issue.NewCampaign{SponsorAccount: account, Activity: "post", QuotaPerUserDay: 20, PointsPerAction: 5,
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
		"no points":        func(n *issue.NewCampaign) { n.PointsPerAction = 0 },
		"points > quota":   func(n *issue.NewCampaign) { n.PointsPerAction = n.QuotaPerUserDay + 1 },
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
	if c.PointsPerAction != 5 {
		t.Errorf("points_per_action = %d", c.PointsPerAction)
	}
	if _, err := s.Campaign(ctx, "nope"); code(err) != "NOT_FOUND" {
		t.Errorf("unknown campaign view: %v", err)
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
	if len(end.Refunds) != 1 {
		t.Fatalf("refunds = %+v", end.Refunds)
	}
	r := end.Refunds[0]
	if r.Kind != issue.KindRefund || r.Amount != -960 || r.LAKPaid != 960*issue.LAKPerSponsorPoint || r.Status != issue.StatusPending ||
		r.RequestedBy != "bd_a" || len(end.Campaign.RefundIDs) != 1 || end.Campaign.RefundIDs[0] != r.ID || end.Campaign.Status != issue.CampaignEnded {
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
	if err != nil || len(end.Refunds) != 0 || len(end.Campaign.RefundIDs) != 0 {
		t.Errorf("empty end: %+v %v", end, err)
	}
}

// TestCampaignEndSplitsARefundAboveTheCap: more unused points than one request may move still end
// the campaign, as several refunds of at most MaxAmount that add up to exactly the unused points.
func TestCampaignEndSplitsARefundAboveTheCap(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	ctx := context.Background()
	unused := 2*issue.MaxAmount + 1
	m.balances["sponsor:s_big"], m.sponsors["sponsor:s_big"] = unused, true
	c, err := s.CreateCampaign(ctx, campaign("sponsor:s_big"))
	if err != nil {
		t.Fatal(err)
	}
	end, err := s.EndCampaign(ctx, c.ID, "bd_a", "campaign over")
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for i, r := range end.Refunds {
		total -= r.Amount
		if want := []int{issue.MaxAmount, issue.MaxAmount, 1}[i]; -r.Amount != want || r.LAKPaid != int64(want)*issue.LAKPerSponsorPoint {
			t.Errorf("refund %d = %+v", i, r)
		}
		if _, err := s.Approve(ctx, r.ID, "finance_a"); err != nil {
			t.Fatal(err)
		}
	}
	if len(end.Refunds) != 3 || total != unused || len(m.camps[c.ID].RefundIDs) != 3 || m.balances["sponsor:s_big"] != 0 {
		t.Fatalf("refunds %d total %d, campaign %+v, balance %d", len(end.Refunds), total, m.camps[c.ID], m.balances["sponsor:s_big"])
	}
	if got := issue.RefundChunks(0); len(got) != 0 {
		t.Errorf("RefundChunks(0) = %v", got)
	}
}

// TestNoCampaignWhileARefundIsPending: a pending refund was sized on the balance; a new campaign
// spending it first could make the account pay twice, so creation waits for the decision.
func TestNoCampaignWhileARefundIsPending(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	ctx := context.Background()
	m.balances["sponsor:s_cola"], m.sponsors["sponsor:s_cola"] = 100, true
	r, err := s.Request(ctx, issue.NewRequest{Kind: issue.KindRefund, AccountID: "sponsor:s_cola", Amount: 100, Reason: "contract ended", RequestedBy: "bd_a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCampaign(ctx, campaign("sponsor:s_cola")); code(err) != "REFUND_PENDING" {
		t.Fatalf("campaign with a pending refund: %v", err)
	}
	if _, err := s.Reject(ctx, r.ID, "finance_a", "keep the points"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCampaign(ctx, campaign("sponsor:s_cola")); err != nil {
		t.Fatalf("after the refund was decided: %v", err)
	}
	// A refund nobody decided within 72 h expires and no longer blocks.
	m.balances["sponsor:s_air"], m.sponsors["sponsor:s_air"] = 5, true
	if _, err := s.Request(ctx, issue.NewRequest{Kind: issue.KindRefund, AccountID: "sponsor:s_air", Amount: 5, Reason: "contract ended", RequestedBy: "bd_a"}); err != nil {
		t.Fatal(err)
	}
	now = at.Add(issue.RequestTTL)
	if _, err := s.CreateCampaign(ctx, campaign("sponsor:s_air")); err != nil {
		t.Fatalf("after the refund expired: %v", err)
	}
}

// TestCampaignReadShowsItsRefunds: the campaign page lists the refunds ending it made, and a stale
// one is shown expired, never still open.
func TestCampaignReadShowsItsRefunds(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	ctx := context.Background()
	m.balances["sponsor:s_cola"] = 960
	m.sponsors["sponsor:s_cola"] = true
	c, err := s.CreateCampaign(ctx, campaign("sponsor:s_cola"))
	if err != nil {
		t.Fatal(err)
	}
	end, err := s.EndCampaign(ctx, c.ID, "bd_a", "campaign over")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Campaign(ctx, c.ID)
	if err != nil || got.SponsorBalance != 960 || len(got.Refunds) != 1 || got.Refunds[0].ID != end.Refunds[0].ID {
		t.Fatalf("campaign = %+v %v", got, err)
	}
	now = at.Add(issue.RequestTTL + time.Minute)
	if got, err = s.Campaign(ctx, c.ID); err != nil || got.Refunds[0].Status != issue.StatusExpired {
		t.Errorf("after the TTL: %+v %v", got.Refunds, err)
	}
	if _, err := s.Campaign(ctx, "nope"); code(err) != "NOT_FOUND" {
		t.Errorf("unknown: %v", err)
	}
}
