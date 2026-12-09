package staff_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// issuesFake records what the issue routes pass on; the real rules are tested in internal/issue.
type issuesFake struct {
	req              *issue.NewRequest
	approved, by     string
	rejectedReason   string
	listed           *issue.Filter
	accountsAnswered bool
	campaign         *issue.NewCampaign
	ended            string
}

func (f *issuesFake) Request(_ context.Context, n issue.NewRequest) (issue.Request, error) {
	f.req = &n
	return issue.Prepare(n)
}

func (f *issuesFake) Approve(_ context.Context, id, approver string) (issue.Request, error) {
	f.approved, f.by = id, approver
	return issue.Request{ID: id, Status: issue.StatusApproved, DecidedBy: approver}, nil
}

func (f *issuesFake) Reject(_ context.Context, id, actor, reason string) (issue.Request, error) {
	f.by, f.rejectedReason = actor, reason
	return issue.Request{ID: id, Status: issue.StatusWithdrawn}, nil
}

func (f *issuesFake) Get(_ context.Context, id string) (issue.Request, error) {
	return issue.Request{ID: id}, nil
}

func (f *issuesFake) List(_ context.Context, fl issue.Filter) ([]issue.Request, error) {
	f.listed = &fl
	return nil, nil
}

func (f *issuesFake) Accounts(context.Context) ([]issue.Account, error) {
	f.accountsAnswered = true
	return nil, nil
}

func (f *issuesFake) CreateCampaign(_ context.Context, n issue.NewCampaign) (issue.Campaign, error) {
	f.campaign = &n
	return issue.Campaign{ID: "c-1", SponsorAccount: n.SponsorAccount, Status: issue.CampaignActive}, nil
}

func (f *issuesFake) EndCampaign(_ context.Context, id, actor, _ string) (issue.Ended, error) {
	f.ended, f.by = id, actor
	return issue.Ended{Campaign: issue.Campaign{ID: id, Status: issue.CampaignEnded}}, nil
}

func (f *issuesFake) Campaigns(context.Context, string) ([]issue.Campaign, error) { return nil, nil }

// Account knows one sponsor account; the real id checks are tested in internal/issue.
func (f *issuesFake) Account(_ context.Context, id string) (issue.AccountDetail, error) {
	if id != "sponsor:s_cola" {
		return issue.AccountDetail{}, apperr.New(apperr.NotFound, "NOT_FOUND", "account not found")
	}
	slices := make([]int64, 16)
	slices[0], slices[15] = 600, 400
	return issue.AccountDetail{Account: issue.Account{ID: id, Kind: "sponsor", Balance: 1000}, Slices: slices}, nil
}

func (f *issuesFake) Campaign(_ context.Context, id string) (issue.CampaignDetail, error) {
	if id != "c-1" {
		return issue.CampaignDetail{}, apperr.New(apperr.NotFound, "NOT_FOUND", "campaign not found")
	}
	return issue.CampaignDetail{Campaign: issue.Campaign{ID: id, Status: issue.CampaignEnded, RefundIDs: []string{"i-9"}}, SponsorBalance: 1000,
		Summary: issue.CampaignSummary{PaidPoints: 30, PaidUsers: 2, Refused: map[string]int{"sponsor_empty": 1}},
		Refunds: []issue.Request{{ID: "i-9", Kind: issue.KindRefund, Amount: -1000, Status: issue.StatusPending}}}, nil
}

// TestIssueRoutes: the requester and approver are the token's subject (never the body), each route
// has its permission, and approve/reject need a fresh sign-in.
func TestIssueRoutes(t *testing.T) {
	f := &fake{}
	h := newRouter(f)
	body := `{"kind":"issue","account_id":"sponsor:s_cola","amount":1000,"reason":"S_cola December purchase"}`
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/issues", "reader", body); status != http.StatusForbidden {
		t.Errorf("reader create: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/issues", "full", `{"kind":"issue","requested_by":"x"}`); status != http.StatusUnprocessableEntity {
		t.Errorf("unknown field: %d %v", status, env)
	}
	status, env := call(t, h, http.MethodPost, "/api/v1/admin/issues", "full", body)
	if status != http.StatusCreated || f.issues.req == nil || f.issues.req.RequestedBy != "staff-a" {
		t.Fatalf("create: %d %v %+v", status, env, f.issues.req)
	}
	if data, _ := env["data"].(map[string]any); data["lak_paid"] != float64(12_000) {
		t.Errorf("created = %v", data)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/issues/i-1/approve", "stale", `{}`); status != http.StatusForbidden || errCode(env) != "STEP_UP_REQUIRED" {
		t.Errorf("stale approve: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/issues/i-1/approve", "approver", `{"x":1}`); status != http.StatusUnprocessableEntity {
		t.Errorf("approve with a body: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/issues/i-1/approve", "approver", ``); status != http.StatusOK || f.issues.approved != "i-1" || f.issues.by != "staff-b" {
		t.Errorf("approve: %d %v %+v", status, env, f.issues)
	}
	status, env = call(t, h, http.MethodPost, "/api/v1/admin/issues/i-1/reject", "full", `{"reason":"wrong amount"}`)
	if status != http.StatusOK || f.issues.by != "staff-a" || f.issues.rejectedReason != "wrong amount" || env["message"] != "Issue request withdrawn" {
		t.Errorf("reject: %d %v", status, env)
	}
	if status, _ := call(t, h, http.MethodGet, "/api/v1/admin/issues?status=pending&account_id=budget:content&limit=7", "reader", ""); status != http.StatusOK ||
		f.issues.listed == nil || *f.issues.listed != (issue.Filter{Status: "pending", AccountID: "budget:content", Limit: 7}) {
		t.Errorf("list: %d %+v", status, f.issues.listed)
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/issues?status=open", "reader", ""); status != http.StatusUnprocessableEntity || errCode(env) != "VALIDATION_ERROR" {
		t.Errorf("unknown status: %d %v", status, env)
	}
	if status, _ := call(t, h, http.MethodGet, "/api/v1/admin/issues?limit=x", "reader", ""); status != http.StatusUnprocessableEntity {
		t.Errorf("bad limit: %d", status)
	}
	for _, path := range []string{"/api/v1/admin/issues/i-1", "/api/v1/admin/accounts"} {
		if status, env := call(t, h, http.MethodGet, path, "reader", ""); status != http.StatusOK {
			t.Errorf("GET %s: %d %v", path, status, env)
		}
	}
	if !f.issues.accountsAnswered {
		t.Error("accounts not asked")
	}
}

func TestCampaignRoutes(t *testing.T) {
	f := &fake{}
	h := newRouter(f)
	body := `{"sponsor_account":"sponsor:s_cola","activity":"post","quota_per_user_day":20,"points_per_action":5,"starts_at":"2026-12-08T00:00:00+07:00","ends_at":"2027-01-08T00:00:00+07:00"}`
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/campaigns", "reader", body); status != http.StatusForbidden {
		t.Errorf("reader create: %d %v", status, env)
	}
	status, env := call(t, h, http.MethodPost, "/api/v1/admin/campaigns", "full", body)
	if status != http.StatusCreated || f.issues.campaign == nil || f.issues.campaign.CreatedBy != "staff-a" ||
		!f.issues.campaign.StartsAt.Equal(time.Date(2026, 12, 7, 17, 0, 0, 0, time.UTC)) {
		t.Fatalf("create: %d %v %+v", status, env, f.issues.campaign)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/campaigns/c-1/end", "reader", `{"reason":"campaign over"}`); status != http.StatusForbidden {
		t.Errorf("reader end: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/campaigns/c-1/end", "approver", `{"reason":"campaign over"}`); status != http.StatusOK || f.issues.ended != "c-1" || f.issues.by != "staff-b" {
		t.Errorf("end: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/campaigns?status=active", "reader", ""); status != http.StatusOK {
		t.Errorf("list: %d %v", status, env)
	}
	if f.issues.campaign.PointsPerAction != 5 {
		t.Errorf("points_per_action not passed on: %+v", f.issues.campaign)
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/campaigns/c-1", "adjuster", ""); status != http.StatusForbidden {
		t.Errorf("summary without bp.read: %d %v", status, env)
	}
	status, env = call(t, h, http.MethodGet, "/api/v1/admin/campaigns/c-1", "reader", "")
	data, _ := env["data"].(map[string]any)
	summary, _ := data["summary"].(map[string]any)
	if status != http.StatusOK || summary["paid_points"] != float64(30) || data["sponsor_balance"] != float64(1000) || summary["sponsor_balance"] != nil {
		t.Errorf("summary: %d %v", status, env)
	}
}

// TestAccountSlicesRoute: bp.read only, unknown is 404, the 16 slices sum to the balance.
func TestAccountSlicesRoute(t *testing.T) {
	h := newRouter(&fake{})
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/accounts/sponsor:s_cola", "report", ""); status != http.StatusForbidden {
		t.Errorf("without bp.read: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/accounts/sponsor:s_none", "reader", ""); status != http.StatusNotFound || errCode(env) != "NOT_FOUND" {
		t.Errorf("unknown: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/accounts/sponsor%3As_cola", "reader", ""); status != http.StatusOK {
		t.Errorf("escaped colon, as the dashboard sends it: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/accounts/sponsor%253As_cola", "reader", ""); status == http.StatusOK {
		t.Errorf("double-encoded colon is decoded once only, never served: %d %v", status, env)
	}
	status, env := call(t, h, http.MethodGet, "/api/v1/admin/accounts/sponsor:s_cola", "reader", "")
	data, _ := env["data"].(map[string]any)
	slices, _ := data["slices"].([]any)
	var sum float64
	for _, b := range slices {
		sum += b.(float64)
	}
	if status != http.StatusOK || len(slices) != 16 || sum != data["balance"] {
		t.Errorf("account: %d %v", status, env)
	}
}

// TestCampaignGetRoute: the campaign page gets its refund requests and the sponsor's balance.
func TestCampaignGetRoute(t *testing.T) {
	h := newRouter(&fake{})
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/campaigns/c-2", "reader", ""); status != http.StatusNotFound {
		t.Errorf("unknown: %d %v", status, env)
	}
	status, env := call(t, h, http.MethodGet, "/api/v1/admin/campaigns/c-1", "reader", "")
	data, _ := env["data"].(map[string]any)
	refunds, _ := data["refunds"].([]any)
	if status != http.StatusOK || len(refunds) != 1 || data["sponsor_balance"] != 1000.0 || refunds[0].(map[string]any)["id"] != "i-9" {
		t.Errorf("campaign: %d %v", status, env)
	}
}
