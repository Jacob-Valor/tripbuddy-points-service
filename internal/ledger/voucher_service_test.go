package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// The voucher service on the in-memory repo: every branch of Issue, Cancel, Redeem, expiry and the
// snapshot events. The same flows run on Postgres in pgrepo/e2e_voucher_test.go.

type voucherFixture struct {
	m   *memRepo
	sw  offSwitches
	now time.Time
	svc *ledger.Service
	vs  *ledger.Vouchers
}

const (
	vendor = "v1"
	reward = "r1"
	staff  = "s1"
)

func reqID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func newVoucherFixture(t *testing.T) *voucherFixture {
	t.Helper()
	f := &voucherFixture{m: newMemRepo(), sw: offSwitches{}, now: occurred}
	f.m.initVouchers()
	clock := func() time.Time { return f.now }
	f.svc = ledger.NewService(f.m, f.sw, earn.Default, clock)
	f.vs = ledger.NewVouchers(f.svc, f.m, f.sw, ledger.DefaultVoucherSettings, nil, clock)
	f.event(t, ledger.EventRewardUpserted, rewardData(1, ""))
	f.event(t, ledger.EventVendorStaffChanged, fmt.Sprintf(`{"vendor_id":%q,"user_id":%q,"active":true,"version":1}`, vendor, staff))
	return f
}

func rewardData(version int, extra string) string {
	return fmt.Sprintf(`{"reward_id":%q,"vendor_id":%q,"cost_points":500,"face_value_lak":5000,"tripbuddy_share_lak":5000,`+
		`"funded_by":"tripbuddy","min_bill_lak":15000,"min_age":13,"version":%d%s}`, reward, vendor, version, extra)
}

var eventSeq int

func (f *voucherFixture) handle(typ, data string) (ledger.EventResult, error) {
	eventSeq++
	id := fmt.Sprintf("e%d", eventSeq)
	raw := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`, id, typ, occurred.Format(time.RFC3339), data)
	return f.svc.HandleEvent(context.Background(), ledger.Event{EventID: id, Type: typ, OccurredAt: occurred, Data: []byte(data)}, []byte(raw))
}

func (f *voucherFixture) event(t *testing.T, typ, data string) ledger.EventResult {
	t.Helper()
	res, err := f.handle(typ, data)
	if err != nil {
		t.Fatalf("%s: %v", typ, err)
	}
	return res
}

// give credits spendable points.
func (f *voucherFixture) give(t *testing.T, user string, points int) {
	t.Helper()
	eventSeq++
	err := f.m.InTx(context.Background(), func(tx ledger.Tx) error {
		_, err := f.svc.PostEntry(context.Background(), tx, ledger.NewEntry{UserID: user, Type: ledger.TypeAdmin,
			Category: ledger.CategoryAdmin, Amount: points, RuleKey: fmt.Sprintf("credit:%d", eventSeq), FundedBy: ledger.FundedTripbuddy,
			Reason: "test", SourceType: ledger.SourceAdjustment, SourceID: "t"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (f *voucherFixture) issue(t *testing.T, user string, n int) ledger.Voucher {
	t.Helper()
	res, err := f.vs.Issue(context.Background(), ledger.IssueRequest{UserID: user, RequestID: reqID(n), RewardID: reward, DeviceID: "d1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	return res.Voucher
}

func (f *voucherFixture) redeem(code string, scan int, bill int64) (ledger.RedeemResult, error) {
	return f.vs.Redeem(context.Background(), ledger.RedeemRequest{ScanID: reqID(scan), VendorID: vendor, StaffUserID: staff, Code: code, BillAmountLAK: bill})
}

func codeOf(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestVoucherIssueValidation(t *testing.T) {
	f := newVoucherFixture(t)
	long := strings.Repeat("x", ledger.MaxIDLen+1)
	for _, r := range []ledger.IssueRequest{
		{RequestID: reqID(1), RewardID: reward},
		{UserID: "u", RequestID: "not-a-uuid", RewardID: reward},
		{UserID: "u", RequestID: reqID(1)},
		{UserID: "u", RequestID: reqID(1), RewardID: long},
		{UserID: "u", RequestID: reqID(1), RewardID: reward, DeviceID: long},
	} {
		if _, err := f.vs.Issue(context.Background(), r); codeOf(err) != "VALIDATION_ERROR" {
			t.Errorf("%+v: %v", r, err)
		}
	}
}

func TestVoucherIssueReplayAndReuse(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 600)
	v := f.issue(t, "u", 1)
	if v.Status != ledger.VoucherIssued || v.CostPoints != 500 || len(v.Code) != ledger.CodeLen || !v.ExpiresAt.Equal(occurred.Add(30*24*time.Hour)) {
		t.Fatalf("voucher = %+v", v)
	}
	res, err := f.vs.Issue(context.Background(), ledger.IssueRequest{UserID: "u", RequestID: reqID(1), RewardID: reward, DeviceID: "d1"})
	if err != nil || !res.Duplicate || res.Voucher.ID != v.ID {
		t.Errorf("replay = %+v, %v", res, err)
	}
	if _, err := f.vs.Issue(context.Background(), ledger.IssueRequest{UserID: "u", RequestID: reqID(1), RewardID: reward}); codeOf(err) != ledger.CodeRequestReused {
		t.Errorf("reuse = %v", err)
	}
	if w := f.m.wallets["u"]; w.Balance != 100 {
		t.Errorf("balance = %d", w.Balance)
	}
}

// TestVoucherIssuePaused: redeem.issue off refuses a new issue with no points moved; a replayed
// request_id still gets its voucher; on again, issuing works.
func TestVoucherIssuePaused(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 1000)
	v := f.issue(t, "u", 1)
	f.sw[ledger.RedeemIssueSwitch] = true
	res, err := f.vs.Issue(context.Background(), ledger.IssueRequest{UserID: "u", RequestID: reqID(1), RewardID: reward, DeviceID: "d1"})
	if err != nil || !res.Duplicate || res.Voucher.ID != v.ID {
		t.Errorf("replay while off = %+v, %v", res, err)
	}
	_, err = f.vs.Issue(context.Background(), ledger.IssueRequest{UserID: "u", RequestID: reqID(2), RewardID: reward})
	if e, ok := apperr.As(err); !ok || e.Code != ledger.CodeIssuePaused || e.Kind != apperr.Conflict {
		t.Fatalf("issue while off = %v, want 409 %s", err, ledger.CodeIssuePaused)
	}
	if w := f.m.wallets["u"]; w.Balance != 500 || len(f.m.vs.vouchers) != 1 {
		t.Errorf("paused issue moved points: balance %d, vouchers %d", w.Balance, len(f.m.vs.vouchers))
	}
	f.sw[failing] = true
	if _, err := f.vs.Issue(context.Background(), ledger.IssueRequest{UserID: "u", RequestID: reqID(2), RewardID: reward}); !errors.Is(err, errFail) {
		t.Errorf("switch read failure = %v", err)
	}
	delete(f.sw, failing)
	delete(f.sw, ledger.RedeemIssueSwitch)
	f.issue(t, "u", 2)
}

func TestVoucherIssueRefusals(t *testing.T) {
	past := occurred.Add(-time.Hour)
	cases := []struct {
		code  string
		setup func(t *testing.T, f *voucherFixture)
		req   string
	}{
		{ledger.CodeRewardNotFound, nil, "nope"},
		{ledger.CodeRewardUnavailable, func(t *testing.T, f *voucherFixture) {
			f.event(t, ledger.EventRewardUpserted, rewardData(2, fmt.Sprintf(`,"hidden_from":%q`, past.Format(time.RFC3339))))
		}, ""},
		{ledger.CodeUserBanned, func(t *testing.T, f *voucherFixture) {
			f.event(t, ledger.EventUserBanned, `{"user_id":"u","version":1}`)
		}, ""},
		{ledger.CodeNotEligible, func(t *testing.T, f *voucherFixture) {
			f.event(t, ledger.EventUserEarningChanged, `{"user_id":"u","can_earn":false,"reason":"vendor_member","version":1}`)
		}, ""},
		{ledger.CodeOwnVenue, func(t *testing.T, f *voucherFixture) {
			f.event(t, ledger.EventVendorStaffChanged, fmt.Sprintf(`{"vendor_id":%q,"user_id":"u","active":true,"version":1}`, vendor))
		}, ""},
		{ledger.CodeOutOfStock, func(t *testing.T, f *voucherFixture) {
			f.event(t, ledger.EventRewardUpserted, rewardData(2, `,"stock_limit":0`))
		}, ""},
		{ledger.CodeVendorLimit, func(t *testing.T, f *voucherFixture) {
			f.give(t, "u", 1000)
			f.issue(t, "u", 10)
			f.issue(t, "u", 11)
		}, ""},
		{ledger.CodeInsufficientPoints, func(t *testing.T, f *voucherFixture) {
			f.m.wallets["u"] = ledger.Wallet{UserID: "u", Balance: 0}
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			f := newVoucherFixture(t)
			if c.code != ledger.CodeInsufficientPoints {
				f.give(t, "u", 500)
			}
			if c.setup != nil {
				c.setup(t, f)
			}
			r := reward
			if c.req != "" {
				r = c.req
			}
			before := f.m.wallets["u"].Balance
			if _, err := f.vs.Issue(context.Background(), ledger.IssueRequest{UserID: "u", RequestID: reqID(1), RewardID: r}); codeOf(err) != c.code {
				t.Fatalf("err = %v, want %s", err, c.code)
			}
			if f.m.wallets["u"].Balance != before {
				t.Error("points moved")
			}
		})
	}
}

func TestVoucherCancel(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 1500)
	a, b, c := f.issue(t, "u", 1), f.issue(t, "u", 2), ledger.Voucher{}
	ctx := context.Background()
	if _, err := f.vs.Cancel(ctx, "other", a.ID); codeOf(err) != ledger.CodeVoucherNotFound {
		t.Errorf("other user = %v", err)
	}
	if _, err := f.vs.Cancel(ctx, "u", 999); codeOf(err) != ledger.CodeVoucherNotFound {
		t.Errorf("unknown = %v", err)
	}
	f.now = occurred.Add(time.Hour)
	got, err := f.vs.Cancel(ctx, "u", a.ID)
	if err != nil || got.Status != ledger.VoucherCancelled || got.RefundEntryID == nil {
		t.Fatalf("cancel = %+v, %v", got, err)
	}
	refund := f.m.entries[*got.RefundEntryID-1]
	if refund.Amount != 500 || refund.SpendableAfter == nil || !refund.SpendableAfter.Equal(f.now.Add(24*time.Hour)) || refund.ReversesEntryID != a.SpendEntryID {
		t.Errorf("refund = %+v", refund)
	}
	if again, err := f.vs.Cancel(ctx, "u", a.ID); err != nil || again.ID != a.ID {
		t.Errorf("again = %+v, %v", again, err)
	}
	if _, err := f.redeem(b.Code, 1, 20000); err != nil {
		t.Fatal(err)
	}
	if _, err := f.vs.Cancel(ctx, "u", b.ID); codeOf(err) != ledger.CodeVoucherClosed {
		t.Errorf("redeemed = %v", err)
	}
	f.now = occurred
	c = f.issue(t, "u", 3)
	f.now = occurred.Add(25 * time.Hour)
	if _, err := f.vs.Cancel(ctx, "u", c.ID); codeOf(err) != ledger.CodeCancelWindowExpired {
		t.Errorf("late = %v", err)
	}
}

func TestVoucherRefundRecoversWriteOff(t *testing.T) {
	for _, open := range []int{200, 900} {
		t.Run(fmt.Sprint(open), func(t *testing.T) {
			f := newVoucherFixture(t)
			f.give(t, "u", 500)
			v := f.issue(t, "u", 1)
			f.m.writeOffs = append(f.m.writeOffs, ledger.WriteOff{UserID: "u", Source: "x", Amount: open})
			got, err := f.vs.Cancel(context.Background(), "u", v.ID)
			if err != nil {
				t.Fatal(err)
			}
			if rec := f.m.vs.recoveries[ledger.VoucherRuleKey(v.ID, ledger.TypeRefund, "u")]; rec != min(open, 500) {
				t.Errorf("recovered %d", rec)
			}
			if (open >= 500) != (got.RefundEntryID == nil) {
				t.Errorf("refund entry = %v", got.RefundEntryID)
			}
		})
	}
}

func TestVoucherRedeem(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 1000)
	v := f.issue(t, "u", 1)
	ctx := context.Background()

	for _, r := range []ledger.RedeemRequest{
		{ScanID: "x", VendorID: vendor, StaffUserID: staff, Code: v.Code, BillAmountLAK: 1},
		{ScanID: reqID(9), StaffUserID: staff, Code: v.Code, BillAmountLAK: 1},
		{ScanID: reqID(9), VendorID: vendor, Code: v.Code, BillAmountLAK: 1},
		{ScanID: reqID(9), VendorID: vendor, StaffUserID: staff, Code: v.Code},
		{ScanID: reqID(9), VendorID: vendor, StaffUserID: staff, Code: v.Code, BillAmountLAK: 1, DeviceID: strings.Repeat("d", 200)},
		{ScanID: reqID(9), VendorID: vendor, StaffUserID: staff, Code: " - ", BillAmountLAK: 1},
	} {
		if _, err := f.vs.Redeem(ctx, r); codeOf(err) != "VALIDATION_ERROR" {
			t.Errorf("%+v: %v", r, err)
		}
	}

	f.sw[ledger.RedeemVendorSwitch(vendor)] = true
	if res, _ := f.redeem(v.Code, 1, 20000); res.Scan.Result != ledger.ScanRedeemOff {
		t.Errorf("off = %+v", res)
	}
	delete(f.sw, ledger.RedeemVendorSwitch(vendor))
	if res, _ := f.vs.Redeem(ctx, ledger.RedeemRequest{ScanID: reqID(2), VendorID: vendor, StaffUserID: "u", Code: v.Code, BillAmountLAK: 20000}); res.Scan.Result != ledger.ScanNotStaff {
		t.Errorf("not staff = %+v", res)
	}
	if res, _ := f.redeem(v.Code, 3, 100); res.Scan.Result != ledger.ScanBillTooLow || res.Voucher != nil || res.Scan.VoucherID != nil {
		t.Errorf("too low = %+v", res)
	}
	if res, err := f.redeem(v.Code, 3, 100); err != nil || !res.Duplicate || res.Voucher != nil || res.Scan.VoucherID != nil {
		t.Errorf("too low replay = %+v, %v", res, err)
	}
	at := occurred.Add(time.Minute)
	res, err := f.vs.Redeem(ctx, ledger.RedeemRequest{ScanID: reqID(4), VendorID: vendor, StaffUserID: staff,
		Code: strings.ToLower(v.Code), BillAmountLAK: 20000, ScannedAt: &at})
	if err != nil || res.Scan.Result != ledger.ScanRedeemed || res.Voucher.Status != ledger.VoucherRedeemed ||
		res.Scan.VoucherID == nil || *res.Scan.VoucherID != res.Voucher.ID {
		t.Fatalf("redeem = %+v, %v", res, err)
	}
	again, err := f.vs.Redeem(ctx, ledger.RedeemRequest{ScanID: reqID(4), VendorID: vendor, StaffUserID: staff,
		Code: v.Code, BillAmountLAK: 20000, ScannedAt: &at})
	if err != nil || !again.Duplicate || again.Voucher == nil {
		t.Errorf("replay = %+v, %v", again, err)
	}
	if _, err := f.redeem(v.Code, 4, 30000); codeOf(err) != ledger.CodeScanReused {
		t.Errorf("reused = %v", err)
	}
	if res, _ := f.redeem("ZZZZZZZZZZ", 5, 20000); res.Scan.Result != ledger.ScanUnknownCode || res.Voucher != nil {
		t.Errorf("unknown = %+v", res)
	}
	// A concurrent retry stored the scan first: the stored answer is returned.
	f.m.vs.lostRace = true
	if res, err := f.redeem(v.Code, 6, 20000); err != nil || !res.Duplicate {
		t.Errorf("lost race = %+v, %v", res, err)
	}
	// A stored scan without a voucher replays without one.
	if res, err := f.redeem("ZZZZZZZZZZ", 5, 20000); err != nil || !res.Duplicate || res.Voucher != nil {
		t.Errorf("unknown replay = %+v, %v", res, err)
	}
	f.sw[failing] = true
	if _, err := f.redeem(v.Code, 7, 20000); !errors.Is(err, errFail) {
		t.Errorf("switch read failure = %v", err)
	}
}

func TestUserVouchers(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 1000)
	a, b := f.issue(t, "u", 1), f.issue(t, "u", 2)
	if _, err := f.vs.UserVouchers(context.Background(), "u", -1, 0); codeOf(err) != "VALIDATION_ERROR" {
		t.Errorf("before -1 = %v", err)
	}
	got, err := f.vs.UserVouchers(context.Background(), "u", 0, 0)
	if err != nil || len(got) != 2 || got[0].ID != b.ID {
		t.Errorf("list = %+v, %v", got, err)
	}
	if got, _ := f.vs.UserVouchers(context.Background(), "u", b.ID, 1); len(got) != 1 || got[0].ID != a.ID {
		t.Errorf("page = %+v", got)
	}
}

func TestExpireVouchers(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 1000)
	f.give(t, "w", 500)
	a, b := f.issue(t, "u", 1), f.issue(t, "u", 2)
	f.now = occurred.Add(time.Hour)
	c := f.issue(t, "w", 3) // a third voucher at the vendor would pass u's [2] limit
	if _, err := f.vs.ExpireVouchers(context.Background(), 0); err == nil {
		t.Error("max 0 accepted")
	}
	f.now = a.ExpiresAt.Add(time.Minute)
	run, err := f.vs.ExpireVouchers(context.Background(), 1)
	if err != nil || run.Expired != 1 || run.VoucherPoints != 500 {
		t.Fatalf("capped run = %+v, %v", run, err)
	}
	run, err = f.vs.ExpireVouchers(context.Background(), 100)
	if err != nil || run.Expired != 1 {
		t.Fatalf("run = %+v, %v", run, err)
	}
	for id, want := range map[int64]string{a.ID: ledger.VoucherExpired, b.ID: ledger.VoucherExpired, c.ID: ledger.VoucherIssued} {
		if got := f.m.vs.vouchers[id].Status; got != want {
			t.Errorf("voucher %d = %s, want %s", id, got, want)
		}
	}
	// A voucher listed as expired that is no longer issued when locked is skipped.
	f.now = c.ExpiresAt.Add(time.Minute)
	f.m.onLock = func() {
		v := f.m.vs.vouchers[c.ID]
		v.Status = ledger.VoucherRedeemed
		f.m.vs.vouchers[c.ID] = v
	}
	if run, err := f.vs.ExpireVouchers(context.Background(), 100); err != nil || run.Skipped != 1 {
		t.Errorf("skip run = %+v, %v", run, err)
	}
}

// TestExpireVouchersSkipsAFailure: a voucher whose expiry fails is reported and stays open; the
// run goes on and expires the later one.
func TestExpireVouchersSkipsAFailure(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 1000)
	a, b := f.issue(t, "u", 1), f.issue(t, "u", 2)
	f.now = a.ExpiresAt.Add(time.Minute)
	locks := 0
	f.m.onLock = func() { // only the first voucher's transaction fails
		locks++
		f.m.failOn = ""
		if locks == 1 {
			f.m.failOn = "LockVoucher"
		}
	}
	run, err := f.vs.ExpireVouchers(context.Background(), 100)
	if err != nil || run.Expired != 1 || len(run.Failed) != 1 || run.Failed[0].VoucherID != a.ID || !errors.Is(run.Failed[0].Err, errFail) {
		t.Fatalf("run = %+v, %v; want a failed, b expired", run, err)
	}
	for id, want := range map[int64]string{a.ID: ledger.VoucherIssued, b.ID: ledger.VoucherExpired} {
		if got := f.m.vs.vouchers[id].Status; got != want {
			t.Errorf("voucher %d = %s, want %s", id, got, want)
		}
	}
	f.m.onLock = nil
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if run, err := f.vs.ExpireVouchers(ctx, 100); !errors.Is(err, context.Canceled) || len(run.Failed) != 0 {
		t.Errorf("stopped run = %+v, %v", run, err)
	}
}

func TestVoucherSnapshotEvents(t *testing.T) {
	f := newVoucherFixture(t)
	if res := f.event(t, ledger.EventRewardUpserted, rewardData(1, "")); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("same reward version = %s", res.Outcome)
	}
	if res := f.event(t, ledger.EventVendorStaffChanged, fmt.Sprintf(`{"vendor_id":%q,"user_id":%q,"active":false,"version":1}`, vendor, staff)); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("same staff version = %s", res.Outcome)
	}
	for typ, data := range map[string]string{
		ledger.EventRewardUpserted + "#json":  `[]`,
		ledger.EventRewardUpserted + "#cost":  strings.Replace(rewardData(3, ""), `"cost_points":500`, `"cost_points":0`, 1),
		ledger.EventVendorStaffChanged + "#1": `[]`,
		ledger.EventVendorStaffChanged + "#2": `{"vendor_id":"bad id","user_id":"u","active":true,"version":1}`,
		ledger.EventVendorStaffChanged + "#3": `{"vendor_id":"v","user_id":"","active":true,"version":1}`,
		ledger.EventVendorStaffChanged + "#4": `{"vendor_id":"v","user_id":"u","version":1}`,
		ledger.EventVendorStaffChanged + "#5": `{"vendor_id":"v","user_id":"u","active":true,"version":0}`,
		ledger.EventVendorClosed + "#json":    `[]`,
		ledger.EventVendorClosed + "#vendor":  `{"vendor_id":""}`,
	} {
		if _, err := f.handle(strings.Split(typ, "#")[0], data); codeOf(err) != "VALIDATION_ERROR" {
			t.Errorf("%s: %v", typ, err)
		}
	}
}

func TestVendorClosedRefundsAtOnce(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 1000)
	used, open := f.issue(t, "u", 1), f.issue(t, "u", 2)
	if res, err := f.redeem(used.Code, 1, 20000); err != nil || res.Scan.Result != ledger.ScanRedeemed {
		t.Fatal(res, err)
	}
	// The open voucher is redeemed between the list and its lock: skipped.
	if res := f.event(t, ledger.EventVendorClosed, fmt.Sprintf(`{"vendor_id":%q}`, vendor)); res.Outcome != ledger.OutcomeVouchersRefunded {
		t.Errorf("outcome = %s", res.Outcome)
	}
	got := f.m.vs.vouchers[open.ID]
	if got.Status != ledger.VoucherCancelled || got.CancelReason != ledger.CancelVendorClosed {
		t.Fatalf("open voucher = %+v", got)
	}
	if e := f.m.entries[*got.RefundEntryID-1]; e.SpendableAfter != nil || e.Amount != 500 {
		t.Errorf("refund = %+v", e)
	}
	if f.m.vs.vouchers[used.ID].Status != ledger.VoucherRedeemed {
		t.Error("redeemed voucher changed")
	}

	f2 := newVoucherFixture(t)
	f2.give(t, "u", 500)
	v := f2.issue(t, "u", 1)
	f2.m.onLock = func() {
		x := f2.m.vs.vouchers[v.ID]
		x.Status = ledger.VoucherRedeemed
		f2.m.vs.vouchers[v.ID] = x
	}
	f2.event(t, ledger.EventVendorClosed, fmt.Sprintf(`{"vendor_id":%q}`, vendor))
	if f2.m.vs.vouchers[v.ID].RefundEntryID != nil {
		t.Error("a voucher redeemed in between was refunded")
	}
}

// plainRepo hides the voucher methods: storage without vouchers refuses the snapshot events.
type plainRepo struct{ *memRepo }

type plainTx struct{ ledger.Tx }

func (p plainRepo) InTx(ctx context.Context, fn func(ledger.Tx) error) error {
	return p.memRepo.InTx(ctx, func(tx ledger.Tx) error { return fn(plainTx{tx}) })
}

func TestVoucherEventsNeedVoucherStorage(t *testing.T) {
	svc := ledger.NewService(plainRepo{newMemRepo()}, offSwitches{}, earn.Default, func() time.Time { return occurred })
	for typ, data := range map[string]string{
		ledger.EventRewardUpserted:     rewardData(1, ""),
		ledger.EventVendorStaffChanged: `{"vendor_id":"v","user_id":"u","active":true,"version":1}`,
		ledger.EventVendorClosed:       `{"vendor_id":"v"}`,
	} {
		raw := fmt.Sprintf(`{"event_id":"p-%s","type":%q,"occurred_at":%q,"data":%s}`, typ, typ, occurred.Format(time.RFC3339), data)
		if _, err := svc.HandleEvent(context.Background(), ledger.Event{EventID: "p-" + typ, Type: typ, OccurredAt: occurred, Data: []byte(data)}, []byte(raw)); err == nil {
			t.Errorf("%s: want error", typ)
		}
	}
}

// TestVoucherRepoFailures: a failure of any storage call fails the whole write and rolls it back.
func TestVoucherRepoFailures(t *testing.T) {
	type flow func(t *testing.T, f *voucherFixture) error
	issueFlow := func(_ *testing.T, f *voucherFixture) error {
		_, err := f.vs.Issue(context.Background(), ledger.IssueRequest{UserID: "u", RequestID: reqID(50), RewardID: reward})
		return err
	}
	var open ledger.Voucher
	cancelFlow := func(_ *testing.T, f *voucherFixture) error {
		_, err := f.vs.Cancel(context.Background(), "u", open.ID)
		return err
	}
	redeemFlow := func(_ *testing.T, f *voucherFixture) error {
		_, err := f.redeem(open.Code, 60, 20000)
		return err
	}
	var used ledger.Voucher
	replayFlow := func(_ *testing.T, f *voucherFixture) error {
		_, err := f.redeem(used.Code, 62, 20000) // scan 62 is stored redeemed by setup below
		return err
	}
	expireFlow := func(_ *testing.T, f *voucherFixture) error {
		f.now = open.ExpiresAt.Add(time.Minute)
		run, err := f.vs.ExpireVouchers(context.Background(), 10)
		for _, x := range run.Failed {
			err = errors.Join(err, x.Err)
		}
		return err
	}
	listFlow := func(_ *testing.T, f *voucherFixture) error {
		_, err := f.vs.UserVouchers(context.Background(), "u", 0, 10)
		return err
	}
	eventFlow := func(typ, data string) flow {
		return func(_ *testing.T, f *voucherFixture) error {
			_, err := f.handle(typ, data)
			return err
		}
	}
	cases := map[string]flow{}
	for _, m := range []string{"LockWallet", "IssueRequest", "LockReward", "VendorStaffActive", "CountLiveVouchers",
		"CountUserVendorVouchers", "Wallet", "NextVoucherID", "InsertEntry", "InsertVoucher", "InsertIssueRequest"} {
		cases["issue/"+m] = issueFlow
	}
	for _, m := range []string{"LockVoucher", "RecoveryBySource", "OpenWriteOff", "InsertRecovery", "CloseVoucher"} {
		cases["cancel/"+m] = cancelFlow
	}
	for _, m := range []string{"VoucherScan", "LockVoucherByCode", "InsertVoucherScan", "RedeemVoucher"} {
		cases["redeem/"+m] = redeemFlow
	}
	cases["replay/LockVoucher"] = replayFlow
	cases["expire/ExpiredOpenVouchers"] = expireFlow
	cases["expire/GetVoucher"] = expireFlow
	cases["list/UserVouchers"] = listFlow
	cases["reward/ApplyRewardSnapshot"] = eventFlow(ledger.EventRewardUpserted, rewardData(9, ""))
	cases["staff/ApplyVendorStaff"] = eventFlow(ledger.EventVendorStaffChanged, `{"vendor_id":"v","user_id":"x","active":true,"version":1}`)
	cases["closed/OpenVouchersOfVendor"] = eventFlow(ledger.EventVendorClosed, fmt.Sprintf(`{"vendor_id":%q}`, vendor))
	cases["closed/GetVoucher"] = eventFlow(ledger.EventVendorClosed, fmt.Sprintf(`{"vendor_id":%q}`, vendor))
	cases["closed/CloseVoucher"] = eventFlow(ledger.EventVendorClosed, fmt.Sprintf(`{"vendor_id":%q}`, vendor))

	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			f := newVoucherFixture(t)
			f.give(t, "u", 1000)
			open = f.issue(t, "u", 1)
			if _, err := f.redeem(open.Code, 61, 100); err != nil { // a stored bill_too_low scan
				t.Fatal(err)
			}
			if name == "replay/LockVoucher" { // only a redeemed scan's replay reads its voucher
				used = f.issue(t, "u", 2)
				if res, err := f.redeem(used.Code, 62, 20000); err != nil || res.Scan.Result != ledger.ScanRedeemed {
					t.Fatalf("redeem = %+v, %v", res, err)
				}
			}
			f.m.writeOffs = append(f.m.writeOffs, ledger.WriteOff{UserID: "u", Source: "x", Amount: 10})
			entries, vouchers := len(f.m.entries), len(f.m.vs.vouchers)
			f.m.failOn = strings.Split(name, "/")[1]
			if err := run(t, f); !errors.Is(err, errFail) {
				t.Fatalf("err = %v, want the injected failure", err)
			}
			if len(f.m.entries) != entries || len(f.m.vs.vouchers) != vouchers || f.m.vs.vouchers[open.ID].Status != ledger.VoucherIssued {
				t.Error("a failed write left rows behind")
			}
		})
	}
}

// TestVoucherIssueLifecycleRefusals: the account lifecycle (intents 0052-0053) refuses a spend
// after the wallet lock like a ban: a pending deletion and an age under the reward's min_age.
func TestVoucherIssueLifecycleRefusals(t *testing.T) {
	cases := map[string]struct {
		event, data string
		code        string
	}{
		"deletion pending": {ledger.EventUserDeletionRequested, `{"user_id":"u","version":1}`, ledger.CodeDeletionPending},
		"under 13 on the Lao day": {ledger.EventUserAgeChanged,
			fmt.Sprintf(`{"user_id":"u","turns_13_on":%q,"turns_18_on":"2031-01-01","version":1}`, occurred.AddDate(0, 0, 1).Format("2006-01-02")),
			ledger.CodeUnderAge},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newVoucherFixture(t)
			f.give(t, "u", 500)
			f.event(t, c.event, c.data)
			if _, err := f.vs.Issue(context.Background(), ledger.IssueRequest{UserID: "u", RequestID: reqID(1), RewardID: reward}); codeOf(err) != c.code {
				t.Fatalf("err = %v, want %s", err, c.code)
			}
		})
	}
	// Turning 13 on the Lao day of the issue is old enough.
	f := newVoucherFixture(t)
	f.give(t, "u", 500)
	f.event(t, ledger.EventUserAgeChanged, fmt.Sprintf(`{"user_id":"u","turns_13_on":%q,"turns_18_on":"2031-01-01","version":1}`, occurred.Format("2006-01-02")))
	f.issue(t, "u", 1)
}

// TestDeletionCancelsOpenVouchers: before a deleted account's forfeit, its open vouchers are
// cancelled (user_deleted) and refunded, so nothing stays redeemable; a user whose points are all
// in vouchers (balance 0) is still processed; the forfeit then takes everything.
func TestDeletionCancelsOpenVouchers(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "a", 1000)
	f.give(t, "b", 500)
	va, vb := f.issue(t, "a", 1), f.issue(t, "b", 2)
	if f.m.wallets["b"].Balance != 0 {
		t.Fatalf("b balance = %d", f.m.wallets["b"].Balance)
	}
	asked := deletionNow.Add(-grace - time.Minute)
	requestDeletion(f.m, "a", asked, 1)
	requestDeletion(f.m, "b", asked, 1)
	// The dry run counts the points in open vouchers: the applied run refunds and forfeits them.
	dry, err := deleter(f.m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 10})
	if err != nil || dry.Due != 2 || dry.DuePoints != 1500 || dry.VouchersCancelled != 0 {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	run, err := deleter(f.m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 10, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if run.Forfeited != 2 || run.VouchersCancelled != 2 || run.ForfeitedPoints != 1500 {
		t.Errorf("run = %+v", run)
	}
	for _, v := range []ledger.Voucher{va, vb} {
		got := f.m.vs.vouchers[v.ID]
		if got.Status != ledger.VoucherCancelled || got.CancelReason != ledger.CancelUserDeleted || got.RefundEntryID == nil {
			t.Errorf("voucher %d = %+v", v.ID, got)
		}
		if res, _ := f.redeem(v.Code, int(v.ID)+100, 20000); res.Scan.Result != ledger.ScanVoucherClosed {
			t.Errorf("scan after deletion = %s", res.Scan.Result)
		}
	}
	for _, u := range []string{"a", "b"} {
		if b := f.m.wallets[u].Balance; b != 0 {
			t.Errorf("%s balance %d", u, b)
		}
	}
	again, err := deleter(f.m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 10, Apply: true})
	if err != nil || again.Forfeited != 0 || again.VouchersCancelled != 0 {
		t.Errorf("second run = %+v, %v", again, err)
	}
}

// TestDeletionVoucherFailures: a storage failure while cancelling rolls back the whole forfeit.
func TestDeletionVoucherFailures(t *testing.T) {
	for _, method := range []string{"OpenVouchersOfUser", "LockVoucher", "CloseVoucher"} {
		t.Run(method, func(t *testing.T) {
			f := newVoucherFixture(t)
			f.give(t, "a", 1000)
			v := f.issue(t, "a", 1)
			requestDeletion(f.m, "a", deletionNow.Add(-grace-time.Minute), 1)
			f.m.failOn = method
			if _, err := deleter(f.m).Run(context.Background(), ledger.DeletionOptions{Grace: grace, MaxUsers: 10, Apply: true}); !errors.Is(err, errFail) {
				t.Fatalf("err = %v", err)
			}
			if f.m.vs.vouchers[v.ID].Status != ledger.VoucherIssued || f.m.wallets["a"].Balance != 500 {
				t.Error("a failed forfeit left changes")
			}
		})
	}
}
