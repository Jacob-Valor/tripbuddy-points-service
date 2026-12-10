package staff_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
)

// guaranteesFake records what the guarantee routes pass on; the rules are tested in
// internal/creatorcash.
type guaranteesFake struct {
	month  time.Time
	user   string
	by     creatorcash.Decider
	reason string
}

func (f *guaranteesFake) Creators(context.Context) (creatorcash.GuaranteeSummary, error) {
	return creatorcash.GuaranteeSummary{}, nil
}

func (f *guaranteesFake) Month(_ context.Context, m time.Time) (creatorcash.GuaranteeMonth, error) {
	f.month = m
	return creatorcash.GuaranteeMonth{Month: m}, nil
}

func (f *guaranteesFake) Approve(_ context.Context, m time.Time, userID string, by creatorcash.Decider) (creatorcash.GuaranteeLine, error) {
	f.month, f.user, f.by = m, userID, by
	return creatorcash.GuaranteeLine{UserID: userID, Month: m, Outcome: creatorcash.GuaranteeApproved}, nil
}

func (f *guaranteesFake) Exclude(_ context.Context, m time.Time, userID string, by creatorcash.Decider, reason string) (creatorcash.GuaranteeLine, error) {
	f.month, f.user, f.by, f.reason = m, userID, by, reason
	return creatorcash.GuaranteeLine{UserID: userID, Month: m, Outcome: creatorcash.GuaranteeExcluded, Reason: reason}, nil
}

// TestGuaranteeRoutes (req. 3, 9, 10, 12): reads need bp.read; approve and exclude need
// bp.approve and a fresh sign-in; the month and the escaped user_id reach the service with the
// token's sub and app_sub; a malformed month or body is 422.
func TestGuaranteeRoutes(t *testing.T) {
	for _, tc := range []struct {
		token, method, path, body string
		want                      int
	}{
		{"reader", http.MethodGet, "/api/v1/admin/guarantee/creators", "", http.StatusOK},
		{"reader", http.MethodGet, "/api/v1/admin/guarantee/2027-01", "", http.StatusOK},
		{"report", http.MethodGet, "/api/v1/admin/guarantee/2027-01", "", http.StatusForbidden},
		{"reader", http.MethodGet, "/api/v1/admin/guarantee/2027-1", "", http.StatusUnprocessableEntity},
		{"reader", http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/u1/approve", "", http.StatusForbidden},
		{"adjuster", http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/u1/exclude", `{"reason":"eight empty posts"}`, http.StatusForbidden},
		{"stale", http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/u1/approve", "", http.StatusForbidden},
		{"stale", http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/u1/exclude", `{"reason":"eight empty posts"}`, http.StatusForbidden},
		{"approver", http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/u1/approve", "", http.StatusOK},
		{"approver", http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/u1/exclude", `{"reason":"eight empty posts"}`, http.StatusOK},
		{"approver", http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/u1/exclude", ``, http.StatusUnprocessableEntity},
		{"approver", http.MethodPost, "/api/v1/admin/guarantee/2027-13/lines/u1/approve", "", http.StatusUnprocessableEntity},
	} {
		if status, env := call(t, newRouter(&fake{}), tc.method, tc.path, tc.token, tc.body); status != tc.want {
			t.Errorf("%s %s %s: %d %v", tc.token, tc.method, tc.path, status, env)
		}
	}

	f := &fake{}
	if status, env := call(t, newRouter(f), http.MethodPost, "/api/v1/admin/guarantee/2027-01/lines/u%2Fown/exclude", "own-app",
		`{"reason":"eight empty posts"}`); status != http.StatusOK {
		t.Fatalf("exclude: %d %v", status, env)
	}
	g := f.guarantees
	if g.user != "u/own" || g.month.Format("2006-01") != "2027-01" || g.by != (creatorcash.Decider{Subject: "staff-c", AppUser: "u-own"}) || g.reason != "eight empty posts" {
		t.Errorf("exclude passed %+v", g)
	}
}
