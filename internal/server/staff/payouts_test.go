package staff_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
)

// payoutsFake records what the creator payout routes pass on; the rules are tested in
// internal/payout.
type payoutsFake struct {
	kind, month, actor, id, reason string
	expected                       int64
}

func (f *payoutsFake) Candidates(_ context.Context, kind, month string) (payout.Candidates, error) {
	f.kind, f.month = kind, month
	return payout.Candidates{Kind: kind, Month: month, Lines: []payout.Line{}, LeftOut: []payout.LeftOut{}}, nil
}

func (f *payoutsFake) Build(_ context.Context, kind, month, actor string) (payout.Batch, error) {
	f.kind, f.month, f.actor = kind, month, actor
	return payout.Batch{ID: "b-1", Kind: kind, Month: month, Status: payout.StatusPending, RequestedBy: actor}, nil
}

func (f *payoutsFake) Approve(_ context.Context, id, approver string, expected int64) (payout.Batch, error) {
	f.id, f.actor, f.expected = id, approver, expected
	return payout.Batch{ID: id, Status: payout.StatusApproved}, nil
}

func (f *payoutsFake) Reject(_ context.Context, id, actor, reason string) (payout.Batch, error) {
	f.id, f.actor, f.reason = id, actor, reason
	return payout.Batch{ID: id, Status: payout.StatusWithdrawn}, nil
}

func (f *payoutsFake) Get(_ context.Context, id string) (payout.Batch, error) {
	f.id = id
	return payout.Batch{ID: id}, nil
}

func (f *payoutsFake) List(context.Context, payout.Filter) ([]payout.Batch, error) { return nil, nil }

// A payout clerk (bp.payout without bp.approve) builds but cannot decide; a points approver without
// bp.payout can do neither (intent 0043 req. 18).
func TestPayoutRoutesNeedPayoutAndApprove(t *testing.T) {
	clerk := staffToken("staff-clerk", now, "pwd")
	clerk.Permissions = []string{auth.PermPayout}
	approver := staffToken("staff-appr", now, "pwd")
	approver.Permissions = []string{auth.PermRead, auth.PermApprove}
	staffTokens["clerk"], staffTokens["points-approver"] = clerk, approver
	t.Cleanup(func() { delete(staffTokens, "clerk"); delete(staffTokens, "points-approver") })

	h := newRouter(&fake{})
	for _, tc := range []struct {
		token, method, path, body string
		want                      int
	}{
		{"clerk", http.MethodPost, "/api/v1/admin/payouts", `{"month":"2027-01","kind":"monthly"}`, http.StatusCreated},
		{"clerk", http.MethodGet, "/api/v1/admin/payouts/candidates?month=2027-01&kind=monthly", "", http.StatusOK},
		{"clerk", http.MethodPost, "/api/v1/admin/payouts/b-1/approve", `{"expected_total_lak":1}`, http.StatusForbidden},
		{"clerk", http.MethodPost, "/api/v1/admin/payouts/b-1/reject", `{"reason":"wrong month"}`, http.StatusForbidden},
		{"points-approver", http.MethodPost, "/api/v1/admin/payouts/b-1/approve", `{"expected_total_lak":1}`, http.StatusForbidden},
		{"points-approver", http.MethodGet, "/api/v1/admin/payouts", "", http.StatusForbidden},
		{"approver", http.MethodPost, "/api/v1/admin/payouts/b-1/approve", `{"expected_total_lak":1}`, http.StatusOK},
	} {
		if status, env := call(t, h, tc.method, tc.path, tc.token, tc.body); status != tc.want {
			t.Errorf("%s %s %s: %d %v", tc.token, tc.method, tc.path, status, env)
		}
	}
}

func TestPayoutRoutesPassTheTokenSubject(t *testing.T) {
	f := &fake{}
	h := newRouter(f)
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/payouts", "full", `{"month":"2027-01","kind":"extra"}`); status != http.StatusCreated {
		t.Fatalf("build: %d %v", status, env)
	}
	if f.payouts != (payoutsFake{kind: "extra", month: "2027-01", actor: "staff-a"}) {
		t.Errorf("build passed %+v", f.payouts)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/payouts/b-9/approve", "approver", `{"expected_total_lak":250000}`); status != http.StatusOK {
		t.Fatalf("approve: %d %v", status, env)
	}
	if f.payouts.id != "b-9" || f.payouts.actor != "staff-b" || f.payouts.expected != 250_000 {
		t.Errorf("approve passed %+v", f.payouts)
	}
	status, env := call(t, h, http.MethodPost, "/api/v1/admin/payouts/b-9/reject", "approver", `{"reason":"wrong month"}`)
	if status != http.StatusOK || env["message"] != "Payout batch withdrawn" || f.payouts.reason != "wrong month" {
		t.Errorf("reject: %d %v, passed %+v", status, env, f.payouts)
	}
	if status, _ := call(t, h, http.MethodPost, "/api/v1/admin/payouts/b-9/approve", "approver", `{"expected_total_lak":1,"extra":true}`); status != http.StatusUnprocessableEntity {
		t.Errorf("unknown field: %d", status)
	}
}
