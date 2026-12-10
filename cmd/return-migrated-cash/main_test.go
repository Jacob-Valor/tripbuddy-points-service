package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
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
	ctx := context.Background()
	t.Setenv("DATABASE_URL", "postgres://app@127.0.0.1:1/points?connect_timeout=1")
	t.Setenv("CREATOR_LAUNCH_DAY", "2026-12-17")
	if err := run(ctx, quiet, []string{"-apply"}, time.Now); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("arguments: err = %v, want usage", err)
	}
	t.Setenv("RETURN_APPLY", "yes")
	if err := run(ctx, quiet, nil, time.Now); err == nil {
		t.Errorf("RETURN_APPLY=yes: err = %v", err)
	}
	t.Setenv("RETURN_APPLY", "")
	t.Setenv("CREATOR_LAUNCH_DAY", "")
	if err := run(ctx, quiet, nil, time.Now); err == nil || !strings.Contains(err.Error(), "CREATOR_LAUNCH_DAY") {
		t.Errorf("no CREATOR_LAUNCH_DAY: err = %v", err)
	}
}

// TestReturnMigratedCash runs the job as points_app with the funder shadow on. Launch day
// 2026-12-17 gives the deadline 2027-06-17 00:00 Lao and the first apply on 2027-06-24 00:00 Lao.
// ann (never a creator), bob (view cash besides), carl (a fraud deduction) and ivy (payout-ready
// only after the deadline) are due; dee (payout-ready in time), eve (banned), fay (deletion
// pending), gus (open hold), hal (open payout line) and jon (cash already 0) are not.
func TestReturnMigratedCash(t *testing.T) {
	ownerURL := testpg.ScratchDB(t, "return_migrated_cash_cmd")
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
	exec(`INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, funded_by, reason, source_type, source_id, created_at)
	      VALUES ('ann', 'earn', 'daily', 40, 'seed:a', '2027-01-10', 'tripbuddy', 'seed', 'seed', 'a', '2027-01-10T03:00:00Z')`)
	exec(`INSERT INTO wallets (user_id, balance, last_activity_at) VALUES ('ann', 40, '2027-01-10T03:00:00Z')`)
	exec(`INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
	      SELECT u, 'migration', lak, 'migration:' || u, 'old creator points', 'migration', '2026-12-10T03:00:00Z'
	      FROM (VALUES ('ann', 12345), ('bob', 50000), ('carl', 50000), ('dee', 7000), ('eve', 7000), ('fay', 7000),
	                   ('gus', 7000), ('hal', 50000), ('ivy', 1000), ('jon', 10000)) AS v(u, lak)`)
	exec(`INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at) VALUES
	      ('bob', 'adjustment', 30000, 'adjustment:b1', 'r1', 'missed view pay', 's1', '2027-02-01T03:00:00Z'),
	      ('carl', 'fraud_deduction', -20000, 'fraud_deduction:c1', 'r2', 'fake views found', 's1', '2027-02-01T03:00:00Z'),
	      ('jon', 'adjustment', -10000, 'adjustment:j1', 'r3', 'double import fixed', 's1', '2027-02-01T03:00:00Z')`)
	exec(`INSERT INTO creators (user_id, version, payout_ready, payout_ready_first_at, updated_at) VALUES
	      ('dee', 1, true, '2027-03-01T00:00:00Z', now()), ('ivy', 1, true, '2027-06-20T00:00:00Z', now())`)
	exec(`INSERT INTO user_status (user_id, banned, version, event_id, updated_at) VALUES ('eve', true, 1, 'b1', now())`)
	exec(`INSERT INTO account_deletions (user_id, pending, requested_at, version, event_id, updated_at)
	      VALUES ('fay', true, '2027-06-01T00:00:00Z', 1, 'd1', now())`)
	exec(`INSERT INTO creator_payout_holds (user_id, kind, reason, placed_by, placed_at)
	      VALUES ('gus', 'fraud_review', 'views under review', 's1', '2027-05-01T00:00:00Z')`)
	exec(`WITH b AS (INSERT INTO creator_payout_batches (kind, period_month, status, line_count, total_lak, requested_by, requested_at)
	      VALUES ('monthly', '2027-05-01', 'pending', 1, 50000, 's1', '2027-06-21T03:00:00Z') RETURNING id)
	      INSERT INTO creator_payout_lines (batch_id, user_id, gross_lak, withholding_lak, net_lak, bank, account_last4, paid_anyway, deletion, late, status)
	      SELECT id, 'hal', 50000, 0, 50000, 'BCEL', '1234', false, false, false, 'open' FROM b`)
	appURL := testpg.WithUser(ownerURL, "points_app", "points_app")
	t.Setenv("DATABASE_URL", appURL)
	t.Setenv("CREATOR_LAUNCH_DAY", "2026-12-17")
	now := func() time.Time { return time.Date(2027, 6, 24, 3, 0, 0, 0, time.UTC) }

	state := func() string {
		t.Helper()
		var s string
		if err := conn.QueryRowContext(ctx, `SELECT concat_ws(' ',
			(SELECT count(*) FROM migrated_cash_returns),
			(SELECT count(*) FROM creator_earnings WHERE kind = 'to_points'),
			(SELECT string_agg(user_id || '=' || balance, ',' ORDER BY user_id) FROM wallets))`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	const untouched = "0 0 ann=40"

	t.Setenv("RETURN_APPLY", "true")
	if err := run(ctx, quiet, nil, func() time.Time { return time.Date(2027, 6, 23, 16, 59, 0, 0, time.UTC) }); !errors.Is(err, ledger.ErrReturnTooEarly) {
		t.Errorf("apply a minute before 2027-06-24 00:00 Lao: err = %v, want too early", err)
	}
	if got := state(); got != untouched {
		t.Fatalf("too early wrote: %s", got)
	}

	t.Setenv("RETURN_APPLY", "")
	var logs bytes.Buffer
	if err := run(ctx, slog.New(slog.NewJSONHandler(&logs, nil)), nil, now); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if got := state(); got != untouched {
		t.Fatalf("dry run wrote: %s", got)
	}
	const wantDue = "ann 12345 1235,bob 50000 5000,carl 30000 3000,ivy 1000 100"
	if due, summary := readLogs(t, &logs, "due"); due != wantDue || summary != dryRunSummary {
		t.Errorf("dry run:\n due %s\nwant %s\n summary %s\nwant %s", due, wantDue, summary, dryRunSummary)
	}

	t.Setenv("RETURN_APPLY", "true")
	logs.Reset()
	if err := run(ctx, slog.New(slog.NewJSONHandler(&logs, nil)), nil, now); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if due, summary := readLogs(t, &logs, "returned"); due != wantDue || summary != strings.Replace(dryRunSummary, "apply=false", "apply=true", 1) {
		t.Errorf("apply:\n returned %s\nwant %s\n summary %s", due, wantDue, summary)
	}
	const written = "4 4 ann=1275,bob=5000,carl=3000,ivy=100"
	if got := state(); got != written {
		t.Fatalf("apply wrote %s, want %s", got, written)
	}
	var cashLeft bool
	var earnEntries int
	var annActivity time.Time
	var locked string
	if err := conn.QueryRowContext(ctx, `SELECT
		(SELECT string_agg(user_id || '=' || lak, ',' ORDER BY user_id) FROM (SELECT user_id, sum(amount_lak) AS lak FROM creator_earnings
		  WHERE user_id IN ('ann', 'bob', 'carl', 'ivy') GROUP BY user_id) s) = 'ann=0,bob=30000,carl=0,ivy=0',
		(SELECT count(*) FROM v_earn_entries),
		(SELECT last_activity_at FROM wallets WHERE user_id = 'ann'),
		(SELECT coalesce(string_agg(user_id, ',' ORDER BY user_id), '') FROM creators WHERE version = 0)`).Scan(&cashLeft, &earnEntries, &annActivity, &locked); err != nil {
		t.Fatal(err)
	}
	if !cashLeft || earnEntries != 1 || !annActivity.Equal(now()) {
		t.Errorf("cash left as expected %t, v_earn_entries %d (want only the seed), ann's activity %v", cashLeft, earnEntries, annActivity)
	}
	if locked != "ann,bob,carl" { // the creators row each return locked first (EnsureLocked)
		t.Errorf("creators rows inserted for %q, want ann,bob,carl", locked)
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

	logs.Reset()
	if err := run(ctx, slog.New(slog.NewJSONHandler(&logs, nil)), nil, now); err != nil {
		t.Fatalf("re-run: %v", err)
	}
	if got := state(); got != written {
		t.Errorf("re-run wrote: %s", got)
	}
	if due, summary := readLogs(t, &logs, "returned"); due != "" || !strings.Contains(summary, "users=0 ") || !strings.Contains(summary, "skipped_already_returned=4 ") {
		t.Errorf("re-run returned %q, summary %s", due, summary)
	}

	// A migrated_cash entry with no record and no to_points row was written by something else.
	exec(`INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, funded_by, reason, source_type, source_id)
	      VALUES ('kim', 'earn', 'admin', 50, 'migrated_cash:kim:earn:kim:1', '2027-06-24', 'tripbuddy', 'migrated_cash_points', 'migrated_cash', 'kim')`)
	t.Setenv("RETURN_APPLY", "")
	logs.Reset()
	err = run(ctx, slog.New(slog.NewJSONHandler(&logs, nil)), nil, now)
	if !errors.Is(err, ledger.ErrReturnMismatch) || !strings.Contains(logs.String(), `"user_id":"kim","problem":"to_points row or migrated_cash entry without a record"`) {
		t.Errorf("stray migrated_cash entry: err = %v, log %s", err, logs.String())
	}
}

const dryRunSummary = "apply=false launch_day=2026-12-17 deadline=2027-06-16T17:00:00Z apply_from=2027-06-23T17:00:00Z " +
	"users=4 returned_lak=93345 points=9335 rounding_lak=5 mismatches=0 skipped_already_returned=0 skipped_qualified_in_time=1 " +
	"skipped_banned=1 skipped_deleted=1 skipped_held=1 skipped_open_payout_line=1 skipped_nothing_owed=1"

// readLogs returns the per-user lines named msg as "user returned_lak points" and the summary line
// as "key=value" pairs in the order run logs them.
func readLogs(t *testing.T, logs *bytes.Buffer, msg string) (due, summary string) {
	t.Helper()
	var users, pairs []string
	for line := range strings.Lines(logs.String()) {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		switch rec["msg"] {
		case msg:
			users = append(users, fmt.Sprintf("%v %v %v", rec["user_id"], rec["returned_lak"], rec["points"]))
		case "migrated cash return":
			dec := json.NewDecoder(strings.NewReader(line))
			dec.UseNumber()
			if _, err := dec.Token(); err != nil {
				t.Fatal(err)
			}
			for dec.More() {
				k, _ := dec.Token()
				v, _ := dec.Token()
				if k != "time" && k != "level" && k != "msg" {
					pairs = append(pairs, fmt.Sprintf("%v=%v", k, v))
				}
			}
		}
	}
	return strings.Join(users, ","), strings.Join(pairs, " ")
}
