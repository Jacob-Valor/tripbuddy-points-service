package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

// closeDB is a migrated scratch database with a small November ledger: noy earns TripBuddy 100 and
// S_cola 20 and spends 10 (sponsor first); bee earns 50 and loses it to a take-back; noy's earn of
// 30 lands on 1 Dec (Lao). It returns the points_report URL and an owner pool.
func closeDB(t *testing.T) (string, *pgxpool.Pool) {
	t.Helper()
	dsn := testpg.ScratchDB(t, "cmd_close")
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
	if _, err := owner.Exec(ctx, `
		INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, funded_by, reason, source_type, source_id, created_at) VALUES
		('noy', 'earn', 'create', 100, 'k1', '2026-11-03', 'tripbuddy', 'r', 'post', 'p1', '2026-11-03T05:00:00Z'),
		('noy', 'earn', 'create', 20, 'k2', '2026-11-04', 'sponsor:s_cola', 'r', 'post', 'p2', '2026-11-04T05:00:00Z'),
		('noy', 'spend', NULL, -10, 'k3', '2026-11-10', 'tripbuddy', 'r', 'voucher', 'v1', '2026-11-10T05:00:00Z'),
		('bee', 'earn', 'daily', 50, 'k4', '2026-11-05', 'tripbuddy', 'r', 'checkin', 'c1', '2026-11-05T05:00:00Z'),
		('bee', 'take_back', NULL, -50, 'k5', '2026-11-06', 'tripbuddy', 'r', 'fraud', 'f1', '2026-11-06T05:00:00Z'),
		('noy', 'earn', 'daily', 30, 'k6', '2026-12-01', 'tripbuddy', 'r', 'checkin', 'c2', '2026-11-30T17:00:00Z');
		INSERT INTO wallets (user_id, balance) VALUES ('noy', 140), ('bee', 0);`); err != nil {
		t.Fatal(err)
	}
	return testpg.WithUser(dsn, "points_report", "points_report"), owner
}

var (
	nov  = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec2 = time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)
)

func stored(t *testing.T, owner *pgxpool.Pool) []string {
	t.Helper()
	rows, err := owner.Query(context.Background(), `SELECT to_char(month, 'YYYY-MM') || ' ' || account || '=' || closing || ' ' || sha256 FROM period_closes ORDER BY account COLLATE "C"`)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestCloseTwiceIsIdempotentAndHashStable(t *testing.T) {
	url, owner := closeDB(t)
	ctx := context.Background()
	quiet := slog.New(slog.DiscardHandler)
	if err := run(ctx, config.Close{DatabaseURL: url}, quiet, dec2); err != nil {
		t.Fatal(err)
	}
	first := stored(t, owner)
	want := []string{"entries:earn=170", "entries:spend=-10", "entries:take_back=-50", "users:sponsor:s_cola=10", "users:tripbuddy=100", "wallets:total=110"}
	prev := ledger.GenesisHash
	if len(first) != len(want) {
		t.Fatalf("stored %v", first)
	}
	for i, w := range want {
		acct, closing, _ := strings.Cut(w, "=")
		n, err := strconv.ParseInt(closing, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		prev = ledger.ChainHash(prev, nov, ledger.CloseLine{Account: acct, Closing: n})
		if first[i] != "2026-11 "+w+" "+prev {
			t.Errorf("row %d = %q, want %q", i, first[i], "2026-11 "+w+" "+prev)
		}
	}
	// Later activity, a second run days later and a verify run change nothing.
	if _, err := owner.Exec(ctx, `INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id, created_at)
		VALUES ('bee', 'earn', 'daily', 7, 'k7', '2026-12-03', 'r', 'checkin', 'c3', '2026-12-03T05:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	for _, verify := range []bool{false, true} {
		if err := run(ctx, config.Close{DatabaseURL: url, Month: nov, Verify: verify}, quiet, dec2.Add(72*time.Hour)); err != nil {
			t.Fatalf("again (verify %v): %v", verify, err)
		}
	}
	if again := stored(t, owner); strings.Join(again, "\n") != strings.Join(first, "\n") {
		t.Errorf("rows changed:\n%v\n%v", first, again)
	}
}

func TestVerifyDetectsATamperedClosing(t *testing.T) {
	url, owner := closeDB(t)
	ctx := context.Background()
	quiet := slog.New(slog.DiscardHandler)
	if err := run(ctx, config.Close{DatabaseURL: url}, quiet, dec2); err != nil {
		t.Fatal(err)
	}
	// Append-only: even the owner cannot change a stored close without disabling the trigger.
	if _, err := owner.Exec(ctx, `UPDATE period_closes SET closing = closing + 1 WHERE account = 'users:tripbuddy'`); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("update allowed: %v", err)
	}
	if _, err := owner.Exec(ctx, `ALTER TABLE period_closes DISABLE TRIGGER period_closes_no_update_delete;
		UPDATE period_closes SET closing = closing + 1 WHERE account = 'users:tripbuddy';
		ALTER TABLE period_closes ENABLE TRIGGER period_closes_no_update_delete`); err != nil {
		t.Fatal(err)
	}
	err := run(ctx, config.Close{DatabaseURL: url, Verify: true}, quiet, dec2)
	if !errors.Is(err, ledger.ErrCloseMismatch) || !strings.Contains(err.Error(), "users:tripbuddy: stored 101, ledger 100") {
		t.Errorf("verify: %v", err)
	}
	if err := run(ctx, config.Close{DatabaseURL: url}, quiet, dec2); !errors.Is(err, ledger.ErrCloseMismatch) {
		t.Errorf("close of the tampered month: %v", err)
	}
}

func TestCloseRefusesAnUnfinishedMonth(t *testing.T) {
	url, owner := closeDB(t)
	// 30 Nov 23:00 in Vientiane: November has not ended.
	err := run(context.Background(), config.Close{DatabaseURL: url, Month: nov}, slog.New(slog.DiscardHandler), time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC))
	if !errors.Is(err, ledger.ErrMonthOpen) {
		t.Errorf("err = %v", err)
	}
	if rows := stored(t, owner); len(rows) != 0 {
		t.Errorf("stored %v", rows)
	}
}

func TestReportRoleCannotRewriteAClose(t *testing.T) {
	url, _ := closeDB(t)
	ctx := context.Background()
	if err := run(ctx, config.Close{DatabaseURL: url}, slog.New(slog.DiscardHandler), dec2); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, q := range []string{`UPDATE period_closes SET closing = 0`, `DELETE FROM period_closes`} {
		if _, err := pool.Exec(ctx, q); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s as points_report: %v", q, err)
		}
	}
}
