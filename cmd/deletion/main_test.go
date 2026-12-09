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
	t.Setenv("DELETION_MAX_USERS", "0")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("DELETION_MAX_USERS=0: want error")
	}
	t.Setenv("DELETION_MAX_USERS", "")
	t.Setenv("DELETION_GRACE_DAYS", "0")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("DELETION_GRACE_DAYS=0: want error")
	}
	t.Setenv("DELETION_GRACE_DAYS", "")
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background(), quiet, nil, time.Now); err == nil {
		t.Error("no DATABASE_URL: want error")
	}
}

// TestDeletion runs as points_app with the funder shadow on: a dry run writes nothing; the applied
// run empties only the account whose deletion is older than 30 days (locked points included; the
// shadow opens its funder account on this first touch and empties it),
// keeps one inside the grace and one cancelled, empties the funder accounts, leaves reconcile clean,
// and a second run writes nothing more.
func TestDeletion(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "deletion_cmd")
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
	// now: 20 Dec 2026 04:00 Lao. gone asked on 19 Nov (31 days), its last 10 points still locked
	// until 25 Dec; waiting asked on 1 Dec; undone asked and cancelled.
	exec(`INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, funded_by, reason, source_type, source_id, created_at, spendable_after) VALUES
	      ('gone', 'earn', 'daily', 20, 'seed:g1', '2026-11-10', 'tripbuddy', 'seed', 'seed', 'g1', '2026-11-10T03:00:00Z', NULL),
	      ('gone', 'earn', 'create', 10, 'seed:g2', '2026-11-18', 'tripbuddy', 'seed', 'seed', 'g2', '2026-11-18T03:00:00Z', '2026-12-25T03:00:00Z'),
	      ('waiting', 'earn', 'daily', 15, 'seed:w', '2026-11-10', 'tripbuddy', 'seed', 'seed', 'w', '2026-11-10T03:00:00Z', NULL),
	      ('undone', 'earn', 'daily', 40, 'seed:u', '2026-11-10', 'tripbuddy', 'seed', 'seed', 'u', '2026-11-10T03:00:00Z', NULL)`)
	exec(`INSERT INTO wallets (user_id, balance, last_activity_at) VALUES
	      ('gone', 30, '2026-11-18T03:00:00Z'), ('waiting', 15, '2026-11-10T03:00:00Z'), ('undone', 40, '2026-11-10T03:00:00Z')`)
	exec(`INSERT INTO account_deletions (user_id, pending, requested_at, version, event_id, updated_at) VALUES
	      ('gone', true, '2026-11-19T20:00:00Z', 4, 'd1', now()),
	      ('waiting', true, '2026-12-01T03:00:00Z', 2, 'd2', now()),
	      ('undone', false, NULL, 7, 'd3', now())`)
	appURL := testpg.WithUser(ownerURL, "points_app", "points_app")
	t.Setenv("DATABASE_URL", appURL)
	now := func() time.Time { return time.Date(2026, 12, 19, 21, 0, 0, 0, time.UTC) }

	count := func(q string) int {
		t.Helper()
		var n int
		if err := conn.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const forfeits = `SELECT count(*) FROM point_entries WHERE source_type = 'deletion'`

	t.Setenv("DELETION_APPLY", "")
	if err := run(ctx, quiet, nil, now); err != nil {
		t.Fatal(err)
	}
	if n := count(forfeits); n != 0 {
		t.Fatalf("dry run wrote %d entries", n)
	}
	t.Setenv("DELETION_APPLY", "true")
	for range 2 {
		if err := run(ctx, quiet, nil, now); err != nil {
			t.Fatal(err)
		}
		if n := count(forfeits); n != 1 {
			t.Fatalf("forfeit entries = %d, want 1", n)
		}
	}
	var amount int
	var typ string
	if err := conn.QueryRowContext(ctx, `SELECT amount, type FROM point_entries WHERE rule_key = $1`, ledger.DeletionRuleKey("gone", 4, 1)).Scan(&amount, &typ); err != nil ||
		amount != -30 || typ != ledger.TypeExpiry {
		t.Errorf("forfeit %d %s (%v), want -30 expiry", amount, typ, err)
	}
	for user, want := range map[string]int{"gone": 0, "waiting": 15, "undone": 40} {
		if n := count(`SELECT balance FROM wallets WHERE user_id = '` + user + `'`); n != want {
			t.Errorf("%s balance %d, want %d", user, n, want)
		}
	}
	if n := count(`SELECT COALESCE(sum(balance), 0) FROM funder_accounts WHERE user_id = 'gone'`); n != 0 {
		t.Errorf("funder accounts of gone hold %d", n)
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
	if sum, err := ledger.ReconcileFunders(ctx, repo, time.Time{}); err != nil || len(sum.Mismatches) != 0 || len(sum.MoveMismatches) != 0 {
		t.Errorf("funder reconcile %+v %v", sum, err)
	}
}
