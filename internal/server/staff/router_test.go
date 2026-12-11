package staff_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/ratelimit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
	"github.com/paperplanehq/tripbuddy-points-service/internal/server/staff"
)

var now = time.Date(2026, 11, 24, 3, 0, 0, 0, time.UTC)

type tokens map[string]auth.Claims

func (t tokens) Verify(_ context.Context, raw string) (auth.Claims, error) {
	if c, ok := t[raw]; ok {
		return c, nil
	}
	return auth.Claims{}, auth.ErrInvalid
}

var allPerms = []string{"bp.read", "bp.adjust", "bp.approve", "bp.kill_switch", "bp.report", "bp.payout"}

// Staff tokens carry sid, amr and auth_time (ID7, ID13); "full" and "approver" signed in just now.
var staffTokens = tokens{
	"full":     staffToken("staff-a", now, "pwd"),
	"approver": staffToken("staff-b", now, "pwd"),
	"own-app":  withAppUser(staffToken("staff-c", now, "pwd"), "u-own"), // pass naming its holder's app account
	"reader":   {Subject: "staff-r", Audience: []string{"points-dashboard"}, Permissions: []string{"bp.read"}, SessionID: "sess-r"},
	"report":   {Subject: "staff-f", Audience: []string{"points-dashboard"}, Permissions: []string{"bp.report"}, SessionID: "sess-f"},
	"totp":     staffToken("staff-t", now, "pwd", "totp"),
	"adjuster": {Subject: "staff-j", Audience: []string{"points-dashboard"}, Permissions: []string{"bp.adjust"}, SessionID: "sess-j"},
	"stale":    staffToken("staff-s", now.Add(-5*time.Minute-time.Second), "pwd", "totp"),
	// auth_time ahead of this clock: within the token leeway it is clock drift; beyond it, refused.
	"skewed": staffToken("staff-k", now.Add(auth.Leeway), "pwd", "totp"),
	"future": staffToken("staff-f", now.Add(auth.Leeway+time.Second), "pwd", "totp"),
	"no-auth-time": {Subject: "staff-n", Audience: []string{"points-dashboard"}, Permissions: allPerms, SessionID: "sess-n",
		AMR: []string{"pwd", "totp"}},
	"no-sid":   {Subject: "staff-x", Audience: []string{"points-dashboard"}, Permissions: allPerms, AuthTime: now},
	"user":     {Subject: "u1", Permissions: allPerms, SessionID: "sess-u"},                                            // app user token: no audience
	"payments": {Subject: "staff-p", Audience: []string{"payments-admin"}, Permissions: allPerms, SessionID: "sess-p"}, // other service's staff token
	// bp.ban alone, signed in just now: shows the backend ban buttons and opens nothing here.
	"ban-only": {Subject: "staff-ban", Audience: []string{"points-dashboard"}, Permissions: []string{auth.PermBan},
		SessionID: "sess-ban", AMR: []string{"pwd", "totp"}, AuthTime: now},
}

func withAppUser(c auth.Claims, appUser string) auth.Claims {
	c.AppUser = appUser
	return c
}

func staffToken(sub string, authTime time.Time, amr ...string) auth.Claims {
	return auth.Claims{Subject: sub, Audience: []string{"points-dashboard"}, Permissions: allPerms, SessionID: "sess-" + sub,
		AMR: amr, AuthTime: authTime}
}

type fake struct {
	newReq    *adjust.NewRequest
	approved  string
	approver  string
	appUser   string // the approver's app_sub as Approve received it
	rejected  string
	change    *killswitch.Change
	before    int64
	rows      int // entries the wallet holds below the cursor; 0 means 2
	adjustErr error
	// Read-path failures and empty answers (nil slices) of the services behind the staff routes.
	listErr, walletErr, entriesErr, alertsErr, reportErr error
	empty                                                bool
	issues                                               issuesFake
	reviews                                              *reviewsFake
	testGroups                                           testGroupsFake
	records                                              userRecordsFake
	payables                                             payablesFake
	refusals                                             refusalsFake
	desk                                                 deskFake
	payouts                                              payoutsFake
	guarantees                                           guaranteesFake
}

func (f *fake) Request(_ context.Context, n adjust.NewRequest) (adjust.Request, error) {
	if e := audit.ValidReason(n.Reason); e != nil { // the service's one reason check
		return adjust.Request{}, e
	}
	f.newReq = &n
	return adjust.Request{ID: "adj-1", UserID: n.UserID, Amount: n.Amount, Status: adjust.StatusPending, RequestedAt: now}, f.adjustErr
}
func (f *fake) Approve(_ context.Context, id, approver, approverAppUser string) (adjust.Request, error) {
	f.approved, f.approver, f.appUser = id, approver, approverAppUser
	return adjust.Request{ID: id, Status: adjust.StatusApproved}, f.adjustErr
}
func (f *fake) Reject(_ context.Context, id, approver, reason string) (adjust.Request, error) {
	if e := audit.ValidReason(reason); e != nil { // the service's one reason check
		return adjust.Request{}, e
	}
	f.rejected, f.approver = id, approver
	return adjust.Request{ID: id, Status: adjust.StatusRejected}, f.adjustErr
}
func (f *fake) Get(_ context.Context, id string) (adjust.Request, error) {
	return adjust.Request{ID: id}, f.adjustErr
}
func (f *fake) List(context.Context, adjust.Filter) ([]adjust.Request, error) {
	if f.empty || f.listErr != nil {
		return nil, f.listErr
	}
	return []adjust.Request{{ID: "adj-1"}}, nil
}
func (f *fake) OpenDispute(_ context.Context, n adjust.NewDispute) (adjust.Dispute, error) {
	return adjust.Dispute{ID: "d-1", UserID: n.UserID, Status: adjust.DisputeOpen}, f.adjustErr
}
func (f *fake) AnswerDispute(_ context.Context, id, _ string) (adjust.Dispute, error) {
	return adjust.Dispute{ID: id, Status: adjust.DisputeOpen}, f.adjustErr
}
func (f *fake) NoChange(_ context.Context, id, _, reason string) (adjust.Dispute, error) {
	if e := audit.ValidReason(reason); e != nil {
		return adjust.Dispute{}, e
	}
	return adjust.Dispute{ID: id, Status: adjust.DisputeNoChange}, f.adjustErr
}
func (f *fake) Disputes(context.Context, adjust.DisputeFilter) ([]adjust.Dispute, error) {
	return []adjust.Dispute{{ID: "d-1"}}, f.listErr
}
func (f *fake) DisputeDetail(_ context.Context, id string) (adjust.DisputeDetail, error) {
	return adjust.DisputeDetail{Dispute: adjust.Dispute{ID: id}, Audit: []adjust.AuditLine{}}, f.adjustErr
}
func (f *fake) Wallet(context.Context, string) (ledger.WalletView, error) {
	return ledger.WalletView{Balance: 30, Locked: 10, Spendable: 20}, f.walletErr
}
func (f *fake) UserEntries(_ context.Context, _ string, before int64, limit int) ([]ledger.FeedEntry, error) {
	f.before = before
	if f.empty || f.entriesErr != nil {
		return nil, f.entriesErr
	}
	n := f.rows
	if n == 0 {
		n = 2
	}
	out := make([]ledger.FeedEntry, 0, min(n, limit))
	for i := range min(n, limit) {
		out = append(out, ledger.FeedEntry{ID: int64(100 - i)})
	}
	return out, nil
}

type switches struct{ f *fake }

func (s switches) List(context.Context) ([]killswitch.Switch, error) { return nil, nil }
func (s switches) Set(_ context.Context, c killswitch.Change) (killswitch.Switch, error) {
	if e := audit.ValidReason(c.Reason); e != nil { // the service's one reason check
		return killswitch.Switch{}, e
	}
	s.f.change = &c
	return killswitch.Switch{Key: c.Key, Off: c.Off, Reason: c.Reason, ChangedBy: c.ActorID, ChangedAt: now}, nil
}

func (f *fake) ActiveAlerts(context.Context) ([]monitor.Alert, error) {
	return []monitor.Alert{{ID: 1, Rule: "earn_spike", Summary: "earn spike", OpenedAt: now}}, f.alertsErr
}

func newRouter(f *fake) http.Handler {
	return newStaffRouter(f, staff.StaffAuth{StepUpMaxAge: 5 * time.Minute})
}

func newStaffRouter(f *fake, sa staff.StaffAuth) http.Handler {
	return newRouterAt(f, sa, func() time.Time { return now })
}

// newRouterAt runs config's default staff limits (STAFF_*) on the given clock; auth_time is
// measured against it too.
func newRouterAt(f *fake, sa staff.StaffAuth, clock func() time.Time) http.Handler {
	return staff.NewRouter(staff.Deps{
		Tokens: staffTokens, Staff: sa, Now: clock, Adjustments: f, Issues: &f.issues, Refusals: &f.refusals, VoucherDesk: &f.desk,
		Policy: staff.Policy{Adjust: adjust.Settings{ApprovalThreshold: 1000}, Earn: earn.Default, Report: report.Default,
			Payout: payout.Settings{MinimumLAK: 100_000, DeletionMinimumLAK: 20_000, CarryMonths: 6, BuildDay: 21}},
		Wallets: f, TestGroups: &f.testGroups, KillSwitches: switches{f},
		UserStatuses: ledger.NewUserStatuses(&f.records, earn.Default.TestGroup, 30*24*time.Hour, clock), Alerts: f, Reports: reports{err: f.reportErr}, Limits: defaultLimits,
		Statements: report.NewStatements(statementMoves{}, clock), Reviews: f.reviewsOrNew(),
		Farming:  report.NewFarming(farmingStore{}, report.FarmingDefault, clock),
		Payables: &f.payables, Payouts: &f.payouts, Guarantees: &f.guarantees,
		Ping: func(context.Context) error { return nil }, Log: slog.New(slog.DiscardHandler),
	})
}

var defaultLimits = staff.Limits{Writes: ratelimit.Rule{PerMinute: 10, Burst: 5}, Reads: ratelimit.Rule{PerMinute: 120, Burst: 120}}

func call(t *testing.T, h http.Handler, method, path, token, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	var env map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &env); err != nil {
		t.Fatalf("%s %s: body %q", method, path, res.Body.String())
	}
	return res.Code, env
}

func errCode(env map[string]any) string {
	e, _ := env["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func TestAdminRejectsWrongAudience(t *testing.T) {
	h := newRouter(&fake{})
	for _, tok := range []string{"", "garbage", "user", "payments", "no-sid"} {
		status, env := call(t, h, http.MethodGet, "/api/v1/admin/adjustments", tok, "")
		if status != http.StatusUnauthorized || errCode(env) != "AUTHENTICATION_ERROR" {
			t.Errorf("token %q: %d %s", tok, status, errCode(env))
		}
	}
}

func TestPermissionPerRoute(t *testing.T) {
	h := newRouter(&fake{})
	writes := []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/admin/adjustments", `{"user_id":"u1","amount":5,"reason":"event prize"}`},
		{http.MethodPost, "/api/v1/admin/adjustments/adj-1/approve", `{}`},
		{http.MethodPost, "/api/v1/admin/adjustments/adj-1/reject", `{"reason":"not eligible"}`},
		{http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", `{"off":true,"reason":"abuse wave"}`},
	}
	for _, w := range writes {
		status, env := call(t, h, w.method, w.path, "reader", w.body)
		if status != http.StatusForbidden || errCode(env) != "FORBIDDEN" {
			t.Errorf("reader %s %s: %d %s", w.method, w.path, status, errCode(env))
		}
	}
	for _, path := range []string{"/api/v1/admin/me", "/api/v1/admin/adjustments", "/api/v1/admin/adjustments/adj-1",
		"/api/v1/admin/kill-switches", "/api/v1/admin/wallets/u1", "/api/v1/admin/alerts",
		"/api/v1/admin/accounts/sponsor:s_cola", "/api/v1/admin/campaigns/c-1"} {
		if status, env := call(t, h, http.MethodGet, path, "reader", ""); status != http.StatusOK {
			t.Errorf("reader GET %s: %d %v", path, status, env)
		}
	}
}

// Creator cash totals across creators need bp.report (intent 0042 req. 20); the reader has only bp.read.
func TestCreatorCashReportRoutesNeedReport(t *testing.T) {
	h := newRouter(&fake{})
	for _, path := range []string{"/api/v1/admin/creator-cash/closes", "/api/v1/admin/creator-cash/closes/2027-01", "/api/v1/admin/creator-cash/holds"} {
		if status, env := call(t, h, http.MethodGet, path, "reader", ""); status != http.StatusForbidden || errCode(env) != "FORBIDDEN" {
			t.Errorf("reader GET %s: %d %s", path, status, errCode(env))
		}
	}
}

func TestWriteWithoutReason422(t *testing.T) {
	h := newRouter(&fake{})
	for _, w := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/admin/adjustments", `{"user_id":"u1","amount":5}`},
		{http.MethodPost, "/api/v1/admin/adjustments/adj-1/reject", `{"reason":"  "}`},
		{http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", `{"off":true}`},
	} {
		status, env := call(t, h, w.method, w.path, "full", w.body)
		if status != http.StatusUnprocessableEntity || errCode(env) != "REASON_REQUIRED" {
			t.Errorf("%s %s: %d %s", w.method, w.path, status, errCode(env))
		}
	}
}

func TestCreateAdjustmentUsesTokenSubject(t *testing.T) {
	f := &fake{}
	status, env := call(t, newRouter(f), http.MethodPost, "/api/v1/admin/adjustments", "full",
		`{"user_id":"u1","amount":-25,"reason":"duplicate post","requested_by":"someone-else"}`)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field accepted: %d %v", status, env)
	}
	status, env = call(t, newRouter(f), http.MethodPost, "/api/v1/admin/adjustments", "full", `{"user_id":"u1","amount":-25,"reason":"duplicate post"}`)
	if status != http.StatusCreated {
		t.Fatalf("%d %v", status, env)
	}
	if f.newReq == nil || *f.newReq != (adjust.NewRequest{UserID: "u1", Amount: -25, Reason: "duplicate post", RequestedBy: "staff-a"}) {
		t.Errorf("request = %+v", f.newReq)
	}
}

func TestApproveUsesTokenSubject(t *testing.T) {
	f := &fake{}
	if status, env := call(t, newRouter(f), http.MethodPost, "/api/v1/admin/adjustments/adj-7/approve", "approver", `{}`); status != http.StatusOK {
		t.Fatalf("%d %v", status, env)
	}
	if f.approved != "adj-7" || f.approver != "staff-b" || f.appUser != "" {
		t.Errorf("approved %q by %q (app %q)", f.approved, f.approver, f.appUser)
	}
}

// The pass's app_sub reaches the own-wallet rule on both calls (intent 0029).
func TestAdjustmentsPassTheAppAccount(t *testing.T) {
	f := &fake{}
	if status, env := call(t, newRouter(f), http.MethodPost, "/api/v1/admin/adjustments", "own-app",
		`{"user_id":"u-own","amount":5,"reason":"fix my streak"}`); status != http.StatusCreated {
		t.Fatalf("%d %v", status, env)
	}
	if f.newReq == nil || f.newReq.RequestedBy != "staff-c" || f.newReq.RequesterAppUser != "u-own" {
		t.Errorf("request = %+v", f.newReq)
	}
	if status, env := call(t, newRouter(f), http.MethodPost, "/api/v1/admin/adjustments/adj-7/approve", "own-app", `{}`); status != http.StatusOK {
		t.Fatalf("%d %v", status, env)
	}
	if f.approver != "staff-c" || f.appUser != "u-own" {
		t.Errorf("approve by %q app %q", f.approver, f.appUser)
	}
}

func TestAdjustErrorsMapToStatus(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{apperr.New(apperr.Forbidden, "SAME_APPROVER", "x"), 403, "SAME_APPROVER"},
		{apperr.NewBusy(errors.New("lock timeout")), 503, "SERVICE_BUSY"},
		{errors.New("db down"), 500, "INTERNAL_SERVER_ERROR"},
	}
	for _, c := range cases {
		status, env := call(t, newRouter(&fake{adjustErr: c.err}), http.MethodPost, "/api/v1/admin/adjustments/adj-1/approve", "approver", `{}`)
		if status != c.status || errCode(env) != c.code {
			t.Errorf("%v: %d %s, want %d %s", c.err, status, errCode(env), c.status, c.code)
		}
	}
}

func TestKillSwitchToggleAudited(t *testing.T) {
	f := &fake{}
	status, env := call(t, newRouter(f), http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", "full", `{"off":true,"reason":"abuse wave"}`)
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, env)
	}
	want := killswitch.Change{Key: "earn.rule.post", Off: true, Reason: "abuse wave", ActorID: "staff-a"}
	if f.change == nil || *f.change != want {
		t.Errorf("change = %+v", f.change)
	}
}

func TestWalletLookupPaged(t *testing.T) {
	f := &fake{}
	status, env := call(t, newRouter(f), http.MethodGet, "/api/v1/admin/wallets/u1?before=12", "reader", "")
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, env)
	}
	data := env["data"].(map[string]any)
	if _, more := data["next_before"]; f.before != 12 || data["balance"] != float64(30) || more || len(data["entries"].([]any)) != 2 {
		t.Errorf("last page: before = %d, data = %v", f.before, data)
	}
	if status, _ := call(t, newRouter(f), http.MethodGet, "/api/v1/admin/wallets/u1?before=x", "reader", ""); status != 422 {
		t.Errorf("bad cursor: %d", status)
	}
}

// A full page is not the last when older entries exist: next_before is the page's last id then, and
// absent when the page is exactly the rest.
func TestWalletNextBeforeOnlyWithMoreRows(t *testing.T) {
	for rows, wantNext := range map[int]float64{50: 0, 51: 51, 80: 51} {
		_, env := call(t, newRouter(&fake{rows: rows}), http.MethodGet, "/api/v1/admin/wallets/u1", "reader", "")
		data := env["data"].(map[string]any)
		next, has := data["next_before"].(float64)
		if len(data["entries"].([]any)) != 50 || has != (wantNext != 0) || (has && next != 100-49) {
			t.Errorf("%d rows: next_before = %v (has %v), entries = %d", rows, next, has, len(data["entries"].([]any)))
		}
	}
}

func TestMeShowsPermissionsAndPolicy(t *testing.T) {
	_, env := call(t, newRouter(&fake{}), http.MethodGet, "/api/v1/admin/me", "reader", "")
	data := env["data"].(map[string]any)
	if data["subject"] != "staff-r" || len(data["permissions"].([]any)) != 1 {
		t.Errorf("me = %v", data)
	}
	want := map[string]any{"approval_threshold": 1000.0, "max_amount": 1000000.0, "min_reason_len": 5.0, "point_value_lak": 10.0, "lock_days": 7.0,
		"approval_expiry_hours": 72.0, "issue_max_amount": 10_000_000.0, "sponsor_point_lak": 12.0, "campaign_max_quota_per_user_day": 10_000.0,
		"issue_expiry_hours": 72.0, "vendor_statement_ready_day": 3.0, "vendor_disputes_by_day": 7.0, "vendor_pay_by_day": 10.0,
		"vendor_payment_expiry_hours": 72.0, "creator_max_amount_lak": 2_000_000.0, "payout_minimum_lak": 100_000.0,
		"payout_deletion_minimum_lak": 20_000.0, "payout_carry_months": 6.0, "payout_build_day": 21.0, "payout_batch_expiry_hours": 72.0}
	if got := data["settings"].(map[string]any); !maps.Equal(got, want) {
		t.Errorf("settings = %v, want %v", got, want)
	}
}

func TestHealthzIsPublic(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	res := httptest.NewRecorder()
	newRouter(&fake{}).ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Errorf("healthz = %d", res.Code)
	}
}

func TestApproveAcceptsEmptyBody(t *testing.T) {
	h := newRouter(&fake{})
	for _, body := range []string{"", `{}`} {
		if status, env := call(t, h, http.MethodPost, "/api/v1/admin/adjustments/adj-7/approve", "approver", body); status != http.StatusOK {
			t.Errorf("body %q: %d %v", body, status, env)
		}
	}
	if status, _ := call(t, h, http.MethodPost, "/api/v1/admin/adjustments/adj-7/approve", "approver", `{"x":1}`); status != http.StatusUnprocessableEntity {
		t.Errorf("unknown field: %d", status)
	}
}

func TestBadLimitIs422(t *testing.T) {
	h := newRouter(&fake{})
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/adjustments?limit=abc", "reader", ""); status != http.StatusUnprocessableEntity || errCode(env) != "VALIDATION_ERROR" {
		t.Errorf("limit=abc: %d %s", status, errCode(env))
	}
	if status, _ := call(t, h, http.MethodGet, "/api/v1/admin/adjustments?limit=20", "reader", ""); status != http.StatusOK {
		t.Errorf("limit=20: %d", status)
	}
}

// /me tells the dashboard the values the services were built with (Deps.Policy), not package defaults.
func TestMeReportsThePolicyItWasGiven(t *testing.T) {
	es := earn.Default
	es.PostLock = 3*24*time.Hour + time.Hour
	rs := report.Default
	rs.PointValueLAK = 25
	h := staff.NewRouter(staff.Deps{
		Tokens: staffTokens, Adjustments: &fake{}, Policy: staff.Policy{Adjust: adjust.Settings{ApprovalThreshold: 777}, Earn: es, Report: rs,
			Payout: payout.Settings{MinimumLAK: 150_000}},
		Limits: defaultLimits, Now: time.Now, Ping: func(context.Context) error { return nil }, Log: slog.New(slog.DiscardHandler),
	})
	status, env := call(t, h, http.MethodGet, "/api/v1/admin/me", "full", "")
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, env)
	}
	got := env["data"].(map[string]any)["settings"].(map[string]any)
	if got["approval_threshold"] != 777.0 || got["point_value_lak"] != 25.0 || got["lock_days"] != 3.0 || got["payout_minimum_lak"] != 150_000.0 {
		t.Errorf("settings = %v", got)
	}
}

// MFA_REQUIRED only with STAFF_REQUIRE_TOTP on (T36, ID13), on every route, and only for a token
// whose amr lacks totp.
func TestMFARequiredOnlyWithFlag(t *testing.T) {
	for _, path := range []string{"/api/v1/admin/me", "/api/v1/admin/adjustments"} {
		if status, env := call(t, newRouter(&fake{}), http.MethodGet, path, "full", ""); status != http.StatusOK {
			t.Errorf("flag off, no totp, GET %s: %d %v", path, status, env)
		}
		on := newStaffRouter(&fake{}, staff.StaffAuth{RequireTOTP: true, StepUpMaxAge: 5 * time.Minute})
		if status, env := call(t, on, http.MethodGet, path, "full", ""); status != http.StatusForbidden || errCode(env) != "MFA_REQUIRED" {
			t.Errorf("flag on, no totp, GET %s: %d %s", path, status, errCode(env))
		}
		if status, env := call(t, on, http.MethodGet, path, "totp", ""); status != http.StatusOK {
			t.Errorf("flag on, totp, GET %s: %d %v", path, status, env)
		}
	}
}

// Step-up (ID13): approve, reject and turning a switch back on need auth_time within
// STEP_UP_MAX_AGE, and not more than auth.Leeway ahead of the clock; turning a switch off never does.
func TestStepUpRequired(t *testing.T) {
	needs := []struct{ name, method, path, body string }{
		{"approve", http.MethodPost, "/api/v1/admin/adjustments/adj-1/approve", `{}`},
		{"reject", http.MethodPost, "/api/v1/admin/adjustments/adj-1/reject", `{"reason":"not eligible"}`},
		{"switch on", http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", `{"off":false,"reason":"abuse over"}`},
	}
	for _, n := range needs {
		for _, tok := range []string{"stale", "no-auth-time", "future"} {
			f := &fake{}
			status, env := call(t, newRouter(f), n.method, n.path, tok, n.body)
			if status != http.StatusForbidden || errCode(env) != "STEP_UP_REQUIRED" {
				t.Errorf("%s with %s: %d %s", n.name, tok, status, errCode(env))
			}
			if f.approved != "" || f.rejected != "" || f.change != nil {
				t.Errorf("%s with %s reached the service: %+v", n.name, tok, f)
			}
		}
		for _, tok := range []string{"totp", "skewed"} {
			if status, env := call(t, newRouter(&fake{}), n.method, n.path, tok, n.body); status != http.StatusOK {
				t.Errorf("%s with a fresh auth_time (%s): %d %v", n.name, tok, status, env)
			}
		}
	}
	for _, tok := range []string{"stale", "no-auth-time", "future"} {
		f := &fake{}
		status, env := call(t, newRouter(f), http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", tok, `{"off":true,"reason":"abuse wave"}`)
		if status != http.StatusOK || f.change == nil || !f.change.Off {
			t.Errorf("switch off with %s: %d %v", tok, status, env)
		}
	}
}

// Service failures on read routes reach the envelope: retryable → 503 SERVICE_BUSY, anything else →
// 500 with the cause hidden.
func TestReadErrorsMapToStatus(t *testing.T) {
	routes := []struct {
		name, path string
		fake       func(error) *fake
	}{
		{"adjustments list", "/api/v1/admin/adjustments", func(e error) *fake { return &fake{listErr: e} }},
		{"adjustment get", "/api/v1/admin/adjustments/adj-1", func(e error) *fake { return &fake{adjustErr: e} }},
		{"wallet", "/api/v1/admin/wallets/u1", func(e error) *fake { return &fake{walletErr: e} }},
		{"wallet entries", "/api/v1/admin/wallets/u1", func(e error) *fake { return &fake{entriesErr: e} }},
		{"alerts", "/api/v1/admin/alerts", func(e error) *fake { return &fake{alertsErr: e} }},
		{"reports list", "/api/v1/admin/reports", func(e error) *fake { return &fake{reportErr: e} }},
		{"report download", "/api/v1/admin/reports/2026-11.csv", func(e error) *fake { return &fake{reportErr: e} }},
	}
	errs := []struct {
		err    error
		status int
		code   string
	}{
		{apperr.NewBusy(errors.New("lock timeout")), 503, "SERVICE_BUSY"},
		{errors.New("db down"), 500, "INTERNAL_SERVER_ERROR"},
	}
	for _, r := range routes {
		for _, e := range errs {
			status, env := call(t, newRouter(r.fake(e.err)), http.MethodGet, r.path, "full", "")
			if status != e.status || errCode(env) != e.code {
				t.Errorf("%s with %v: %d %s, want %d %s", r.name, e.err, status, errCode(env), e.status, e.code)
			}
			if strings.Contains(fmt.Sprint(env), "db down") {
				t.Errorf("%s leaks the cause: %v", r.name, env)
			}
		}
	}
}

// The dashboard iterates these lists: an empty result is [], never null.
func TestEmptyListsAreArrays(t *testing.T) {
	h := newRouter(&fake{empty: true})
	_, env := call(t, h, http.MethodGet, "/api/v1/admin/adjustments", "reader", "")
	if list, ok := env["data"].([]any); !ok || len(list) != 0 {
		t.Errorf("adjustments data = %#v, want []", env["data"])
	}
	_, env = call(t, h, http.MethodGet, "/api/v1/admin/wallets/u1", "reader", "")
	data, _ := env["data"].(map[string]any)
	if list, ok := data["entries"].([]any); !ok || len(list) != 0 {
		t.Errorf("wallet entries = %#v, want []", data["entries"])
	}
}

// A body without off (or not JSON) is refused before the service, so no switch changes by default.
func TestKillSwitchBodyRejects(t *testing.T) {
	for _, body := range []string{`{"reason":"abuse wave"}`, `{"off":null,"reason":"abuse wave"}`, `{"off":`, `not json`} {
		f := &fake{}
		status, env := call(t, newRouter(f), http.MethodPut, "/api/v1/admin/kill-switches/earn.rule.post", "full", body)
		if status != http.StatusUnprocessableEntity || errCode(env) != "VALIDATION_ERROR" || f.change != nil {
			t.Errorf("body %q: %d %s, change %+v", body, status, errCode(env), f.change)
		}
	}
}

// Router misses on the staff API stay in the envelope too: an unknown path is 404 NOT_FOUND and a
// known path with the wrong method is 405 METHOD_NOT_ALLOWED.
func TestRouterMissesAreEnveloped(t *testing.T) {
	h := newRouter(&fake{})
	for _, c := range []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodGet, "/nope", http.StatusNotFound, "NOT_FOUND"},
		{http.MethodDelete, "/healthz", http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED"},
	} {
		if status, env := call(t, h, c.method, c.path, "", ""); status != c.status || errCode(env) != c.code {
			t.Errorf("%s %s = %d %s, want %d %s", c.method, c.path, status, errCode(env), c.status, c.code)
		}
	}
}
