package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var (
	quiet = slog.New(slog.DiscardHandler)
	rates = config.CreatorRates{ReelRatePer1000: "5000", ReelFloorPer1000: "3000", PhotoRate: "1.25", PhotoFloor: "0.75", MonthlyCap: 2_000_000}
	// 02:00 on 15 Jan 2027 in Vientiane: December 2026 may close.
	closeTime = time.Date(2027, 1, 14, 19, 0, 0, 0, time.UTC)
)

// closeDB is a migrated scratch database with one counted December day of 1,000 views at 5 LAK
// (5,000 LAK, post_day row included) for "noy". It returns the points_app URL and an owner pool.
func closeDB(t *testing.T) (string, *pgxpool.Pool) {
	t.Helper()
	dsn := testpg.ScratchDB(t, "cmd_creatorclose")
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	ctx := context.Background()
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
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	if _, err := owner.Exec(ctx, `
		INSERT INTO creators (user_id, version, updated_at) VALUES ('noy', 1, now());
		INSERT INTO creator_posts (post_id, user_id, metric, posted_at, eligible, eligibility_basis, eligibility_version, event_id, created_at)
		VALUES ('p1', 'noy', 'reel_views_40s', '2026-12-01T03:00:00Z', true, 'target', 1, 'e1', now());
		INSERT INTO creator_view_counts (post_id, earn_day, revision, quantity, event_id, created_at) VALUES ('p1', '2026-12-02', 1, 1000, 'e1', now());
		INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, post_id, earn_day, metric, quantity, rate_lak, created_by, created_at)
		VALUES ('noy', 'post_day', 5000, 'post_day:p1:2026-12-02', 'p1', '2026-12-02', 'reel_views_40s', 1000, 5, 'creator.views_qualified', now());
		INSERT INTO creator_post_days (post_id, earn_day, user_id, outcome, rate_lak, entry_id, event_id, created_at)
		VALUES ('p1', '2026-12-02', 'noy', 'counted', 5, (SELECT id FROM creator_earnings), 'e1', now());`); err != nil {
		t.Fatal(err)
	}
	return testpg.WithUser(dsn, "points_app", "points_app"), owner
}

func count(t *testing.T, owner *pgxpool.Pool, q string) int64 {
	t.Helper()
	var n int64
	if err := owner.QueryRow(context.Background(), q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestCreatorCloseRunsOnceAsPointsApp: the default month is the previous Lao month; the close
// writes the line, the month_close row (0: no cut) and the run row; a re-run exits 0 and writes
// nothing.
func TestCreatorCloseRunsOnceAsPointsApp(t *testing.T) {
	url, owner := closeDB(t)
	cfg := config.CreatorClose{DatabaseURL: url, BudgetLAK: 1_000_000, CreatorRates: rates}
	if err := run(context.Background(), cfg, quiet, closeTime); err != nil {
		t.Fatal(err)
	}
	if n := count(t, owner, `SELECT count(*) FROM creator_month_closes WHERE period_month = '2026-12-01' AND final_lak = 5000`); n != 1 {
		t.Errorf("run rows %d", n)
	}
	if n := count(t, owner, `SELECT sum(amount_lak)::bigint FROM creator_earnings WHERE user_id = 'noy'`); n != 5000 {
		t.Errorf("owed %d", n)
	}
	if n := count(t, owner, `SELECT count(*) FROM creator_earnings WHERE kind = 'month_close' AND amount_lak = 0 AND idempotency_key = 'month_close:noy:2026-12'`); n != 1 {
		t.Errorf("month_close rows %d", n)
	}
	rows := count(t, owner, `SELECT count(*) FROM creator_earnings`)
	if err := run(context.Background(), cfg, quiet, closeTime.Add(48*time.Hour)); err != nil {
		t.Fatalf("re-run: %v", err)
	}
	if again := count(t, owner, `SELECT count(*) FROM creator_earnings`); again != rows {
		t.Errorf("re-run wrote %d rows", again-rows)
	}
}

// TestCreatorCloseRefuses: too early, an invalid rate and an unreachable database are each an error
// (exit 1) and write nothing.
func TestCreatorCloseRefuses(t *testing.T) {
	url, owner := closeDB(t)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cfg := config.CreatorClose{DatabaseURL: url, BudgetLAK: 1_000_000, CreatorRates: rates, Month: dec}
	if err := run(context.Background(), cfg, quiet, closeTime.Add(-time.Second)); !errors.Is(err, creatorcash.ErrTooEarly) {
		t.Errorf("too early: %v", err)
	}
	bad := cfg
	bad.CreatorRates.ReelFloorPer1000 = "6000"
	if err := run(context.Background(), bad, quiet, closeTime); err == nil || !strings.Contains(err.Error(), "must not be above") {
		t.Errorf("floor above rate: %v", err)
	}
	down := cfg
	down.DatabaseURL = "postgres://points_app:points_app@127.0.0.1:1/points?sslmode=disable"
	if err := run(context.Background(), down, quiet, closeTime); err == nil {
		t.Error("unreachable database accepted")
	}
	if n := count(t, owner, `SELECT count(*) FROM creator_month_closes`); n != 0 {
		t.Errorf("a refused run wrote %d run rows", n)
	}
}
