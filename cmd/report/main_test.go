package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

func reportDB(t *testing.T) (string, *pgxpool.Pool) {
	t.Helper()
	dsn := testpg.ScratchDB(t, "cmd_report")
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
	if _, err := conn.ExecContext(ctx, `ALTER ROLE points_report PASSWORD 'points_report'`); err != nil {
		t.Fatal(err)
	}
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	return testpg.WithUser(dsn, "points_report", "points_report"), owner
}

func TestRunStoresPreviousMonthOnce(t *testing.T) {
	url, owner := reportDB(t)
	ctx := context.Background()
	quiet := slog.New(slog.DiscardHandler)
	now := time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)

	if err := run(ctx, config.Report{DatabaseURL: url}, quiet, now); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, config.Report{DatabaseURL: url}, quiet, now); err != nil {
		t.Fatalf("second run: %v", err)
	}
	var months []time.Time
	rows, err := owner.Query(ctx, `SELECT month FROM report_runs`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var m time.Time
		_ = rows.Scan(&m)
		months = append(months, m)
	}
	if len(months) != 1 || !months[0].Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("stored months = %v", months)
	}
}

func TestRunFailsOnMovementDifference(t *testing.T) {
	url, owner := reportDB(t)
	ctx := context.Background()
	// An entry type the movement lines do not know: a type added to the ledger later without
	// updating the report. The scratch database drops the checks that would refuse it today.
	if _, err := owner.Exec(ctx, `ALTER TABLE point_entries DROP CONSTRAINT point_entries_type_check, DROP CONSTRAINT point_entries_amount_sign_by_type`); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO point_entries (user_id, type, amount, rule_key, action_day, reason, source_type, source_id, created_at)
		VALUES ('u', 'bonus', 5, 'k', '2026-11-10', 'r', 't', 's', '2026-11-10T05:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	dec2 := time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)
	err := run(ctx, config.Report{DatabaseURL: url, Month: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}, slog.New(slog.DiscardHandler), dec2)
	if err == nil || !strings.Contains(err.Error(), "does not add up") {
		t.Fatalf("err = %v, want the movement difference", err)
	}
}

// D.9 scans the whole ledger: the API's 10 s statement_timeout would kill the job on a real ledger.
func TestReportPoolAllowsLongQueries(t *testing.T) {
	cfg, err := poolConfig("postgres://points_report@localhost/points")
	if err != nil {
		t.Fatal(err)
	}
	rp := cfg.ConnConfig.RuntimeParams
	limit, err := time.ParseDuration(rp["statement_timeout"])
	if err != nil || limit < 5*time.Minute {
		t.Errorf("statement_timeout = %q, want at least 5m", rp["statement_timeout"])
	}
	if rp["lock_timeout"] == "" {
		t.Errorf("runtime params = %v", rp)
	}
}
