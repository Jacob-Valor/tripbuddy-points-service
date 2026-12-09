package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var quiet = slog.New(slog.DiscardHandler)

func TestUsageErrors(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://app@localhost:1/points")
	if err := run(context.Background(), quiet, []string{"now"}, time.Now); err == nil {
		t.Error("arguments: want usage error")
	}
	t.Setenv("VOUCHER_EXPIRY_MAX", "0")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("VOUCHER_EXPIRY_MAX=0: want error")
	}
	t.Setenv("VOUCHER_EXPIRY_MAX", "")
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("no DATABASE_URL: want error")
	}
}

// TestExpireVouchers runs as points_app (so the grants are tested too): a voucher issued 31 days
// ago expires with a refund locked 24 h, a fresh one stays open, and a second run writes nothing.
func TestExpireVouchers(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "expire_vouchers_cmd")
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
	exec(`INSERT INTO reward_snapshots (reward_id, vendor_id, cost_points, face_value_lak, tripbuddy_share_lak, funded_by,
	      min_bill_lak, min_age, version, updated_at) VALUES ('r1', 'v1', 500, 5000, 5000, 'tripbuddy', 15000, 13, 1, now())`)
	exec(`INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, funded_by, reason, source_type, source_id, created_at)
	      VALUES ('u1', 'admin', 'admin', 1000, 'seed:u1', '2026-10-01', 'tripbuddy', 'seed', 'seed', 'u1', '2026-10-01T03:00:00Z')`)
	exec(`INSERT INTO wallets (user_id, balance, last_activity_at) VALUES ('u1', 1000, '2026-10-01T03:00:00Z')`)
	appURL := testpg.WithUser(ownerURL, "points_app", "points_app")
	t.Setenv("DATABASE_URL", appURL)

	pool, err := pgxpool.New(ctx, appURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, time.UTC)
	issueAt := func(at time.Time, req string) ledger.Voucher {
		t.Helper()
		clock := func() time.Time { return at }
		repo := pgrepo.New(pool)
		vs := ledger.NewVouchers(ledger.NewService(repo, nil, earn.Default, clock), repo, nil, ledger.DefaultVoucherSettings, nil, clock)
		res, err := vs.Issue(ctx, ledger.IssueRequest{UserID: "u1", RequestID: req, RewardID: "r1"})
		if err != nil {
			t.Fatal(err)
		}
		return res.Voucher
	}
	old := issueAt(now.Add(-31*24*time.Hour), "00000000-0000-4000-8000-000000000001")
	fresh := issueAt(now.Add(-time.Hour), "00000000-0000-4000-8000-000000000002")

	for range 2 {
		if err := run(ctx, quiet, nil, func() time.Time { return now }); err != nil {
			t.Fatal(err)
		}
	}
	status := func(id int64) string {
		var s string
		if err := conn.QueryRowContext(ctx, `SELECT status FROM vouchers WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := status(old.ID); s != ledger.VoucherExpired {
		t.Errorf("old voucher = %s", s)
	}
	if s := status(fresh.ID); s != ledger.VoucherIssued {
		t.Errorf("fresh voucher = %s", s)
	}
	var refunds int
	var until time.Time
	if err := conn.QueryRowContext(ctx, `SELECT count(*), max(spendable_after) FROM point_entries WHERE type = 'refund'`).Scan(&refunds, &until); err != nil {
		t.Fatal(err)
	}
	if refunds != 1 || !until.Equal(now.Add(24*time.Hour)) {
		t.Errorf("refunds %d locked until %v, want 1 until %v", refunds, until, now.Add(24*time.Hour))
	}
	if sum, err := ledger.Reconcile(ctx, pgrepo.New(pool)); err != nil || len(sum.Mismatches) != 0 {
		t.Errorf("reconcile %+v %v", sum, err)
	}
}
