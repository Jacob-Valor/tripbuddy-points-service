package ledger_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// The staff side of vouchers (intent 0056) on the in-memory repo: the refusal refund that
// internal/adjust runs in its transaction, and the read-only VoucherDesk.

// VoucherReads on memRepo.
func (m *memRepo) VoucherByID(_ context.Context, id int64) (ledger.Voucher, bool, error) {
	if err := m.fail("VoucherByID"); err != nil {
		return ledger.Voucher{}, false, err
	}
	v, ok := m.vs.vouchers[id]
	return v, ok, nil
}

func (m *memRepo) VoucherByCode(_ context.Context, code string) (ledger.Voucher, bool, error) {
	for _, v := range m.vs.vouchers {
		if v.Code == code {
			return v, true, nil
		}
	}
	return ledger.Voucher{}, false, nil
}

func (m *memRepo) VoucherScans(_ context.Context, voucherID int64) ([]ledger.StaffScan, error) {
	if err := m.fail("VoucherScans"); err != nil {
		return nil, err
	}
	var out []ledger.StaffScan
	for _, s := range m.vs.scans {
		if s.VoucherID != nil && *s.VoucherID == voucherID {
			out = append(out, ledger.StaffScan{ScanID: s.ScanID, Code: s.Code, VoucherID: s.VoucherID, VendorID: s.VendorID,
				StaffUserID: s.StaffUserID, BillAmountLAK: s.BillAmountLAK, ReceivedAt: s.ReceivedAt, Result: s.Result})
		}
	}
	return out, nil
}

func (m *memRepo) RewardSnapshots(_ context.Context, vendorID, after string, limit int) ([]ledger.RewardSnapshot, error) {
	var out []ledger.RewardSnapshot
	for _, r := range m.vs.rewards {
		if (vendorID == "" || r.VendorID == vendorID) && r.RewardID > after {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b ledger.RewardSnapshot) int { return strings.Compare(a.RewardID, b.RewardID) })
	return out[:min(len(out), limit)], nil
}

func (m *memRepo) VendorStaffOf(_ context.Context, vendorID string) ([]ledger.VendorStaff, error) {
	var out []ledger.VendorStaff
	for _, s := range m.vs.staff {
		if s.VendorID == vendorID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *voucherFixture) refuse(id int64) (ledger.Voucher, error) {
	var out ledger.Voucher
	err := f.m.InVoucherTx(context.Background(), func(tx ledger.VoucherTx) error {
		var err error
		out, err = f.svc.RefuseVoucher(context.Background(), tx, id)
		return err
	})
	return out, err
}

func (f *voucherFixture) refusable(id int64) (ledger.Voucher, error) {
	var out ledger.Voucher
	err := f.m.InVoucherTx(context.Background(), func(tx ledger.VoucherTx) error {
		var err error
		out, err = ledger.RefusableVoucher(context.Background(), tx, id)
		return err
	})
	return out, err
}

func TestRefuseVoucherRefundsOnceSpendableAtOnce(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 600)
	v := f.issue(t, "u", 1)
	if got, err := f.refusable(v.ID); err != nil || got.ID != v.ID {
		t.Fatalf("refusable = %+v, %v", got, err)
	}
	f.now = occurred.Add(3 * 24 * time.Hour) // a support ticket days later: no cancel window applies
	got, err := f.refuse(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != ledger.VoucherRefused || got.RefundEntryID == nil || got.CancelReason != "" || !got.ClosedAt.Equal(f.now) {
		t.Fatalf("refused = %+v", got)
	}
	last := f.m.entries[len(f.m.entries)-1]
	if last.Type != ledger.TypeRefund || last.Amount != 500 || last.SpendableAfter != nil || last.Reason != ledger.ReasonVoucherRefused ||
		last.RuleKey != ledger.VoucherRuleKey(v.ID, ledger.TypeRefund, "u") {
		t.Errorf("refund entry = %+v", last)
	}
	if w := f.m.wallets["u"]; w.Balance != 600 {
		t.Errorf("balance = %d", w.Balance)
	}
	entries := len(f.m.entries)
	for _, check := range []func(int64) (ledger.Voucher, error){f.refuse, f.refusable} {
		if _, err := check(v.ID); codeOf(err) != ledger.CodeVoucherClosed {
			t.Errorf("second refusal = %v", err)
		}
	}
	if len(f.m.entries) != entries {
		t.Error("a second refusal wrote an entry")
	}
	for _, check := range []func(int64) (ledger.Voucher, error){f.refuse, f.refusable} {
		if _, err := check(999); codeOf(err) != ledger.CodeVoucherNotFound {
			t.Errorf("unknown voucher = %v", err)
		}
	}
}

func TestRefuseVoucherPaysDownWriteOff(t *testing.T) {
	f := newVoucherFixture(t)
	f.give(t, "u", 500)
	v := f.issue(t, "u", 1)
	f.m.writeOffs = append(f.m.writeOffs, ledger.WriteOff{UserID: "u", Source: "x", Amount: 800})
	got, err := f.refuse(v.ID)
	if err != nil || got.Status != ledger.VoucherRefused || got.RefundEntryID != nil {
		t.Fatalf("refused = %+v, %v", got, err)
	}
	if rec := f.m.vs.recoveries[ledger.VoucherRuleKey(v.ID, ledger.TypeRefund, "u")]; rec != 500 {
		t.Errorf("recovered %d", rec)
	}
}

func TestRefuseVoucherFailures(t *testing.T) {
	for _, m := range []string{"GetVoucher", "LockWallet", "LockVoucher", "CloseVoucher"} {
		t.Run(m, func(t *testing.T) {
			f := newVoucherFixture(t)
			f.give(t, "u", 500)
			v := f.issue(t, "u", 1)
			f.m.failOn = m
			if _, err := f.refuse(v.ID); !errors.Is(err, errFail) {
				t.Fatalf("err = %v", err)
			}
			if m == "GetVoucher" {
				if _, err := f.refusable(v.ID); !errors.Is(err, errFail) {
					t.Errorf("refusable err = %v", err)
				}
			}
			if f.m.vs.vouchers[v.ID].Status != ledger.VoucherIssued {
				t.Error("rolled-back refusal closed the voucher")
			}
		})
	}
}

func TestVoucherDesk(t *testing.T) {
	ctx := context.Background()
	f := newVoucherFixture(t)
	f.give(t, "u", 1000)
	v := f.issue(t, "u", 1)
	if _, err := f.redeem(v.Code, 61, 100); err != nil { // a stored bill_too_low scan
		t.Fatal(err)
	}
	d := ledger.NewVoucherDesk(f.m)
	got, err := d.ByID(ctx, v.ID)
	if err != nil || got.ID != v.ID || len(got.Scans) != 1 || got.Scans[0].Result != ledger.ScanBillTooLow || got.Scans[0].StaffUserID != staff {
		t.Fatalf("by id = %+v, %v", got, err)
	}
	typed := strings.ToLower(v.Code[:5]) + "-" + v.Code[5:]
	if got, err := d.ByCode(ctx, typed); err != nil || got.ID != v.ID {
		t.Errorf("by code = %+v, %v", got, err)
	}
	if _, err := d.ByCode(ctx, "ABC"); codeOf(err) != "VALIDATION_ERROR" {
		t.Errorf("short code = %v", err)
	}
	if _, err := d.ByCode(ctx, "0000000000"); codeOf(err) != ledger.CodeVoucherNotFound {
		t.Errorf("unknown code = %v", err)
	}
	for _, id := range []int64{0, 999} {
		if _, err := d.ByID(ctx, id); codeOf(err) != ledger.CodeVoucherNotFound {
			t.Errorf("id %d = %v", id, err)
		}
	}
	w := f.issue(t, "u", 2) // no scans: an empty list, not null
	if got, err := d.ByID(ctx, w.ID); err != nil || got.Scans == nil || len(got.Scans) != 0 {
		t.Errorf("no scans = %+v, %v", got.Scans, err)
	}
	for _, fail := range []string{"VoucherByID", "VoucherScans"} {
		f.m.failOn = fail
		if _, err := d.ByID(ctx, v.ID); !errors.Is(err, errFail) {
			t.Errorf("%s failure = %v", fail, err)
		}
	}
	f.m.failOn = ""

	if vs, err := d.UserVouchers(ctx, "u", 0, 0); err != nil || len(vs) != 2 || vs[0].ID != w.ID {
		t.Errorf("user vouchers = %+v, %v", vs, err)
	}
	if vs, err := d.UserVouchers(ctx, "u", w.ID, 1); err != nil || len(vs) != 1 || vs[0].ID != v.ID {
		t.Errorf("page 2 = %+v, %v", vs, err)
	}
	for _, c := range []struct {
		user   string
		before int64
	}{{"", 0}, {strings.Repeat("x", ledger.MaxIDLen+1), 0}, {"u", -1}} {
		if _, err := d.UserVouchers(ctx, c.user, c.before, 10); codeOf(err) != "VALIDATION_ERROR" {
			t.Errorf("%+v = %v", c, err)
		}
	}

	f.event(t, ledger.EventRewardUpserted, strings.Replace(rewardData(1, ""), `"reward_id":"r1"`, `"reward_id":"r2"`, 1))
	if rs, err := d.Rewards(ctx, "", "", 0); err != nil || len(rs) != 2 || rs[0].RewardID != reward || rs[0].Version != 1 {
		t.Errorf("rewards = %+v, %v", rs, err)
	}
	if rs, err := d.Rewards(ctx, vendor, reward, 1000); err != nil || len(rs) != 1 || rs[0].RewardID != "r2" {
		t.Errorf("rewards after = %+v, %v", rs, err)
	}
	if _, err := d.Rewards(ctx, "bad vendor", "", 10); codeOf(err) != "VALIDATION_ERROR" {
		t.Errorf("bad vendor = %v", err)
	}
	if _, err := d.Rewards(ctx, "", strings.Repeat("x", ledger.MaxIDLen+1), 10); codeOf(err) != "VALIDATION_ERROR" {
		t.Errorf("long after = %v", err)
	}
	if ss, err := d.VendorStaff(ctx, vendor); err != nil || len(ss) != 1 || ss[0].UserID != staff || !ss[0].Active {
		t.Errorf("staff = %+v, %v", ss, err)
	}
	if _, err := d.VendorStaff(ctx, ""); codeOf(err) != "VALIDATION_ERROR" {
		t.Errorf("empty vendor = %v", err)
	}
	for _, s := range []string{"0", "-3", "x"} {
		if _, err := ledger.ParseVoucherID(s); codeOf(err) != ledger.CodeVoucherNotFound {
			t.Errorf("parse %q = %v", s, err)
		}
	}
	if id, err := ledger.ParseVoucherID("42"); err != nil || id != 42 {
		t.Errorf("parse 42 = %d, %v", id, err)
	}
}

// MaskCode keeps only the last 4 characters; Masked leaves the original detail's scans untouched.
func TestMaskCode(t *testing.T) {
	for in, want := range map[string]string{"ABCDEFGHJK": "******GHJK", "abc-12": "**c-12", "WXYZ": "WXYZ", "": ""} {
		if got := ledger.MaskCode(in); got != want {
			t.Errorf("MaskCode(%q) = %q, want %q", in, got, want)
		}
	}
	d := ledger.VoucherDetail{Voucher: ledger.Voucher{Code: "ABCDEFGHJK"}, Scans: []ledger.StaffScan{{Code: "ABCDEFGHJK"}}}
	m := d.Masked()
	if m.Code != "******GHJK" || m.Scans[0].Code != "******GHJK" || d.Scans[0].Code != "ABCDEFGHJK" || d.Code != "ABCDEFGHJK" {
		t.Errorf("masked = %+v, original = %+v", m, d)
	}
}
