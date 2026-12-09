package pgrepo_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
)

// TestVoucherDeskOnPostgres: the staff reads (intent 0045) find a voucher by id and by typed
// code with its scans in order, and list a user's vouchers, a vendor's rewards and staff.
func TestVoucherDeskOnPostgres(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	h := router(pool)
	u, staff := user(t), user(t)
	s := newShop(t, h, staff, nil)
	sendStaff(t, h, s.vendor, "left-"+staff, false, 1)
	giveSpendable(t, u, 600)
	code, v, _ := issue(t, h, u, newUUID(t), s.reward)
	if code != http.StatusCreated {
		t.Fatalf("issue = %d", code)
	}
	scan(t, h, staff, newUUID(t), s.vendor, v.Code, 100)
	scan(t, h, staff, newUUID(t), s.vendor, v.Code, 20000)

	d := ledger.NewVoucherDesk(pgrepo.New(pool))
	got, err := d.ByID(ctx, v.ID)
	if err != nil || got.Status != ledger.VoucherRedeemed || len(got.Scans) != 2 ||
		got.Scans[0].Result != ledger.ScanBillTooLow || got.Scans[1].Result != ledger.ScanRedeemed ||
		got.Scans[1].StaffUserID != staff || *got.Scans[1].BillAmountLAK != 20000 || *got.Scans[1].VoucherID != v.ID {
		t.Fatalf("by id = %+v, %v", got, err)
	}
	if got, err := d.ByCode(ctx, " "+v.Code[:4]+"-"+v.Code[4:]); err != nil || got.ID != v.ID {
		t.Errorf("by code = %+v, %v", got, err)
	}
	if _, err := d.ByID(ctx, 1<<60); errCode(err) != ledger.CodeVoucherNotFound {
		t.Errorf("unknown id = %v", err)
	}
	if vs, err := d.UserVouchers(ctx, u, 0, 10); err != nil || len(vs) != 1 || vs[0].ID != v.ID {
		t.Errorf("user vouchers = %+v, %v", vs, err)
	}
	rs, err := d.Rewards(ctx, s.vendor, "", 10)
	if err != nil || len(rs) != 1 || rs[0].RewardID != s.reward || rs[0].Version != 1 || rs[0].CostPoints != 500 || rs[0].StockLimit != nil {
		t.Errorf("rewards = %+v, %v", rs, err)
	}
	if rs, err := d.Rewards(ctx, s.vendor, s.reward, 10); err != nil || len(rs) != 0 {
		t.Errorf("rewards after the last = %+v, %v", rs, err)
	}
	stock := 3
	sendReward(t, h, s, 2, &stock, nil)
	if rs, err := d.Rewards(ctx, "", "", 500); err != nil || len(rs) == 0 {
		t.Errorf("all rewards = %d, %v", len(rs), err)
	} else {
		for _, r := range rs {
			if r.RewardID == s.reward && (r.StockLimit == nil || *r.StockLimit != 3 || r.Version != 2) {
				t.Errorf("updated reward = %+v", r)
			}
		}
	}
	ss, err := d.VendorStaff(ctx, s.vendor)
	if err != nil || len(ss) != 2 || ss[0].UserID != staff || !ss[0].Active || ss[1].Active {
		t.Errorf("staff = %+v, %v", ss, err)
	}
}
