package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var (
	quiet = slog.New(slog.DiscardHandler)
	runAt = func() time.Time { return time.Date(2026, 12, 9, 18, 30, 0, 0, time.UTC) }
)

const header = "user_id,old_balance,creator_points,creator_lak\n"

func writeCSV(t *testing.T, body string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "wallets.csv")
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestUsageErrors(t *testing.T) {
	ctx := context.Background()
	good := writeCSV(t, header+"u1,1,0,0\n")
	t.Setenv("DATABASE_URL", "postgres://app@127.0.0.1:1/points?connect_timeout=1")
	for _, args := range [][]string{nil, {"-apply"}, {"-file"}, {"-file", good, "extra"}, {"-nope", "-file", good}} {
		if err := run(ctx, quiet, args, nil, runAt); !errors.Is(err, errUsage) {
			t.Errorf("%v: err = %v, want usage", args, err)
		}
	}
	if err := run(ctx, quiet, []string{"-file", filepath.Join(t.TempDir(), "missing.csv")}, nil, runAt); err == nil {
		t.Error("missing file: want error")
	}
	// A bad file is refused before any database work (the URL is unreachable).
	if err := run(ctx, quiet, []string{"-file", "-"}, strings.NewReader(header+"u1,-5,0,0\n"), runAt); err == nil ||
		!strings.Contains(err.Error(), "line 2:") {
		t.Errorf("bad row: err = %v", err)
	}
	if err := run(ctx, quiet, []string{"-file", good}, nil, runAt); err == nil || errors.Is(err, errMismatch) {
		t.Errorf("unreachable database: err = %v", err)
	}
	t.Setenv("DATABASE_URL", "")
	if err := run(ctx, quiet, []string{"-file", good}, nil, runAt); err == nil {
		t.Error("no DATABASE_URL: want error")
	}
}

// TestImportWallets runs as points_app (db/roles.sql): dry run writes nothing, -apply writes and
// passes the checks, a re-run is a no-op, a changed file is refused and writes nothing.
func TestImportWallets(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "import_wallets_cmd")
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
	if _, err := conn.ExecContext(ctx, `ALTER ROLE points_app PASSWORD 'points_app'`); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", testpg.WithUser(ownerURL, "points_app", "points_app"))
	counts := func() string {
		t.Helper()
		var entries, points, creators, lak, records int
		if err := conn.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM point_entries), (SELECT COALESCE(sum(balance), 0) FROM wallets),
			(SELECT count(*) FROM creator_earnings), (SELECT COALESCE(sum(amount_lak), 0) FROM creator_earnings),
			(SELECT count(*) FROM wallet_migrations)`).Scan(&entries, &points, &creators, &lak, &records); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%d %d %d %d %d", entries, points, creators, lak, records)
	}
	const body = header + "alice,100,30,2500\nbob,20,50,5000\ncarol,0,10,900\n"
	file := writeCSV(t, body)

	if err := run(ctx, quiet, []string{"-file", file}, nil, runAt); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if got := counts(); got != "0 0 0 0 0" {
		t.Fatalf("dry run wrote: %s", got)
	}
	const written = "1 700 2 4500 3" // alice's entry; alice 2500 + bob 2000 LAK; three records
	if err := run(ctx, quiet, []string{"-file", file, "-apply"}, nil, runAt); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := counts(); got != written {
		t.Fatalf("apply wrote %s, want %s", got, written)
	}
	if err := run(ctx, quiet, []string{"-apply", "-file", "-"}, strings.NewReader(body), runAt); err != nil {
		t.Fatalf("re-run from stdin: %v", err)
	}
	if got := counts(); got != written {
		t.Errorf("re-run wrote: %s", got)
	}
	changed := writeCSV(t, header+"alice,100,30,2500\nbob,21,50,5000\ncarol,0,10,900\ndave,5,0,0\n")
	if err := run(ctx, quiet, []string{"-file", changed, "-apply"}, nil, runAt); !errors.Is(err, errMismatch) {
		t.Errorf("changed file: err = %v, want errMismatch", err)
	}
	if got := counts(); got != written {
		t.Errorf("refused file wrote: %s (dave must not be migrated)", got)
	}
}
