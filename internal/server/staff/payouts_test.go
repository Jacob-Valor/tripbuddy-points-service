package staff_test

import (
	"context"
	"net/http"
	"net/http/httptest"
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

func (f *payoutsFake) Export(_ context.Context, id, actor string) (payout.File, error) {
	f.id, f.actor = id, actor
	return payout.File{Name: "payout-2027-01-b1.csv", Body: []byte("batch_id\n")}, nil
}

func (f *payoutsFake) RecordPaid(_ context.Context, p payout.Paid) (payout.Line, error) {
	f.id, f.actor, f.reason = p.BatchID+"/"+p.UserID, p.Actor, p.ConfirmReason
	return payout.Line{BatchID: p.BatchID, UserID: p.UserID, Status: payout.LinePaid}, nil
}

func (f *payoutsFake) RecordFailed(_ context.Context, batchID, userID, reason, actor string) (payout.Line, error) {
	f.id, f.actor, f.reason = batchID+"/"+userID, actor, reason
	return payout.Line{BatchID: batchID, UserID: userID, Status: payout.LineFailed}, nil
}

func (f *payoutsFake) Holds(context.Context) (payout.HeldList, error) {
	return payout.HeldList{Holds: []payout.Hold{}, Waiting: payout.Waiting{Creators: []payout.WaitingCreator{}}}, nil
}

func (f *payoutsFake) PlaceHold(_ context.Context, userID, reason, actor string) (payout.Hold, error) {
	f.id, f.reason, f.actor = userID, reason, actor
	return payout.Hold{ID: "h-1", UserID: userID, Kind: payout.HoldFraudReview, Reason: &reason, PlacedBy: actor}, nil
}

func (f *payoutsFake) ReleaseHold(_ context.Context, r payout.Release) (payout.Hold, error) {
	f.id, f.reason, f.actor, f.kind = r.HoldID+"/"+r.RequestID, r.Reason, r.Actor, r.Outcome
	return payout.Hold{ID: r.HoldID, Outcome: &r.Outcome}, nil
}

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
		{"clerk", http.MethodPost, "/api/v1/admin/payouts/b-1/lines/u1/paid", `{"bank_reference":"FT-1"}`, http.StatusOK},
		{"clerk", http.MethodPost, "/api/v1/admin/payouts/b-1/lines/u1/failed", `{"reason":"account closed"}`, http.StatusOK},
		{"clerk", http.MethodPost, "/api/v1/admin/payouts/b-1/lines/u1/paid", `{"bank_reference":"FT-1","confirm_reason":"landed after all"}`, http.StatusForbidden},
		{"approver", http.MethodPost, "/api/v1/admin/payouts/b-1/lines/u1/paid", `{"bank_reference":"FT-1","confirm_reason":"landed after all"}`, http.StatusOK},
		{"stale", http.MethodPost, "/api/v1/admin/payouts/b-1/lines/u1/paid", `{"bank_reference":"FT-1","confirm_reason":"landed after all"}`, http.StatusForbidden},
		{"stale", http.MethodPost, "/api/v1/admin/payouts/b-1/lines/u1/paid", `{"bank_reference":"FT-1"}`, http.StatusOK},
		// Holds: bp.payout alone, and no fresh sign-in (spec req. 13).
		{"clerk", http.MethodGet, "/api/v1/admin/payouts/holds", "", http.StatusOK},
		{"clerk", http.MethodPost, "/api/v1/admin/payouts/holds", `{"user_id":"u1","reason":"fake views"}`, http.StatusCreated},
		{"clerk", http.MethodPost, "/api/v1/admin/payouts/holds/h-1/release", `{"outcome":"released","reason":"views checked"}`, http.StatusOK},
		{"stale", http.MethodPost, "/api/v1/admin/payouts/holds", `{"user_id":"u1","reason":"fake views"}`, http.StatusCreated},
		{"stale", http.MethodPost, "/api/v1/admin/payouts/holds/h-1/release", `{"outcome":"released","reason":"views checked"}`, http.StatusOK},
		{"points-approver", http.MethodGet, "/api/v1/admin/payouts/holds", "", http.StatusForbidden},
		{"points-approver", http.MethodPost, "/api/v1/admin/payouts/holds", `{"user_id":"u1","reason":"fake views"}`, http.StatusForbidden},
		{"points-approver", http.MethodPost, "/api/v1/admin/payouts/holds/h-1/release", `{"outcome":"released","reason":"views checked"}`, http.StatusForbidden},
	} {
		// A fresh router each time: one token's write burst would refuse the later cases.
		if status, env := call(t, newRouter(&fake{}), tc.method, tc.path, tc.token, tc.body); status != tc.want {
			t.Errorf("%s %s %s: %d %v", tc.token, tc.method, tc.path, status, env)
		}
	}
	for token, want := range map[string]int{"stale": http.StatusForbidden, "clerk": http.StatusOK} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/payouts/b-1/export.csv", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != want || (want == http.StatusOK && (res.Header().Get("Content-Type") != "text/csv; charset=utf-8" ||
			res.Header().Get("Cache-Control") != "no-store" || res.Body.String() != "batch_id\n")) {
			t.Errorf("%s export: %d %v %q", token, res.Code, res.Header(), res.Body.String())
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
	status, env = call(t, h, http.MethodPost, "/api/v1/admin/payouts/holds", "full", `{"user_id":"c-7","reason":"fake views"}`)
	if status != http.StatusCreated || f.payouts.id != "c-7" || f.payouts.reason != "fake views" || f.payouts.actor != "staff-a" {
		t.Errorf("place hold: %d %v, passed %+v", status, env, f.payouts)
	}
	status, env = call(t, h, http.MethodPost, "/api/v1/admin/payouts/holds/h-3/release", "approver",
		`{"outcome":"cancelled","reason":"fraud confirmed","request_id":"r-1"}`)
	if status != http.StatusOK || f.payouts.id != "h-3/r-1" || f.payouts.kind != "cancelled" || f.payouts.reason != "fraud confirmed" || f.payouts.actor != "staff-b" {
		t.Errorf("release hold: %d %v, passed %+v", status, env, f.payouts)
	}
}
