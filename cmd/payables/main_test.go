package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var quiet = slog.New(slog.DiscardHandler)

func TestUsageErrors(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://app@localhost:1/points")
	if err := run(context.Background(), quiet, []string{"now"}); err == nil {
		t.Error("arguments: want usage error")
	}
	t.Setenv("PAYABLES_BATCH", "0")
	if err := run(context.Background(), quiet, nil); err == nil {
		t.Error("PAYABLES_BATCH=0: want error")
	}
	t.Setenv("PAYABLES_BATCH", "")
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background(), quiet, nil); err == nil {
		t.Error("no DATABASE_URL: want error")
	}
}

// TestPayables runs as points_app: each redeemed voucher gets one owed line, a second run none.
func TestPayables(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "payables_cmd")
	ctx := context.Background()
	conn, err := sql.Open("pgx", ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	m, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRoles(ctx, conn); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`ALTER ROLE points_app PASSWORD 'points_app'`)
	t.Setenv("DATABASE_URL", testpg.WithUser(ownerURL, "points_app", "points_app"))
	t.Setenv("PAYABLES_BATCH", "1")
	exec(`INSERT INTO reward_snapshots (reward_id, vendor_id, cost_points, face_value_lak, tripbuddy_share_lak, funded_by, min_bill_lak, min_age, version, updated_at)
	      VALUES ('r1', 'v1', 1000, 10000, 10000, 'tripbuddy', 0, 13, 1, '2026-11-01T00:00:00Z')`)
	for _, id := range []string{"1", "2"} {
		exec(`INSERT INTO vouchers (id, user_id, reward_id, vendor_id, code, cost_points, face_value_lak, tripbuddy_share_lak, funded_by, min_bill_lak,
		      issued_at, expires_at, status) VALUES (` + id + `, 'u1', 'r1', 'v1', 'W00000000` + id + `', 0, 4000, 4000, 'wheel_budget', 0,
		      '2026-11-20T04:00:00Z', '2026-12-20T04:00:00Z', 'issued')`)
		exec(`INSERT INTO voucher_scans (scan_id, request_sha256, code, voucher_id, vendor_id, staff_user_id, bill_amount_lak, received_at, result)
		      VALUES ('00000000-0000-0000-0000-00000000000` + id + `', decode(repeat('ab', 32), 'hex'), 'W00000000` + id + `', ` + id + `, 'v1', 'staff1', 100000, '2026-11-20T05:00:00Z', 'redeemed')`)
		exec(`UPDATE vouchers SET status = 'redeemed', closed_at = '2026-11-20T05:00:00Z', scan_id = '00000000-0000-0000-0000-00000000000` + id + `',
		      bill_amount_lak = 100000, received_at = '2026-11-20T05:00:00Z' WHERE id = ` + id)
	}
	count := func() (n, sum int) {
		t.Helper()
		if err := conn.QueryRowContext(ctx, `SELECT count(*), COALESCE(sum(amount_lak), 0) FROM vendor_payable_entries WHERE account_id = 'vendor:v1'`).Scan(&n, &sum); err != nil {
			t.Fatal(err)
		}
		return n, sum
	}
	for run_ := range 2 {
		if err := run(ctx, quiet, nil); err != nil {
			t.Fatalf("run %d: %v", run_, err)
		}
		if n, sum := count(); n != 2 || sum != 8000 {
			t.Fatalf("run %d: %d lines, %d LAK", run_, n, sum)
		}
	}
}
