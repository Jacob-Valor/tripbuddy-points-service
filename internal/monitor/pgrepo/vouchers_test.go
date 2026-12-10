package pgrepo_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgrepo"
)

var voucherSeq int

// seedVoucher writes a wheel-prize voucher (no spend entry needed) straight into the 00014 tables, as
// the voucher code will: issued at issued; with redeemed set, an accepted scan received then and the
// voucher closed as redeemed; with cancelled, closed as cancelled by the user.
func seedVoucher(t *testing.T, owner *pgxpool.Pool, user, vendor string, issued time.Time, redeemed *time.Time, cancelled bool) {
	t.Helper()
	ctx := context.Background()
	voucherSeq++
	reward := "r-" + vendor
	if _, err := owner.Exec(ctx, `
		INSERT INTO reward_snapshots (reward_id, vendor_id, cost_points, face_value_lak, tripbuddy_share_lak, funded_by,
		                              min_bill_lak, min_age, version, updated_at)
		VALUES ($1, $2, 500, 5000, 5000, 'tripbuddy', 15000, 13, 1, now())
		ON CONFLICT (reward_id) DO NOTHING`, reward, vendor); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := owner.QueryRow(ctx, `
		INSERT INTO vouchers (user_id, reward_id, vendor_id, code, cost_points, face_value_lak, tripbuddy_share_lak, funded_by,
		                      min_bill_lak, issued_at, expires_at, status)
		VALUES ($1, $2, $3, $4, 0, 5000, 5000, 'wheel_budget', 0, $5, $5::timestamptz + interval '30 days', 'issued')
		RETURNING id`, user, reward, vendor, fmt.Sprintf("%010d", voucherSeq), issued).Scan(&id); err != nil {
		t.Fatal(err)
	}
	switch {
	case redeemed != nil:
		var scan string
		if err := owner.QueryRow(ctx, `
			INSERT INTO voucher_scans (scan_id, request_sha256, code, voucher_id, vendor_id, staff_user_id, bill_amount_lak, received_at, result)
			VALUES (gen_random_uuid(), sha256('x'::bytea), $2, $1, $3, 'staff-1', 20000, $4, 'redeemed')
			RETURNING scan_id::text`, id, fmt.Sprintf("%010d", voucherSeq), vendor, *redeemed).Scan(&scan); err != nil {
			t.Fatal(err)
		}
		if _, err := owner.Exec(ctx, `UPDATE vouchers SET status = 'redeemed', closed_at = $2, scan_id = $3, bill_amount_lak = 20000, received_at = $2
			WHERE id = $1`, id, *redeemed, scan); err != nil {
			t.Fatal(err)
		}
	case cancelled:
		if _, err := owner.Exec(ctx, `UPDATE vouchers SET status = 'cancelled', cancel_reason = 'user', closed_at = issued_at + interval '1 minute'
			WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
}

// redeemAt seeds one redeemed voucher at vendor, issued a minute before at, for a user of its own (so
// redemptions never add up to a voucher_user_day_high).
func redeemAt(t *testing.T, owner *pgxpool.Pool, vendor string, at time.Time) {
	t.Helper()
	seedVoucher(t, owner, fmt.Sprintf("u-redeem-%d", voucherSeq+1), vendor, at.Add(-time.Minute), &at, false)
}

// TestVoucherMetrics: points_app reads the voucher counts through v_voucher_redemptions and
// v_voucher_issues; window edges are half-open and days are Lao days.
func TestVoucherMetrics(t *testing.T) {
	d := setup(t, "pgrepo_voucher_metrics")
	now := lao(2026, 11, 23, 10, 0) // Monday
	hourAgo := now.Add(-time.Hour)

	// v-spike: 6 redemptions this hour, 1 earlier this week, 1 a month ago (outside both histories).
	for i := range 6 {
		redeemAt(t, d.owner, "v-spike", hourAgo.Add(time.Duration(i)*5*time.Minute))
	}
	redeemAt(t, d.owner, "v-spike", now.AddDate(0, 0, -3))
	redeemAt(t, d.owner, "v-spike", now.AddDate(0, 0, -40))
	// v-edge: one exactly at the window start (counted), one a second before it (history), one a
	// second before the 7-day history starts (not counted).
	redeemAt(t, d.owner, "v-edge", hourAgo)
	redeemAt(t, d.owner, "v-edge", hourAgo.Add(-time.Second))
	redeemAt(t, d.owner, "v-edge", hourAgo.AddDate(0, 0, -7).Add(-time.Second))
	// v-quiet: nothing this hour; a redemption at 00:30 Lao today and one at 23:30 Lao yesterday.
	redeemAt(t, d.owner, "v-quiet", lao(2026, 11, 23, 0, 30))
	redeemAt(t, d.owner, "v-quiet", lao(2026, 11, 22, 23, 30))
	// A cancelled voucher at v-spike this hour never counts as a redemption.
	seedVoucher(t, d.owner, "u-cancel", "v-spike", now.Add(-30*time.Minute), nil, true)

	// u-many: 6 vouchers today (one cancelled: issued is issued). u-split: 3 at 23:30 Lao yesterday
	// and 3 at 00:30 today. u-old: 6 nine Lao days ago, before VoucherSince. u-five: 5 today.
	for i := range 6 {
		seedVoucher(t, d.owner, "u-many", "v-a", lao(2026, 11, 23, 8, i), nil, i == 0)
		seedVoucher(t, d.owner, "u-old", "v-a", lao(2026, 11, 14, 12, i), nil, false)
	}
	for i := range 3 {
		seedVoucher(t, d.owner, "u-split", "v-a", lao(2026, 11, 22, 23, 30+i), nil, false)
		seedVoucher(t, d.owner, "u-split", "v-a", lao(2026, 11, 23, 0, 30+i), nil, false)
	}
	for i := range 5 {
		seedVoucher(t, d.owner, "u-five", "v-a", lao(2026, 11, 23, 9, i), nil, false)
	}

	m, err := pgrepo.New(d.app).Metrics(context.Background(), monitor.Default, now)
	if err != nil {
		t.Fatal(err)
	}
	v := m.VoucherMetrics
	check := func(name string, got, want map[string]int64) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	check("spike window", v.VendorSpikeCount, map[string]int64{"v-spike": 6, "v-edge": 1})
	check("spike history", v.VendorSpikeHistory, map[string]int64{"v-spike": 1, "v-edge": 1})
	// Today (Lao): v-spike 6, v-edge 2 (09:00 and 08:59:59 Lao), v-quiet 1 (00:30); then the 30 Lao
	// days before today.
	check("today", v.VendorToday, map[string]int64{"v-spike": 6, "v-edge": 2, "v-quiet": 1})
	check("day history", v.VendorDayHistory, map[string]int64{"v-spike": 1, "v-edge": 1, "v-quiet": 1})
	if want := []monitor.VoucherUserDay{{UserID: "u-many", Day: date(2026, 11, 23), Issued: 6}}; fmt.Sprint(v.UserDays) != fmt.Sprint(want) {
		t.Errorf("user days = %+v, want %+v", v.UserDays, want)
	}

	var got []string
	for _, b := range monitor.Default.Evaluate(now, m).Breaches {
		got = append(got, b.Fingerprint)
	}
	want := []string{"vendor_spike:v-spike", "vendor_day_high:v-spike:2026-11-23", "voucher_user_day_high:u-many:2026-11-23"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("breaches = %v, want %v", got, want)
	}
}
