package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var quiet = slog.New(slog.DiscardHandler)

func TestUsageErrors(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://app@localhost:1/points")
	if err := run(context.Background(), quiet, []string{"now"}); err == nil {
		t.Error("arguments: want usage error")
	}
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background(), quiet, nil); err == nil {
		t.Error("no DATABASE_URL: want error")
	}
	t.Setenv("DATABASE_URL", "postgres://app@127.0.0.1:1/points?connect_timeout=1")
	if err := run(context.Background(), quiet, nil); err == nil || errors.Is(err, errMismatch) {
		t.Errorf("unreachable database: err = %v", err)
	}
}

// TestReconcile runs as points_app (reads only the v_wallet_ledger_mismatch view): clean → nil,
// a corrupted wallet → errMismatch (exit 1).
func TestReconcile(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "reconcile_cmd")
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

	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("empty database: %v", err)
	}
	exec(`INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id, created_at)
	      VALUES ('u1', 'earn', 'create', 10, 'r1', '2026-11-23', 'Post', 'post', 'p1', '2026-11-23T03:00:00Z')`)
	exec(`INSERT INTO wallets (user_id, balance, last_activity_at) VALUES ('u1', 10, '2026-11-23T03:00:00Z')`)
	if err := run(ctx, quiet, nil); err != nil {
		t.Fatalf("consistent: %v", err)
	}
	exec(`UPDATE wallets SET balance = 15 WHERE user_id = 'u1'`)
	if err := run(ctx, quiet, nil); !errors.Is(err, errMismatch) {
		t.Fatalf("corrupted: err = %v, want errMismatch", err)
	}
}
