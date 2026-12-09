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
	t.Setenv("EXPIRY_MAX_USERS", "0")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("EXPIRY_MAX_USERS=0: want error")
	}
	t.Setenv("EXPIRY_MAX_USERS", "")
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("no DATABASE_URL: want error")
	}
}

// TestExpire runs as points_app with the funder shadow on: a dry run writes nothing; the applied
// run expires the inactive users' whole balances (one with sponsor and TripBuddy funder accounts,
// one never touched by the shadow), keeps the active user, empties the funder accounts, leaves
// reconcile clean, and a second run writes nothing more.
func TestExpire(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "expire_cmd")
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
	exec(`UPDATE kill_switches SET off = false WHERE key = 'ledger.funder_shadow'`)
	// sponsored: 30 points (10 TripBuddy + 20 sponsor), last active 1 Dec 2025 Lao.
	// plain: 15 points, last active 8 Dec 2025 23:00 Lao (16:00 UTC), no funder accounts yet.
	// active: 40 points, last active 9 Dec 2025 00:30 Lao (17:30 UTC on 8 Dec).
	exec(`INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, funded_by, reason, source_type, source_id, created_at) VALUES
	      ('sponsored', 'earn', 'daily', 10, 'seed:s1', '2025-12-01', 'tripbuddy', 'seed', 'seed', 's1', '2025-12-01T03:00:00Z'),
	      ('sponsored', 'earn', 'play', 20, 'seed:s2', '2025-12-01', 'sponsor:cola', 'seed', 'seed', 's2', '2025-12-01T03:00:00Z'),
	      ('plain', 'earn', 'daily', 15, 'seed:p', '2025-12-08', 'tripbuddy', 'seed', 'seed', 'p', '2025-12-08T16:00:00Z'),
	      ('active', 'earn', 'daily', 40, 'seed:a', '2025-12-09', 'tripbuddy', 'seed', 'seed', 'a', '2025-12-08T17:30:00Z')`)
	exec(`INSERT INTO wallets (user_id, balance, last_activity_at) VALUES
	      ('sponsored', 30, '2025-12-01T03:00:00Z'), ('plain', 15, '2025-12-08T16:00:00Z'), ('active', 40, '2025-12-08T17:30:00Z')`)
	exec(`INSERT INTO funder_accounts (user_id, funder, lao_day, balance) VALUES
	      ('sponsored', 'tripbuddy', '2025-12-01', 10), ('sponsored', 'sponsor:cola', '2025-12-01', 20),
	      ('active', 'tripbuddy', '2025-12-09', 40)`)
	appURL := testpg.WithUser(ownerURL, "points_app", "points_app")
	t.Setenv("DATABASE_URL", appURL)
	now := func() time.Time { return time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC) } // 04:00 Lao, 8 Dec 2026

	count := func(q string) int {
		t.Helper()
		var n int
		if err := conn.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const expiries = `SELECT count(*) FROM point_entries WHERE type = 'expiry'`

	t.Setenv("EXPIRY_APPLY", "")
	if err := run(ctx, quiet, nil, now); err != nil {
		t.Fatal(err)
	}
	if n := count(expiries); n != 0 {
		t.Fatalf("dry run wrote %d expiry entries", n)
	}

	t.Setenv("EXPIRY_APPLY", "true")
	for range 2 {
		if err := run(ctx, quiet, nil, now); err != nil {
			t.Fatal(err)
		}
		if n := count(expiries); n != 2 {
			t.Fatalf("expiry entries = %d, want 2", n)
		}
	}
	for user, want := range map[string]int{"sponsored": -30, "plain": -15} {
		var amount int
		if err := conn.QueryRowContext(ctx, `SELECT amount FROM point_entries WHERE rule_key = $1`, ledger.ExpiryRuleKey(user, 1)).Scan(&amount); err != nil || amount != want {
			t.Errorf("%s expiry amount %d (%v), want %d", user, amount, err, want)
		}
	}
	if n := count(`SELECT COALESCE(sum(balance), 0) FROM wallets WHERE user_id IN ('sponsored', 'plain')`); n != 0 {
		t.Errorf("expired wallets hold %d", n)
	}
	if n := count(`SELECT COALESCE(sum(balance), 0) FROM funder_accounts WHERE user_id IN ('sponsored', 'plain')`); n != 0 {
		t.Errorf("expired funder accounts hold %d", n)
	}
	if n := count(`SELECT balance FROM wallets WHERE user_id = 'active'`); n != 40 {
		t.Errorf("active balance %d, want 40", n)
	}
	if n := count(`SELECT count(*) FROM wallets WHERE user_id = 'sponsored' AND last_activity_at = '2025-12-01T03:00:00Z'`); n != 1 {
		t.Error("expiry moved last_activity_at")
	}

	pool, err := pgxpool.New(ctx, appURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	repo := pgrepo.New(pool)
	if sum, err := ledger.Reconcile(ctx, repo); err != nil || len(sum.Mismatches) != 0 {
		t.Errorf("reconcile %+v %v", sum, err)
	}
	if sum, err := ledger.ReconcileFunders(ctx, repo, time.Time{}); err != nil || len(sum.Mismatches) != 0 || len(sum.Gaps) != 0 {
		t.Errorf("funder reconcile %+v %v", sum, err)
	}
}
