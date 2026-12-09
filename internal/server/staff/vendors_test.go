package staff_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// payablesFake records what the vendor payable routes pass on; the rules are tested in
// internal/payable. With err set every method answers it, as the service would.
type payablesFake struct {
	req          *payable.NewRequest
	approved, by string
	reason       string
	filter       *payable.Filter
	dispute      *payable.NewDispute
	month        string
	err          error
	rejectStatus string // the status Reject answers; rejected when empty
}

func (f *payablesFake) Vendors(context.Context) ([]payable.Vendor, error) { return nil, f.err }

func (f *payablesFake) Statement(_ context.Context, vendor, month string) (payable.Statement, error) {
	f.month = month
	if f.err != nil {
		return payable.Statement{}, f.err
	}
	if vendor != "v1" {
		return payable.Statement{}, apperr.New(apperr.NotFound, "NOT_FOUND", "vendor not found")
	}
	return payable.Statement{VendorID: vendor, Month: month, OwedLAK: 17_500, ClosingLAK: 17_500, Lines: []payable.Line{}}, nil
}

func (f *payablesFake) RequestPayment(_ context.Context, n payable.NewRequest) (payable.Request, error) {
	f.req = &n
	if f.err != nil {
		return payable.Request{}, f.err
	}
	return payable.Request{ID: "p-1", Kind: n.Kind, VendorID: n.VendorID, AmountLAK: n.AmountLAK, RequestedBy: n.RequestedBy, Status: payable.StatusPending}, nil
}

func (f *payablesFake) Approve(_ context.Context, id, approver string) (payable.Request, error) {
	f.approved, f.by = id, approver
	if f.err != nil {
		return payable.Request{}, f.err
	}
	return payable.Request{ID: id, Status: payable.StatusApproved, DecidedBy: approver}, nil
}

func (f *payablesFake) Reject(_ context.Context, id, actor, reason string) (payable.Request, error) {
	f.by, f.reason = actor, reason
	if f.err != nil {
		return payable.Request{}, f.err
	}
	if f.rejectStatus != "" {
		return payable.Request{ID: id, Status: f.rejectStatus}, nil
	}
	return payable.Request{ID: id, Status: payable.StatusRejected}, nil
}

func (f *payablesFake) Get(_ context.Context, id string) (payable.Request, error) {
	return payable.Request{ID: id}, f.err
}

func (f *payablesFake) List(_ context.Context, fl payable.Filter) ([]payable.Request, error) {
	f.filter = &fl
	return nil, f.err
}

func (f *payablesFake) OpenDispute(_ context.Context, n payable.NewDispute) (payable.Dispute, error) {
	f.dispute = &n
	if f.err != nil {
		return payable.Dispute{}, f.err
	}
	return payable.Dispute{ID: "d-1", VendorID: n.VendorID, Status: payable.DisputeOpen}, nil
}

func (f *payablesFake) CloseDispute(_ context.Context, id, actor, reason string) (payable.Dispute, error) {
	f.by, f.reason = actor, reason
	if f.err != nil {
		return payable.Dispute{}, f.err
	}
	return payable.Dispute{ID: id, Status: payable.DisputeClosed}, nil
}

func (f *payablesFake) Disputes(_ context.Context, fl payable.Filter) ([]payable.Dispute, error) {
	f.filter = &fl
	return nil, f.err
}

// TestVendorPayableRoutes: actors are the token's subject, writes need bp.adjust, decisions need
// bp.approve and a fresh sign-in, the CSV needs bp.report.
func TestVendorPayableRoutes(t *testing.T) {
	f := &fake{}
	h := newRouter(f)
	body := `{"kind":"payment","vendor_id":"v1","month":"2026-11","amount_lak":17500,"bank_reference":"BCEL 1","reason":"November statement"}`
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/vendor-payments", "reader", body); status != http.StatusForbidden {
		t.Errorf("reader create: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/vendor-payments", "full", `{"kind":"payment","requested_by":"x"}`); status != http.StatusUnprocessableEntity {
		t.Errorf("unknown field: %d %v", status, env)
	}
	status, env := call(t, h, http.MethodPost, "/api/v1/admin/vendor-payments", "full", body)
	if status != http.StatusCreated || f.payables.req == nil || f.payables.req.RequestedBy != "staff-a" || f.payables.req.AmountLAK != 17_500 {
		t.Fatalf("create: %d %v %+v", status, env, f.payables.req)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/vendor-payments/p-1/approve", "stale", ``); status != http.StatusForbidden || errCode(env) != "STEP_UP_REQUIRED" {
		t.Errorf("stale approve: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/vendor-payments/p-1/approve", "approver", `{"x":1}`); status != http.StatusUnprocessableEntity {
		t.Errorf("approve with a body: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/vendor-payments/p-1/approve", "approver", `{}`); status != http.StatusOK ||
		f.payables.approved != "p-1" || f.payables.by != "staff-b" {
		t.Errorf("approve: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/vendor-payments/p-1/reject", "adjuster", `{"reason":"wrong bank"}`); status != http.StatusForbidden {
		t.Errorf("adjuster reject: %d %v", status, env)
	}
	if status, _ := call(t, h, http.MethodPost, "/api/v1/admin/vendor-payments/p-1/reject", "approver", `{"reason":"wrong bank"}`); status != http.StatusOK ||
		f.payables.reason != "wrong bank" {
		t.Errorf("reject: %d", status)
	}
	if status, _ := call(t, h, http.MethodGet, "/api/v1/admin/vendor-payments?status=pending&vendor_id=v1&month=2026-11&limit=7", "reader", ""); status != http.StatusOK ||
		*f.payables.filter != (payable.Filter{Status: "pending", VendorID: "v1", Month: "2026-11", Limit: 7}) {
		t.Errorf("list: %d %+v", status, f.payables.filter)
	}
	if status, _ := call(t, h, http.MethodGet, "/api/v1/admin/vendor-payments?limit=x", "reader", ""); status != http.StatusUnprocessableEntity {
		t.Errorf("bad limit: %d", status)
	}
	for _, path := range []string{"/api/v1/admin/vendors", "/api/v1/admin/vendor-payments/p-1", "/api/v1/admin/vendor-disputes",
		"/api/v1/admin/vendors/v1/statement?month=2026-11"} {
		if status, env := call(t, h, http.MethodGet, path, "reader", ""); status != http.StatusOK {
			t.Errorf("GET %s: %d %v", path, status, env)
		}
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/vendors/v9/statement?month=2026-11", "reader", ""); status != http.StatusNotFound {
		t.Errorf("unknown vendor: %d %v", status, env)
	}
	dispute := `{"vendor_id":"v1","month":"2026-11","voucher_id":42,"reason":"bill was lower"}`
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/vendor-disputes", "adjuster", dispute); status != http.StatusCreated ||
		f.payables.dispute == nil || *f.payables.dispute.VoucherID != 42 || f.payables.dispute.OpenedBy != "staff-j" {
		t.Errorf("open dispute: %d %v", status, env)
	}
	if status, _ := call(t, h, http.MethodPost, "/api/v1/admin/vendor-disputes/d-1/close", "adjuster", `{"reason":"checked the till"}`); status != http.StatusOK ||
		f.payables.by != "staff-j" {
		t.Errorf("close dispute: %d", status)
	}
}

func TestVendorStatementCSV(t *testing.T) {
	h := newRouter(&fake{})
	get := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/vendors/v1/statement.csv?month=2026-11", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}
	if res := get("reader"); res.Code != http.StatusForbidden {
		t.Errorf("reader: %d", res.Code)
	}
	res := get("report")
	if res.Code != http.StatusOK || !strings.HasPrefix(res.Header().Get("Content-Type"), "text/csv") ||
		!strings.Contains(res.Header().Get("Content-Disposition"), "vendor-statement-v1-2026-11.csv") ||
		!strings.Contains(res.Body.String(), "summary,owed,0 vouchers,17500") {
		t.Errorf("csv: %d %v\n%s", res.Code, res.Header(), res.Body.String())
	}
}

// TestVendorPayableErrorMappings: every route answers the service's refusals with the status and
// error.code of the contract (clients branch on the code), and a storage failure as a 500 that
// does not leak its text.
func TestVendorPayableErrorMappings(t *testing.T) {
	var (
		notFound      = apperr.New(apperr.NotFound, "NOT_FOUND", "vendor payment request not found")
		expired       = apperr.New(apperr.Conflict, "VENDOR_PAYMENT_EXPIRED", "expired")
		decided       = apperr.New(apperr.Conflict, "ALREADY_DECIDED", "decided")
		same          = apperr.New(apperr.Forbidden, "SAME_APPROVER", "second person")
		insufficient  = apperr.New(apperr.Invalid, "INSUFFICIENT_BALANCE", "owed less")
		notFinished   = apperr.New(apperr.Invalid, "MONTH_NOT_FINISHED", "running")
		notReady      = apperr.New(apperr.Invalid, "STATEMENT_NOT_READY", "the 3rd")
		disputeOpen   = apperr.New(apperr.Conflict, "DISPUTE_OPEN", "open")
		disputeClosed = apperr.New(apperr.Conflict, "DISPUTE_CLOSED", "closed")
		busy          = apperr.NewBusy(errors.New("deadlock detected"))
		storage       = errors.New("pq: connection reset by peer")
	)
	const (
		pay     = `{"kind":"payment","vendor_id":"v1","month":"2026-11","amount_lak":1,"bank_reference":"B","reason":"November"}`
		dispute = `{"vendor_id":"v1","month":"2026-11","reason":"bill was lower"}`
		reason  = `{"reason":"wrong bank"}`
	)
	cases := []struct {
		name, method, path, token, body string
		err                             error
		status                          int
		code                            string
	}{
		{"vendors storage", http.MethodGet, "/api/v1/admin/vendors", "reader", "", storage, 500, "INTERNAL_SERVER_ERROR"},
		{"vendors busy", http.MethodGet, "/api/v1/admin/vendors", "reader", "", busy, 503, apperr.CodeBusy},
		{"statement bad path", http.MethodGet, "/api/v1/admin/vendors/%25zz/statement?month=2026-11", "reader", "", nil, 422, "VALIDATION_ERROR"},
		{"statement running month", http.MethodGet, "/api/v1/admin/vendors/v1/statement?month=2026-12", "reader", "", notFinished, 422, "MONTH_NOT_FINISHED"},
		{"statement bad month", http.MethodGet, "/api/v1/admin/vendors/v1/statement?month=x", "reader", "", apperr.Validation("month must be YYYY-MM"), 422, "VALIDATION_ERROR"},
		{"csv unknown vendor", http.MethodGet, "/api/v1/admin/vendors/v1/statement.csv?month=2026-11", "report", "", notFound, 404, "NOT_FOUND"},
		{"list storage", http.MethodGet, "/api/v1/admin/vendor-payments", "reader", "", storage, 500, "INTERNAL_SERVER_ERROR"},
		{"list bad month", http.MethodGet, "/api/v1/admin/vendor-payments?month=2026-13", "reader", "", apperr.Validation("month must be YYYY-MM"), 422, "VALIDATION_ERROR"},
		{"get unknown", http.MethodGet, "/api/v1/admin/vendor-payments/p-9", "reader", "", notFound, 404, "NOT_FOUND"},
		{"create unknown vendor", http.MethodPost, "/api/v1/admin/vendor-payments", "full", pay, notFound, 404, "NOT_FOUND"},
		{"create above owed", http.MethodPost, "/api/v1/admin/vendor-payments", "full", pay, insufficient, 422, "INSUFFICIENT_BALANCE"},
		{"create before the 3rd", http.MethodPost, "/api/v1/admin/vendor-payments", "full", pay, notReady, 422, "STATEMENT_NOT_READY"},
		{"create short reason", http.MethodPost, "/api/v1/admin/vendor-payments", "full", pay, apperr.New(apperr.Invalid, "REASON_REQUIRED", "reason"), 422, "REASON_REQUIRED"},
		{"approve expired", http.MethodPost, "/api/v1/admin/vendor-payments/p-1/approve", "approver", `{}`, expired, 409, "VENDOR_PAYMENT_EXPIRED"},
		{"approve decided", http.MethodPost, "/api/v1/admin/vendor-payments/p-1/approve", "approver", "", decided, 409, "ALREADY_DECIDED"},
		{"approve own", http.MethodPost, "/api/v1/admin/vendor-payments/p-1/approve", "approver", "", same, 403, "SAME_APPROVER"},
		{"approve unknown", http.MethodPost, "/api/v1/admin/vendor-payments/p-9/approve", "approver", "", notFound, 404, "NOT_FOUND"},
		{"approve above owed", http.MethodPost, "/api/v1/admin/vendor-payments/p-1/approve", "approver", "", insufficient, 422, "INSUFFICIENT_BALANCE"},
		{"reject no body", http.MethodPost, "/api/v1/admin/vendor-payments/p-1/reject", "approver", "", nil, 422, "VALIDATION_ERROR"},
		{"reject expired", http.MethodPost, "/api/v1/admin/vendor-payments/p-1/reject", "approver", reason, expired, 409, "VENDOR_PAYMENT_EXPIRED"},
		{"reject unknown", http.MethodPost, "/api/v1/admin/vendor-payments/p-9/reject", "approver", reason, notFound, 404, "NOT_FOUND"},
		{"disputes bad limit", http.MethodGet, "/api/v1/admin/vendor-disputes?limit=ten", "reader", "", nil, 422, "VALIDATION_ERROR"},
		{"disputes bad status", http.MethodGet, "/api/v1/admin/vendor-disputes?status=pending", "reader", "", apperr.Validation("status"), 422, "VALIDATION_ERROR"},
		{"open dispute bad body", http.MethodPost, "/api/v1/admin/vendor-disputes", "adjuster", `{"vendor_id":1}`, nil, 422, "VALIDATION_ERROR"},
		{"open dispute twice", http.MethodPost, "/api/v1/admin/vendor-disputes", "adjuster", dispute, disputeOpen, 409, "DISPUTE_OPEN"},
		{"open dispute unknown vendor", http.MethodPost, "/api/v1/admin/vendor-disputes", "adjuster", dispute, notFound, 404, "NOT_FOUND"},
		{"close dispute bad body", http.MethodPost, "/api/v1/admin/vendor-disputes/d-1/close", "adjuster", `[]`, nil, 422, "VALIDATION_ERROR"},
		{"close dispute closed", http.MethodPost, "/api/v1/admin/vendor-disputes/d-1/close", "adjuster", reason, disputeClosed, 409, "DISPUTE_CLOSED"},
		{"close dispute unknown", http.MethodPost, "/api/v1/admin/vendor-disputes/d-9/close", "adjuster", reason, notFound, 404, "NOT_FOUND"},
	}
	for _, c := range cases {
		f := &fake{}
		f.payables.err = c.err
		status, env := call(t, newRouter(f), c.method, c.path, c.token, c.body)
		if status != c.status || errCode(env) != c.code {
			t.Errorf("%s: %d %s, want %d %s (%v)", c.name, status, errCode(env), c.status, c.code, env)
		}
		if errors.Is(c.err, storage) && strings.Contains(fmt.Sprint(env), "connection reset") {
			t.Errorf("%s: storage error leaked: %v", c.name, env)
		}
	}
}

// The requester's own reject is a withdrawal, and the route says so.
func TestVendorPaymentWithdrawMessage(t *testing.T) {
	f := &fake{}
	f.payables.rejectStatus = payable.StatusWithdrawn
	status, env := call(t, newRouter(f), http.MethodPost, "/api/v1/admin/vendor-payments/p-1/reject", "approver", `{"reason":"typo in amount"}`)
	if status != http.StatusOK || env["message"] != "Vendor payment request withdrawn" {
		t.Errorf("withdraw: %d %v", status, env)
	}
}
