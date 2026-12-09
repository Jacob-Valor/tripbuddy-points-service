package staff_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// refusalsFake records what the refusal refund routes pass on; the rules are tested in internal/adjust.
type refusalsFake struct {
	req          *adjust.NewRefusal
	approved, by string
	appUser      string // the approver's app_sub as Approve received it
	reason       string
	listed       *adjust.RefusalFilter
	err          error
}

func (f *refusalsFake) Request(_ context.Context, n adjust.NewRefusal) (adjust.Refusal, error) {
	if e := audit.ValidReason(n.Reason); e != nil {
		return adjust.Refusal{}, e
	}
	f.req = &n
	return adjust.Refusal{ID: "rf-1", VoucherID: n.VoucherID, Status: adjust.StatusPending, RequestedBy: n.RequestedBy}, f.err
}

func (f *refusalsFake) Approve(_ context.Context, id, approver, approverAppUser string) (adjust.Refusal, error) {
	f.approved, f.by, f.appUser = id, approver, approverAppUser
	return adjust.Refusal{ID: id, Status: adjust.StatusApproved}, f.err
}

func (f *refusalsFake) Reject(_ context.Context, id, actor, reason string) (adjust.Refusal, error) {
	f.by, f.reason = actor, reason
	status := adjust.StatusRejected
	if actor == "staff-a" { // the requester in these tests
		status = adjust.StatusWithdrawn
	}
	return adjust.Refusal{ID: id, Status: status}, f.err
}

func (f *refusalsFake) Get(_ context.Context, id string) (adjust.Refusal, error) {
	return adjust.Refusal{ID: id}, f.err
}

func (f *refusalsFake) List(_ context.Context, fl adjust.RefusalFilter) ([]adjust.Refusal, error) {
	f.listed = &fl
	return nil, f.err
}

// deskFake answers the voucher reads; next pages appear when a call asks for more than it holds.
type deskFake struct {
	user, vendor, after, code string
	before                    int64
	rows                      int
}

func (d *deskFake) ByID(_ context.Context, id int64) (ledger.VoucherDetail, error) {
	if id != 7 {
		return ledger.VoucherDetail{}, apperr.New(apperr.NotFound, ledger.CodeVoucherNotFound, "no")
	}
	return ledger.VoucherDetail{Voucher: ledger.Voucher{ID: 7, Code: "ABCDEFGHJK"},
		Scans: []ledger.StaffScan{{ScanID: "s1", Code: "ABCDEFGHJK"}}}, nil
}

func (d *deskFake) ByCode(_ context.Context, code string) (ledger.VoucherDetail, error) {
	d.code = code
	return ledger.VoucherDetail{Voucher: ledger.Voucher{ID: 7, Code: code}}, nil
}

func (d *deskFake) UserVouchers(_ context.Context, userID string, before int64, limit int) ([]ledger.Voucher, error) {
	d.user, d.before = userID, before
	out := []ledger.Voucher{}
	for i := range min(d.rows, limit) {
		out = append(out, ledger.Voucher{ID: int64(1000 - i), Code: "ABCDEFGHJK"})
	}
	return out, nil
}

func (d *deskFake) Rewards(_ context.Context, vendorID, after string, limit int) ([]ledger.RewardSnapshot, error) {
	d.vendor, d.after = vendorID, after
	var out []ledger.RewardSnapshot
	for i := range min(d.rows, limit) {
		out = append(out, ledger.RewardSnapshot{Reward: ledger.Reward{RewardID: string(rune('a' + i%26))}})
	}
	return out, nil
}

func (d *deskFake) VendorStaff(_ context.Context, vendorID string) ([]ledger.VendorStaff, error) {
	d.vendor = vendorID
	return nil, nil
}

func TestVoucherRefundRoutes(t *testing.T) {
	f := &fake{}
	h := newRouter(f)
	body := `{"voucher_id":42,"reason":"shop refused the voucher"}`
	if status, _ := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds", "reader", body); status != http.StatusForbidden {
		t.Errorf("reader create: %d", status)
	}
	if status, _ := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds", "full", `{"voucher_id":42,"reason":"x","requested_by":"y"}`); status != http.StatusUnprocessableEntity {
		t.Errorf("unknown field: %d", status)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds", "full", `{"voucher_id":42}`); status != http.StatusUnprocessableEntity || errCode(env) != "REASON_REQUIRED" {
		t.Errorf("no reason: %d %v", status, env)
	}
	status, env := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds", "adjuster", body)
	if status != http.StatusCreated || f.refusals.req == nil || *f.refusals.req != (adjust.NewRefusal{VoucherID: 42, Reason: "shop refused the voucher", RequestedBy: "staff-j"}) {
		t.Fatalf("create: %d %v %+v", status, env, f.refusals.req)
	}
	if status, _ := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/approve", "adjuster", `{}`); status != http.StatusForbidden {
		t.Errorf("adjuster approve: %d", status)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/approve", "stale", `{}`); status != http.StatusForbidden || errCode(env) != "STEP_UP_REQUIRED" {
		t.Errorf("stale approve: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/reject", "stale", `{"reason":"vendor says it was used"}`); status != http.StatusForbidden || errCode(env) != "STEP_UP_REQUIRED" {
		t.Errorf("stale reject: %d %v", status, env)
	}
	if status, _ := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/approve", "approver", `{"x":1}`); status != http.StatusUnprocessableEntity {
		t.Errorf("approve with a body: %d", status)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/approve", "approver", ``); status != http.StatusOK || f.refusals.approved != "rf-1" || f.refusals.by != "staff-b" || env["message"] != "Refund approved" {
		t.Errorf("approve: %d %v %+v", status, env, f.refusals)
	}
	// The pass's app_sub reaches the own-voucher rule.
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/approve", "own-app", ``); status != http.StatusOK || f.refusals.by != "staff-c" || f.refusals.appUser != "u-own" {
		t.Errorf("approve with app_sub: %d %v %+v", status, env, f.refusals)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/reject", "full", `{"reason":"asked by mistake"}`); status != http.StatusOK || env["message"] != "Refund withdrawn" {
		t.Errorf("withdraw: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/reject", "approver", `{"reason":"vendor says it was used"}`); status != http.StatusOK || env["message"] != "Refund rejected" || f.refusals.reason != "vendor says it was used" {
		t.Errorf("reject: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/reject", "approver", `{`); status != http.StatusUnprocessableEntity {
		t.Errorf("bad body: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/voucher-refunds?status=pending&user_id=u1&voucher_id=42&limit=5", "reader", ""); status != http.StatusOK ||
		f.refusals.listed == nil || *f.refusals.listed != (adjust.RefusalFilter{Status: "pending", UserID: "u1", VoucherID: 42, Limit: 5}) {
		t.Errorf("list: %d %v %+v", status, env, f.refusals.listed)
	} else if data, ok := env["data"].([]any); !ok || len(data) != 0 {
		t.Errorf("empty list = %v", env["data"])
	}
	for _, q := range []string{"voucher_id=x", "voucher_id=0", "limit=x"} {
		if status, _ := call(t, h, http.MethodGet, "/api/v1/admin/voucher-refunds?"+q, "reader", ""); status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", q, status)
		}
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/voucher-refunds/rf-9", "reader", ""); status != http.StatusOK {
		t.Errorf("get: %d %v", status, env)
	}
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{apperr.New(apperr.Forbidden, "SAME_APPROVER", "x"), 403, "SAME_APPROVER"},
		{apperr.New(apperr.Forbidden, "SELF_ADJUSTMENT", "x"), 403, "SELF_ADJUSTMENT"},
		{apperr.New(apperr.Conflict, ledger.CodeVoucherClosed, "x"), 409, ledger.CodeVoucherClosed},
		{apperr.New(apperr.Conflict, "ADJUSTMENT_EXPIRED", "x"), 409, "ADJUSTMENT_EXPIRED"},
	}
	for _, c := range cases {
		g := &fake{refusals: refusalsFake{err: c.err}}
		h := newRouter(g)
		for _, w := range []struct{ method, path, body string }{
			{http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/approve", `{}`},
			{http.MethodPost, "/api/v1/admin/voucher-refunds/rf-1/reject", `{"reason":"not refused at all"}`},
			{http.MethodPost, "/api/v1/admin/voucher-refunds", body},
			{http.MethodGet, "/api/v1/admin/voucher-refunds/rf-1", ""},
			{http.MethodGet, "/api/v1/admin/voucher-refunds", ""},
		} {
			if status, env := call(t, h, w.method, w.path, "approver", w.body); status != c.status || errCode(env) != c.code {
				t.Errorf("%s %s with %v: %d %s", w.method, w.path, c.err, status, errCode(env))
			}
		}
	}
}

func TestVoucherReadRoutes(t *testing.T) {
	f := &fake{desk: deskFake{rows: 51}}
	h := newRouter(f)
	status, env := call(t, h, http.MethodGet, "/api/v1/admin/vouchers?user_id=u1&before=900", "reader", "")
	data, _ := env["data"].(map[string]any)
	if vs, _ := data["vouchers"].([]any); status != http.StatusOK || len(vs) != 50 || data["next_before"] != float64(951) || f.desk.user != "u1" || f.desk.before != 900 {
		t.Errorf("vouchers: %d %v", status, data["next_before"])
	}
	if status, _ := call(t, h, http.MethodGet, "/api/v1/admin/vouchers?user_id=u1&before=-1", "reader", ""); status != http.StatusUnprocessableEntity {
		t.Errorf("bad before: %d", status)
	}
	status, env = call(t, h, http.MethodGet, "/api/v1/admin/rewards?vendor_id=v1&after=r0", "reader", "")
	data, _ = env["data"].(map[string]any)
	if rs, _ := data["rewards"].([]any); status != http.StatusOK || len(rs) != 50 || data["next_after"] == nil || f.desk.vendor != "v1" || f.desk.after != "r0" {
		t.Errorf("rewards: %d %v", status, data["next_after"])
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/vouchers/7", "reader", ""); status != http.StatusOK {
		t.Errorf("by id: %d %v", status, env)
	}
	for _, p := range []string{"/api/v1/admin/vouchers/8", "/api/v1/admin/vouchers/abc"} {
		if status, env := call(t, h, http.MethodGet, p, "reader", ""); status != http.StatusNotFound || errCode(env) != ledger.CodeVoucherNotFound {
			t.Errorf("%s: %d %v", p, status, env)
		}
	}
	if status, _ := call(t, h, http.MethodGet, "/api/v1/admin/vouchers/by-code/abcd-efgh-jk", "reader", ""); status != http.StatusOK || f.desk.code != "abcd-efgh-jk" {
		t.Errorf("by code: %d %q", status, f.desk.code)
	}
	status, env = call(t, h, http.MethodGet, "/api/v1/admin/vendors/v1/staff", "reader", "")
	if list, ok := env["data"].([]any); status != http.StatusOK || !ok || len(list) != 0 || f.desk.vendor != "v1" {
		t.Errorf("staff: %d %v", status, env)
	}
	g := &fake{}
	h = newRouter(g)
	status, env = call(t, h, http.MethodGet, "/api/v1/admin/vouchers?user_id=u2", "reader", "")
	data, _ = env["data"].(map[string]any)
	if vs, ok := data["vouchers"].([]any); status != http.StatusOK || !ok || len(vs) != 0 || data["next_before"] != nil {
		t.Errorf("empty vouchers: %d %v", status, data)
	}
	status, env = call(t, h, http.MethodGet, "/api/v1/admin/rewards", "reader", "")
	data, _ = env["data"].(map[string]any)
	if rs, ok := data["rewards"].([]any); status != http.StatusOK || !ok || len(rs) != 0 {
		t.Errorf("empty rewards: %d %v", status, data)
	}
	for _, p := range []string{"/api/v1/admin/vouchers?user_id=u1", "/api/v1/admin/vouchers/7", "/api/v1/admin/rewards", "/api/v1/admin/vendors/v1/staff"} {
		if status, _ := call(t, h, http.MethodGet, p, "report", ""); status != http.StatusForbidden {
			t.Errorf("no bp.read %s: %d", p, status)
		}
	}
}

// A live code works like cash: bp.read alone sees its last 4 characters, bp.adjust the whole code
// (the voucher, its scans and a user's list).
func TestVoucherCodesMaskedWithoutAdjust(t *testing.T) {
	h := newRouter(&fake{desk: deskFake{rows: 1}})
	for _, c := range []struct{ token, want string }{{"reader", "******GHJK"}, {"full", "ABCDEFGHJK"}} {
		_, env := call(t, h, http.MethodGet, "/api/v1/admin/vouchers/7", c.token, "")
		data, _ := env["data"].(map[string]any)
		scans, _ := data["scans"].([]any)
		if len(scans) != 1 || data["code"] != c.want || scans[0].(map[string]any)["code"] != c.want {
			t.Errorf("%s by id: %v", c.token, data)
		}
		_, env = call(t, h, http.MethodGet, "/api/v1/admin/vouchers/by-code/ABCDEFGHJK", c.token, "")
		if data, _ := env["data"].(map[string]any); data["code"] != c.want {
			t.Errorf("%s by code: %v", c.token, data["code"])
		}
		_, env = call(t, h, http.MethodGet, "/api/v1/admin/vouchers?user_id=u1", c.token, "")
		data, _ = env["data"].(map[string]any)
		if vs, _ := data["vouchers"].([]any); len(vs) != 1 || vs[0].(map[string]any)["code"] != c.want {
			t.Errorf("%s list: %v", c.token, vs)
		}
	}
}
