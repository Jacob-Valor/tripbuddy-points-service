package staff_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// payablesFake records what the vendor payable routes pass on; the rules are tested in
// internal/payable.
type payablesFake struct {
	req          *payable.NewRequest
	approved, by string
	reason       string
	filter       *payable.Filter
	dispute      *payable.NewDispute
	month        string
}

func (f *payablesFake) Vendors(context.Context) ([]payable.Vendor, error) { return nil, nil }

func (f *payablesFake) Statement(_ context.Context, vendor, month string) (payable.Statement, error) {
	f.month = month
	if vendor != "v1" {
		return payable.Statement{}, apperr.New(apperr.NotFound, "NOT_FOUND", "vendor not found")
	}
	return payable.Statement{VendorID: vendor, Month: month, OwedLAK: 17_500, ClosingLAK: 17_500, Lines: []payable.Line{}}, nil
}

func (f *payablesFake) RequestPayment(_ context.Context, n payable.NewRequest) (payable.Request, error) {
	f.req = &n
	return payable.Request{ID: "p-1", Kind: n.Kind, VendorID: n.VendorID, AmountLAK: n.AmountLAK, RequestedBy: n.RequestedBy, Status: payable.StatusPending}, nil
}

func (f *payablesFake) Approve(_ context.Context, id, approver string) (payable.Request, error) {
	f.approved, f.by = id, approver
	return payable.Request{ID: id, Status: payable.StatusApproved, DecidedBy: approver}, nil
}

func (f *payablesFake) Reject(_ context.Context, id, actor, reason string) (payable.Request, error) {
	f.by, f.reason = actor, reason
	return payable.Request{ID: id, Status: payable.StatusRejected}, nil
}

func (f *payablesFake) Get(_ context.Context, id string) (payable.Request, error) {
	return payable.Request{ID: id}, nil
}

func (f *payablesFake) List(_ context.Context, fl payable.Filter) ([]payable.Request, error) {
	f.filter = &fl
	return nil, nil
}

func (f *payablesFake) OpenDispute(_ context.Context, n payable.NewDispute) (payable.Dispute, error) {
	f.dispute = &n
	return payable.Dispute{ID: "d-1", VendorID: n.VendorID, Status: payable.DisputeOpen}, nil
}

func (f *payablesFake) CloseDispute(_ context.Context, id, actor, reason string) (payable.Dispute, error) {
	f.by, f.reason = actor, reason
	return payable.Dispute{ID: id, Status: payable.DisputeClosed}, nil
}

func (f *payablesFake) Disputes(_ context.Context, fl payable.Filter) ([]payable.Dispute, error) {
	f.filter = &fl
	return nil, nil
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
