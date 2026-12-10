package public_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// The voucher routes of fakeLedger (intent 0034): they record what the handler passed.
type voucherCalls struct {
	issueErr   error
	issueDup   bool
	gotIssue   ledger.IssueRequest
	gotRedeem  ledger.RedeemRequest
	gotCancel  int64
	gotBefore  int64
	gotLimit   int
	entries    []ledger.FeedEntry
	listUserID string
}

func (f *fakeLedger) Issue(_ context.Context, r ledger.IssueRequest) (ledger.IssueResult, error) {
	f.vouchers.gotIssue = r
	if f.vouchers.issueErr != nil {
		return ledger.IssueResult{}, f.vouchers.issueErr
	}
	return ledger.IssueResult{Voucher: ledger.Voucher{ID: 7, UserID: r.UserID, Code: "0123456789", Status: ledger.VoucherIssued}, Duplicate: f.vouchers.issueDup}, nil
}

func (f *fakeLedger) UserVouchers(_ context.Context, userID string, before int64, limit int) ([]ledger.Voucher, error) {
	f.vouchers.listUserID, f.vouchers.gotBefore, f.vouchers.gotLimit = userID, before, limit
	return nil, nil
}

func (f *fakeLedger) Cancel(_ context.Context, userID string, id int64) (ledger.Voucher, error) {
	f.vouchers.gotCancel = id
	return ledger.Voucher{ID: id, UserID: userID, Status: ledger.VoucherCancelled}, nil
}

func (f *fakeLedger) Redeem(_ context.Context, r ledger.RedeemRequest) (ledger.RedeemResult, error) {
	f.vouchers.gotRedeem = r
	return ledger.RedeemResult{Scan: ledger.Scan{ScanID: r.ScanID, VendorID: r.VendorID, Result: ledger.ScanRedeemed}}, nil
}

func (f *fakeLedger) UserEntries(_ context.Context, userID string, before int64, limit int) ([]ledger.FeedEntry, error) {
	f.vouchers.listUserID, f.vouchers.gotBefore, f.vouchers.gotLimit = userID, before, limit
	return f.vouchers.entries, nil
}

func userRequest(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	tok := token(t, jwtSecret, jwt.MapClaims{"sub": "user-42", "type": "access", "exp": time.Now().Add(time.Hour).Unix()})
	r.Header.Set("Authorization", "Bearer "+tok)
	return r
}

const issueJSON = `{"request_id":"7f0c1e2a-3b4c-4d5e-8f60-718293a4b5c6","reward_id":"r-1","device_id":"dev-1"}`

func TestVoucherRoutesNeedUserToken(t *testing.T) {
	for _, rt := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/buddy-points/vouchers"},
		{http.MethodPost, "/api/v1/buddy-points/vouchers"},
		{http.MethodPost, "/api/v1/buddy-points/vouchers/1/cancel"},
		{http.MethodPost, "/api/v1/buddy-points/vouchers/redeem"},
		{http.MethodGet, "/api/v1/buddy-points/history"},
	} {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			f := &fakeLedger{}
			res, body := serve(newServer(f), httptest.NewRequest(rt.method, rt.path, strings.NewReader(issueJSON)))
			assertError(t, res, body, http.StatusUnauthorized, "AUTHENTICATION_ERROR")
			if f.vouchers.gotIssue.UserID != "" || f.vouchers.listUserID != "" {
				t.Error("the service was called without a token")
			}
		})
	}
}

func TestPostVoucher(t *testing.T) {
	f := &fakeLedger{}
	res, body := serve(newServer(f), userRequest(t, http.MethodPost, "/api/v1/buddy-points/vouchers", issueJSON))
	if res.Code != http.StatusCreated || body["success"] != true {
		t.Fatalf("status = %d, body %v", res.Code, body)
	}
	want := ledger.IssueRequest{UserID: "user-42", RequestID: "7f0c1e2a-3b4c-4d5e-8f60-718293a4b5c6", RewardID: "r-1", DeviceID: "dev-1"}
	if f.vouchers.gotIssue != want {
		t.Errorf("issue = %+v, want %+v", f.vouchers.gotIssue, want)
	}

	f.vouchers.issueDup = true
	if res, _ := serve(newServer(f), userRequest(t, http.MethodPost, "/api/v1/buddy-points/vouchers", issueJSON)); res.Code != http.StatusOK {
		t.Errorf("retry status = %d, want 200", res.Code)
	}
}

func TestPostVoucherRejects(t *testing.T) {
	cases := []struct {
		name, body string
		err        error
		status     int
		code       string
	}{
		{"unknown field", `{"request_id":"x","user_id":"someone-else"}`, nil, http.StatusUnprocessableEntity, "VALIDATION_ERROR"},
		{"not enough points", issueJSON, apperr.New(apperr.Conflict, ledger.CodeInsufficientPoints, "no"), http.StatusConflict, ledger.CodeInsufficientPoints},
		{"banned", issueJSON, apperr.New(apperr.Forbidden, ledger.CodeUserBanned, "no"), http.StatusForbidden, ledger.CodeUserBanned},
		{"busy", issueJSON, apperr.NewBusy(context.DeadlineExceeded), http.StatusServiceUnavailable, apperr.CodeBusy},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeLedger{vouchers: voucherCalls{issueErr: c.err}}
			res, body := serve(newServer(f), userRequest(t, http.MethodPost, "/api/v1/buddy-points/vouchers", c.body))
			assertError(t, res, body, c.status, c.code)
		})
	}
}

func TestPostCancel(t *testing.T) {
	f := &fakeLedger{}
	res, body := serve(newServer(f), userRequest(t, http.MethodPost, "/api/v1/buddy-points/vouchers/41/cancel", ""))
	if res.Code != http.StatusOK || f.vouchers.gotCancel != 41 {
		t.Fatalf("status = %d, cancelled %d, body %v", res.Code, f.vouchers.gotCancel, body)
	}
	res, body = serve(newServer(f), userRequest(t, http.MethodPost, "/api/v1/buddy-points/vouchers/abc/cancel", ""))
	assertError(t, res, body, http.StatusNotFound, ledger.CodeVoucherNotFound)
}

// The staff member is the token's user: a staff_user_id in the body is refused, not trusted.
func TestPostRedeemUsesTokenUser(t *testing.T) {
	f := &fakeLedger{}
	body := `{"scan_id":"0b0c1e2a-3b4c-4d5e-8f60-718293a4b5c6","vendor_id":"v-1","code":"abcd-efgh-jk","bill_amount_lak":30000}`
	res, out := serve(newServer(f), userRequest(t, http.MethodPost, "/api/v1/buddy-points/vouchers/redeem", body))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %v", res.Code, out)
	}
	if got := f.vouchers.gotRedeem; got.StaffUserID != "user-42" || got.VendorID != "v-1" || got.BillAmountLAK != 30000 {
		t.Errorf("redeem = %+v", got)
	}
	spoof := strings.Replace(body, `"vendor_id"`, `"staff_user_id":"x","vendor_id"`, 1)
	res, out = serve(newServer(f), userRequest(t, http.MethodPost, "/api/v1/buddy-points/vouchers/redeem", spoof))
	assertError(t, res, out, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
}

func TestGetHistoryPages(t *testing.T) {
	es := make([]ledger.FeedEntry, ledger.DefaultEntriesLimit+1)
	for i := range es {
		es[i] = ledger.FeedEntry{ID: int64(100 - i)}
	}
	f := &fakeLedger{vouchers: voucherCalls{entries: es}}
	res, body := serve(newServer(f), userRequest(t, http.MethodGet, "/api/v1/buddy-points/history?before=101", ""))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %v", res.Code, body)
	}
	if f.vouchers.listUserID != "user-42" || f.vouchers.gotBefore != 101 || f.vouchers.gotLimit != ledger.DefaultEntriesLimit+1 {
		t.Errorf("asked %q before %d limit %d", f.vouchers.listUserID, f.vouchers.gotBefore, f.vouchers.gotLimit)
	}
	data := body["data"].(map[string]any)
	if n := len(data["entries"].([]any)); n != ledger.DefaultEntriesLimit {
		t.Errorf("entries = %d", n)
	}
	if data["next_before"] != float64(100-ledger.DefaultEntriesLimit+1) {
		t.Errorf("next_before = %v", data["next_before"])
	}
	res, body = serve(newServer(f), userRequest(t, http.MethodGet, "/api/v1/buddy-points/history?before=-1", ""))
	assertError(t, res, body, http.StatusUnprocessableEntity, "VALIDATION_ERROR")
}
