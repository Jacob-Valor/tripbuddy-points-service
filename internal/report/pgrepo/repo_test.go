package pgrepo_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report/pgrepo"
)

var owner, pool *pgxpool.Pool

// Each test gets its own scratch database: the report sums the whole ledger.
func scratch(t *testing.T) {
	t.Helper()
	dsn := testpg.ScratchDB(t, "report")
	ctx := context.Background()
	conn, err := sql.Open("pgx", dsn)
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
	if _, err := conn.ExecContext(ctx, `ALTER ROLE points_report PASSWORD 'points_report'`); err != nil {
		t.Fatal(err)
	}
	if owner, err = pgxpool.New(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	if pool, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_report", "points_report")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close(); owner.Close() })
}

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var seq int

func entry(t *testing.T, user, typ, category string, amount int, at time.Time, spendableAfter *time.Time) {
	t.Helper()
	seq++
	var cat any
	if category != "" {
		cat = category
	}
	_, err := owner.Exec(context.Background(), `
		INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id, created_at, spendable_after)
		VALUES ($1, $2, $3, $4, $5, $6::timestamptz::date, 'test', 'test', $5, $6, $7)`,
		user, typ, cat, amount, fmt.Sprintf("r%d", seq), at, spendableAfter)
	if err != nil {
		t.Fatal(err)
	}
}

func lao(y int, m time.Month, d, h int) time.Time {
	return time.Date(y, m, d, h, 0, 0, 0, time.FixedZone("ICT", 7*3600))
}

func value(t *testing.T, run report.Run, section, line string) string {
	t.Helper()
	rows, _ := csv.NewReader(strings.NewReader(string(run.CSV))).ReadAll()
	for _, r := range rows {
		if r[0] == section && r[1] == line {
			return r[2]
		}
	}
	t.Fatalf("no %s/%s", section, line)
	return ""
}

func TestReportFactsOnPostgres(t *testing.T) {
	scratch(t)
	ctx := context.Background()
	locked := lao(2026, 12, 3, 0)
	entry(t, "u1", "earn", "create", 100, lao(2026, 10, 20, 12), nil)  // opening
	entry(t, "u1", "earn", "create", 10, lao(2026, 11, 1, 0), nil)     // first instant of the Lao month
	entry(t, "u1", "earn", "daily", 5, lao(2026, 11, 30, 23), &locked) // last hour, still locked at month end
	entry(t, "u1", "admin", "admin", -20, lao(2026, 11, 15, 9), nil)   // admin debit
	entry(t, "u2", "admin", "admin", 300, lao(2026, 11, 16, 9), nil)   // admin credit
	entry(t, "u2", "earn", "create", 999, lao(2026, 12, 1, 0), nil)    // next month: excluded
	if _, err := owner.Exec(ctx, `INSERT INTO fraud_write_offs (user_id, source, amount, reason, created_at) VALUES ('u1', 'take_back', 7, 'test', $1)`, lao(2026, 11, 10, 0)); err != nil {
		t.Fatal(err)
	}

	svc := report.NewService(pgrepo.New(pool), report.Default, func() time.Time { return lao(2026, 12, 2, 9) })
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	run, err := svc.Monthly(ctx, nov, "report-job")
	if err != nil {
		t.Fatal(err)
	}
	want := map[[2]string]string{
		{"movement", "opening"}: "100", {"movement", "earned_create"}: "10", {"movement", "earned_daily"}: "5",
		{"movement", "earned_admin"}: "300", {"movement", "admin_debits"}: "-20", {"movement", "closing"}: "395",
		{"movement", "difference"}: "0", {"written_off", "written_off"}: "7", {"closing_split", "locked"}: "5",
		{"funded_by_estimate", "tripbuddy"}: "395", {"trend", "2026-10"}: "100",
	}
	for k, v := range want {
		if got := value(t, run, k[0], k[1]); got != v {
			t.Errorf("%s/%s = %s, want %s", k[0], k[1], got, v)
		}
	}
	if run.Difference != 0 {
		t.Errorf("difference = %d", run.Difference)
	}

	// Stored once: a second call returns the same bytes even after the ledger changes.
	entry(t, "u3", "earn", "create", 50, lao(2026, 11, 20, 0), nil)
	again, err := svc.Monthly(ctx, nov, "someone-else")
	if err != nil || string(again.SHA256) != string(run.SHA256) || again.CreatedBy != "report-job" {
		t.Fatalf("second run = %+v %v", again, err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 1 || !list[0].Month.Equal(nov) || list[0].CSV != nil {
		t.Errorf("list = %+v %v", list, err)
	}
}

func TestReportRoleCannotChangeTheLedger(t *testing.T) {
	scratch(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id) VALUES ('u','earn','create',1,'x',now()::date,'r','t','s')`,
		`UPDATE wallets SET balance = 1`,
		`SELECT 1 FROM adjustment_requests`,
	} {
		_, err := pool.Exec(ctx, q)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "42501" {
			t.Errorf("%s: err = %v, want insufficient_privilege", q, err)
		}
	}
	if _, err := owner.Exec(ctx, `INSERT INTO report_runs VALUES ('2026-11-01', 'x', decode(repeat('00', 32), 'hex'), 1, 0, 0, false, now(), 'a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `UPDATE report_runs SET csv = 'y'`); err == nil {
		t.Error("report run rewritten")
	}
}

// The wallet view and the report each compute locked points in their own SQL (ledger.sql
// WalletWithLocked, report.sql locked_user). They are two queries on purpose (one reads "now", the other
// a month end), so this ties them: on the same ledger, at the same instant, they must agree.
func TestLockedPointsAgreeWithTheWalletView(t *testing.T) {
	scratch(t)
	ctx := context.Background()
	t1 := lao(2026, 12, 1, 0)
	locked, unlocked := lao(2026, 12, 8, 0), lao(2026, 11, 20, 0)

	insert := func(user, typ, category string, amount int, spendableAfter *time.Time, reverses *int64) int64 {
		t.Helper()
		seq++
		var cat any
		if category != "" {
			cat = category
		}
		var id int64
		err := owner.QueryRow(ctx, `
			INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id, created_at, spendable_after, reverses_entry_id)
			VALUES ($1, $2, $3, $4, $5, '2026-11-10', 'test', 'test', $5, $6, $7, $8) RETURNING id`,
			user, typ, cat, amount, fmt.Sprintf("lk%d", seq), lao(2026, 11, 10, 12), spendableAfter, reverses).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	earnID := insert("u1", "earn", "create", 100, &locked, nil)
	insert("u1", "take_back", "", -30, nil, &earnID) // partly taken back: 70 stays locked
	insert("u2", "refund", "", 50, &locked, nil)
	insert("u2", "earn", "create", 20, &unlocked, nil)
	insert("u2", "spend", "", -10, nil, nil)
	insert("u3", "earn", "create", 40, &locked, nil)
	insert("u3", "spend", "", -30, nil, nil) // balance 10 < 40 locked: clamped to the balance
	// post.deleted after a staff debit (intent 0032): u4's take-back −3 + write-off 7, u5's clamped
	// to nothing (write-off 10); a later +20 is spendable: the written-off part is not locked.
	writeOff := func(user string, earnSeq, amount int) {
		t.Helper()
		_, err := owner.Exec(ctx, `INSERT INTO fraud_write_offs (user_id, source, amount, reason, created_at) VALUES ($1, $2, $3, 'PostDeleted', $4)`,
			user, fmt.Sprintf("test:lk%d:take_back:%s:1", earnSeq, user), amount, lao(2026, 11, 10, 13))
		if err != nil {
			t.Fatal(err)
		}
	}
	u4Earn := insert("u4", "earn", "create", 10, &locked, nil)
	u4Seq := seq
	insert("u4", "admin", "admin", -7, nil, nil)
	insert("u4", "take_back", "", -3, nil, &u4Earn)
	writeOff("u4", u4Seq, 7)
	insert("u4", "admin", "admin", 20, nil, nil)
	insert("u5", "earn", "create", 10, &locked, nil)
	writeOff("u5", seq, 10)
	insert("u5", "admin", "admin", -10, nil, nil)
	insert("u5", "admin", "admin", 20, nil, nil)
	for user, balance := range map[string]int{"u1": 70, "u2": 60, "u3": 10, "u4": 20, "u5": 20} {
		if _, err := owner.Exec(ctx, `INSERT INTO wallets (user_id, balance) VALUES ($1, $2)`, user, balance); err != nil {
			t.Fatal(err)
		}
	}

	wallets := ledger.NewService(ledgerpg.New(owner), nil, earn.Default, func() time.Time { return t1 })
	var walletLocked int
	for _, user := range []string{"u1", "u2", "u3", "u4", "u5"} {
		w, err := wallets.Wallet(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		walletLocked += w.Locked
	}
	m, err := pgrepo.New(pool).Movement(ctx, lao(2026, 11, 1, 0), t1)
	if err != nil {
		t.Fatal(err)
	}
	if int64(walletLocked) != m.ClosingLocked || walletLocked != 70+50+10 {
		t.Errorf("wallet view locked %d, report closing_locked %d, want 130 both", walletLocked, m.ClosingLocked)
	}
}

// TestSaveKeepsTheFirstRunOfAMonth: when two report jobs build the same month at once, the
// second Save hits ON CONFLICT DO NOTHING and gets the stored run back, not its own bytes (finance
// signs off one file). Service.Get reads a stored month, and reports a missing one as not found.
func TestSaveKeepsTheFirstRunOfAMonth(t *testing.T) {
	scratch(t)
	ctx := context.Background()
	store := pgrepo.New(pool)
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	at := lao(2026, 12, 2, 9).UTC()
	run := func(by, body string) report.Run {
		sum := sha256.Sum256([]byte(body))
		return report.Run{Month: nov, CSV: []byte(body), SHA256: sum[:], Rows: 1, Closing: 10, CreatedAt: at, CreatedBy: by}
	}

	first, err := store.Save(ctx, run("job-a", "section,line,value,note\nmovement,closing,10,\n"))
	if err != nil || first.CreatedBy != "job-a" {
		t.Fatalf("first save = %+v %v", first, err)
	}
	second, err := store.Save(ctx, run("job-b", "section,line,value,note\nmovement,closing,99,\n"))
	if err != nil || second.CreatedBy != "job-a" || string(second.CSV) != string(first.CSV) || string(second.SHA256) != string(first.SHA256) {
		t.Fatalf("second save = by %q csv %q, %v; want the first run", second.CreatedBy, second.CSV, err)
	}

	svc := report.NewService(store, report.Default, func() time.Time { return at })
	got, ok, err := svc.Get(ctx, nov)
	if err != nil || !ok || got.CreatedBy != "job-a" || !got.CreatedAt.Equal(at) || string(got.CSV) != string(first.CSV) {
		t.Fatalf("get stored = %+v %v %v", got, ok, err)
	}
	if _, ok, err := svc.Get(ctx, nov.AddDate(0, -1, 0)); err != nil || ok {
		t.Fatalf("get missing month = %v %v, want not found", ok, err)
	}
}
