package pgrepo_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report/pgrepo"
)

var farmSeq int

// redeemed writes a redeemed wheel-prize voucher straight into the 00014 tables (as the voucher code
// will), received at at.
func redeemed(t *testing.T, user, vendor string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	farmSeq++
	code := fmt.Sprintf("%010d", farmSeq)
	if _, err := owner.Exec(ctx, `
		INSERT INTO reward_snapshots (reward_id, vendor_id, cost_points, face_value_lak, tripbuddy_share_lak, funded_by,
		                              min_bill_lak, min_age, version, updated_at)
		VALUES ('r-' || $1, $1, 500, 5000, 5000, 'tripbuddy', 15000, 13, 1, now()) ON CONFLICT (reward_id) DO NOTHING`, vendor); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := owner.QueryRow(ctx, `
		INSERT INTO vouchers (user_id, reward_id, vendor_id, code, cost_points, face_value_lak, tripbuddy_share_lak, funded_by,
		                      min_bill_lak, issued_at, expires_at, status)
		VALUES ($1, 'r-' || $2, $2, $3, 0, 5000, 5000, 'wheel_budget', 0, $4::timestamptz - interval '1 hour', $4::timestamptz + interval '1 day', 'issued')
		RETURNING id`, user, vendor, code, at).Scan(&id); err != nil {
		t.Fatal(err)
	}
	var scan string
	if err := owner.QueryRow(ctx, `
		INSERT INTO voucher_scans (scan_id, request_sha256, code, voucher_id, vendor_id, staff_user_id, bill_amount_lak, received_at, result)
		VALUES (gen_random_uuid(), sha256('x'::bytea), $1, $2, $3, 'staff-1', 20000, $4, 'redeemed') RETURNING scan_id::text`,
		code, id, vendor, at).Scan(&scan); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `UPDATE vouchers SET status = 'redeemed', closed_at = $2, scan_id = $3, bill_amount_lak = 20000, received_at = $2
		WHERE id = $1`, id, at, scan); err != nil {
		t.Fatal(err)
	}
}

// idEntry writes a ledger entry carrying phone and device ids ("" for none), as post.created does.
func idEntry(t *testing.T, user, phone, device string) {
	t.Helper()
	farmSeq++
	if _, err := owner.Exec(context.Background(), `
		INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id, phone_id, device_id)
		VALUES ($1, 'earn', 'create', 10, $2, current_date, 'test', 'post', $2, NULLIF($3, ''), NULLIF($4, ''))`,
		user, fmt.Sprintf("farm%d", farmSeq), phone, device); err != nil {
		t.Fatal(err)
	}
}

// TestFarmingReportOnPostgres: the weekly farming report (Spec D.8) read as points_admin, the staff
// API's role. Report Monday 23 Nov 2026: the window is 23 Sep 17:00 UTC to 22 Nov 17:00 UTC.
func TestFarmingReportOnPostgres(t *testing.T) {
	scratch(t)
	ctx := context.Background()
	if _, err := owner.Exec(ctx, `ALTER ROLE points_admin PASSWORD 'points_admin'`); err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.New(ctx, testpg.WithUser(owner.Config().ConnString(), "points_admin", "points_admin"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)

	to := time.Date(2026, 11, 22, 17, 0, 0, 0, time.UTC)
	from := to.AddDate(0, 0, -60)
	in := to.AddDate(0, 0, -10)
	// u-farm: 4 at v-cafe, one exactly at from (included). u-half: 2 at v-cafe, 2 at v-bar (both 50%).
	// u-edge: 3 inside, the 4th at to (excluded). u-early: 4 one second before from (excluded).
	// u-spread: 4 at four vendors. u-staff: 4 at v-cafe and on its staff list.
	redeemed(t, "u-farm", "v-cafe", from)
	for range 3 {
		redeemed(t, "u-farm", "v-cafe", in)
	}
	for _, v := range []string{"v-cafe", "v-cafe", "v-bar", "v-bar"} {
		redeemed(t, "u-half", v, in)
	}
	for range 3 {
		redeemed(t, "u-edge", "v-cafe", in)
	}
	redeemed(t, "u-edge", "v-cafe", to)
	for range 4 {
		redeemed(t, "u-early", "v-cafe", from.Add(-time.Second))
	}
	for _, v := range []string{"v-1", "v-2", "v-3", "v-4"} {
		redeemed(t, "u-spread", v, in)
	}
	for range 4 {
		redeemed(t, "u-staff", "v-cafe", in)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO vendor_staff (vendor_id, user_id, active, version, updated_at) VALUES
		('v-cafe', 'u-staff', true, 1, now()), ('v-cafe', 'u-cashier', true, 1, now()), ('v-bar', 'u-old-staff', false, 1, now())`); err != nil {
		t.Fatal(err)
	}
	// u-farm shares a device with u-cashier (v-cafe staff) and a phone with u-sister; u-old-staff
	// shares u-farm's phone but is no longer active staff anywhere. u-half has no ids.
	idEntry(t, "u-farm", "phone-1", "dev-1")
	idEntry(t, "u-farm", "phone-1", "")
	idEntry(t, "u-cashier", "phone-9", "dev-1")
	idEntry(t, "u-sister", "phone-1", "dev-7")
	idEntry(t, "u-old-staff", "phone-1", "dev-8")
	idEntry(t, "u-half", "", "")

	now := time.Date(2026, 11, 24, 3, 0, 0, 0, time.UTC)
	rep, err := report.NewFarming(pgrepo.New(admin), report.FarmingDefault, func() time.Time { return now }).Week(ctx, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.From.Equal(from) || !rep.To.Equal(to) {
		t.Fatalf("window %v–%v", rep.From, rep.To)
	}
	var got []string
	for _, r := range rep.Rows {
		got = append(got, fmt.Sprintf("%s/%s/%d/%d/%d/%v", r.UserID, r.VendorID, r.Redemptions, r.UserRedemptions, r.SharePermille, r.OnStaffList))
	}
	want := []string{"u-farm/v-cafe/4/4/1000/false", "u-staff/v-cafe/4/4/1000/true", "u-half/v-bar/2/4/500/false", "u-half/v-cafe/2/4/500/false"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("rows\n got %v\nwant %v", got, want)
	}
	var links []string
	for _, l := range rep.Rows[0].Linked {
		links = append(links, fmt.Sprintf("%s/phone=%v/device=%v/staff=%v", l.UserID, l.SamePhone, l.SameDevice, l.VendorStaff))
	}
	wantLinks := []string{"u-cashier/phone=false/device=true/staff=true", "u-old-staff/phone=true/device=false/staff=false",
		"u-sister/phone=true/device=false/staff=false"}
	if fmt.Sprint(links) != fmt.Sprint(wantLinks) || rep.Rows[0].LinkedTotal != 3 {
		t.Errorf("u-farm links\n got %v\nwant %v", links, wantLinks)
	}
	if len(rep.Rows[2].Linked) != 0 {
		t.Errorf("u-half links %+v", rep.Rows[2].Linked)
	}
}
