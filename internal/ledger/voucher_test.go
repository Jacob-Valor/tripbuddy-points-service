package ledger_test

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

var vNow = time.Date(2026, 12, 20, 5, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

func refused(outcome string) func(*ledger.IssueState) {
	return func(st *ledger.IssueState) { st.UserRefusal = outcome }
}

func TestIssueRefusal(t *testing.T) {
	s := ledger.DefaultVoucherSettings
	base := ledger.Reward{RewardID: "r", VendorID: "v", CostPoints: 500, StockLimit: ptr(10)}
	ok := ledger.IssueState{Spendable: 500, LiveOfReward: 9, VendorRecent: 1}
	cases := []struct {
		name   string
		reward func(*ledger.Reward)
		state  func(*ledger.IssueState)
		want   string
	}{
		{"enough points, under every limit", nil, nil, ""},
		{"no reward", nil, func(st *ledger.IssueState) { st.RewardMissing = true }, ledger.CodeRewardNotFound},
		{"hidden from now", func(r *ledger.Reward) { r.HiddenFrom = ptr(vNow) }, nil, ledger.CodeRewardUnavailable},
		{"hidden from tomorrow is still shown", func(r *ledger.Reward) { r.HiddenFrom = ptr(vNow.Add(time.Hour)) }, nil, ""},
		{"banned", nil, refused(earn.OutcomeUserBanned), ledger.CodeUserBanned},
		{"not eligible", nil, refused(earn.OutcomeNotEligible), ledger.CodeNotEligible},
		{"deletion pending", nil, refused(earn.OutcomeDeletionPending), ledger.CodeDeletionPending},
		{"under age", nil, refused(earn.OutcomeUnderAge), ledger.CodeUnderAge},
		{"age unknown", nil, refused(earn.OutcomeAgeUnknown), ledger.CodeAgeUnknown},
		{"user refusal wins over the reward's limits", nil, func(st *ledger.IssueState) {
			st.UserRefusal, st.VendorStaff, st.Spendable = earn.OutcomeUserBanned, true, 0
		}, ledger.CodeUserBanned},
		{"own venue", nil, func(st *ledger.IssueState) { st.VendorStaff = true }, ledger.CodeOwnVenue},
		{"stock full", nil, func(st *ledger.IssueState) { st.LiveOfReward = 10 }, ledger.CodeOutOfStock},
		{"no stock limit", func(r *ledger.Reward) { r.StockLimit = nil }, func(st *ledger.IssueState) { st.LiveOfReward = 1e6 }, ""},
		{"stock zero", func(r *ledger.Reward) { r.StockLimit = ptr(0) }, func(st *ledger.IssueState) { st.LiveOfReward = 0 }, ledger.CodeOutOfStock},
		{"2nd voucher at the vendor in 30 days", nil, func(st *ledger.IssueState) { st.VendorRecent = 1 }, ""},
		{"3rd voucher at the vendor in 30 days", nil, func(st *ledger.IssueState) { st.VendorRecent = 2 }, ledger.CodeVendorLimit},
		{"one point short", nil, func(st *ledger.IssueState) { st.Spendable = 499 }, ledger.CodeInsufficientPoints},
		{"limit wins over points", nil, func(st *ledger.IssueState) { st.VendorRecent, st.Spendable = 2, 0 }, ledger.CodeVendorLimit},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, st := base, ok
			if c.reward != nil {
				c.reward(&r)
			}
			if c.state != nil {
				c.state(&st)
			}
			if got := s.IssueRefusal(r, st, vNow); got != c.want {
				t.Errorf("refusal = %q, want %q", got, c.want)
			}
		})
	}
}

func TestScanResult(t *testing.T) {
	open := ledger.Voucher{ID: 1, VendorID: "v", Status: ledger.VoucherIssued, MinBillLAK: 15000, ExpiresAt: vNow.Add(time.Hour)}
	ok := ledger.ScanState{Staff: true, Found: true, Voucher: open}
	cases := []struct {
		name   string
		state  func(*ledger.ScanState)
		vendor string
		bill   int64
		at     time.Time
		want   string
	}{
		{"redeemed", nil, "v", 15000, vNow, ledger.ScanRedeemed},
		{"switch off wins", func(s *ledger.ScanState) { s.RedeemOff, s.Staff = true, false }, "v", 15000, vNow, ledger.ScanRedeemOff},
		{"not on the staff list", func(s *ledger.ScanState) { s.Staff = false }, "v", 15000, vNow, ledger.ScanNotStaff},
		{"unknown code", func(s *ledger.ScanState) { s.Found = false }, "v", 15000, vNow, ledger.ScanUnknownCode},
		{"another vendor's voucher", nil, "w", 15000, vNow, ledger.ScanWrongVendor},
		{"second scan", func(s *ledger.ScanState) { s.Voucher.Status = ledger.VoucherRedeemed }, "v", 15000, vNow, ledger.ScanAlreadyRedeemed},
		{"cancelled", func(s *ledger.ScanState) { s.Voucher.Status = ledger.VoucherCancelled }, "v", 15000, vNow, ledger.ScanVoucherClosed},
		{"refused", func(s *ledger.ScanState) { s.Voucher.Status = ledger.VoucherRefused }, "v", 15000, vNow, ledger.ScanVoucherClosed},
		{"at expiry, not yet marked", nil, "v", 15000, vNow.Add(time.Hour), ledger.ScanVoucherClosed},
		{"bill one kip short", nil, "v", 14999, vNow, ledger.ScanBillTooLow},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := ok
			if c.state != nil {
				c.state(&st)
			}
			if got := ledger.ScanResult(st, c.vendor, c.bill, c.at); got != c.want {
				t.Errorf("result = %q, want %q", got, c.want)
			}
		})
	}
}

func TestVoucherCode(t *testing.T) {
	code, err := ledger.NewVoucherCode(bytes.NewReader([]byte{0, 1, 31, 32, 255, 8, 17, 18, 19, 20}))
	if err != nil {
		t.Fatal(err)
	}
	if code != "01Z0Z8HJKM" {
		t.Errorf("code = %q", code)
	}
	for range 200 {
		c, err := ledger.NewVoucherCode(rand.Reader)
		if err != nil || len(c) != ledger.CodeLen || strings.ContainsAny(c, "ILOU") {
			t.Fatalf("code %q, err %v", c, err)
		}
	}
	if _, err := ledger.NewVoucherCode(bytes.NewReader([]byte{1, 2})); err == nil {
		t.Error("short random source accepted")
	}
}

func TestNormalizeCode(t *testing.T) {
	for in, want := range map[string]string{
		"01z0z8hjkm":   "01Z0Z8HJKM",
		"01Z0-Z8HJ-KM": "01Z0Z8HJKM",
		" o1z0 z8hjkm": "01Z0Z8HJKM",
		"ILil":         "1111",
		"":             "",
	} {
		if got := ledger.NormalizeCode(in); got != want {
			t.Errorf("NormalizeCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVoucherRuleKey(t *testing.T) {
	if got := ledger.VoucherRuleKey(42, ledger.TypeSpend, "u_7"); got != "voucher:42:spend:u_7:1" {
		t.Errorf("spend key = %q", got)
	}
	if got := ledger.VoucherRuleKey(42, ledger.TypeRefund, "u_7"); got != "voucher:42:refund:u_7:1" {
		t.Errorf("refund key = %q", got)
	}
}

func TestValidateReward(t *testing.T) {
	good := func() ledger.RewardEvent {
		return ledger.RewardEvent{
			RewardID: "r", VendorID: "v_1", CostPoints: 500, FaceValueLAK: 5000, TripbuddyShareLAK: ptr[int64](5000),
			FundedBy: "tripbuddy", MinBillLAK: ptr[int64](15000), MinAge: 13, Version: 1,
		}
	}
	if err := ledger.ValidateReward(good()); err != nil {
		t.Fatalf("good reward refused: %v", err)
	}
	split := good()
	split.FundedBy, split.TripbuddyShareLAK = "vendor_split", ptr[int64](2500)
	if err := ledger.ValidateReward(split); err != nil {
		t.Errorf("50/50 reward refused: %v", err)
	}
	for name, change := range map[string]func(*ledger.RewardEvent){
		"no reward id":                         func(r *ledger.RewardEvent) { r.RewardID = "" },
		"vendor id slash":                      func(r *ledger.RewardEvent) { r.VendorID = "a/b" },
		"cost 0":                               func(r *ledger.RewardEvent) { r.CostPoints = 0 },
		"face 0":                               func(r *ledger.RewardEvent) { r.FaceValueLAK = 0 },
		"unknown funder":                       func(r *ledger.RewardEvent) { r.FundedBy = "wheel_budget" },
		"no share":                             func(r *ledger.RewardEvent) { r.TripbuddyShareLAK = nil },
		"share over face":                      func(r *ledger.RewardEvent) { r.TripbuddyShareLAK = ptr[int64](5001) },
		"tripbuddy not full":                   func(r *ledger.RewardEvent) { r.TripbuddyShareLAK = ptr[int64](4999) },
		"no min bill":                          func(r *ledger.RewardEvent) { r.MinBillLAK = nil },
		"age 100":                              func(r *ledger.RewardEvent) { r.MinAge = 100 },
		"age 19 (points holds only 13 and 18)": func(r *ledger.RewardEvent) { r.MinAge = 19 },
		"negative stock":                       func(r *ledger.RewardEvent) { r.StockLimit = ptr(-1) },
		"version 0":                            func(r *ledger.RewardEvent) { r.Version = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			r := good()
			change(&r)
			if be, _ := apperr.As(ledger.ValidateReward(r)); be == nil || be.Code != "VALIDATION_ERROR" {
				t.Errorf("accepted: %+v", r)
			}
		})
	}
}
