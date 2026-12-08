package staff_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
)

// issuesFake records what the issue routes pass on; the real rules are tested in internal/issue.
type issuesFake struct {
	req              *issue.NewRequest
	approved, by     string
	rejectedReason   string
	listed           *issue.Filter
	accountsAnswered bool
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
