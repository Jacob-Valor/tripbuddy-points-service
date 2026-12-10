package pgrepo_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// admin is points_admin (cmd/admin), app is points_app, owner seeds what other intents write.
var admin, app, owner *pgxpool.Pool

func TestMain(m *testing.M) {
	os.Exit(testpg.Main(m, func(dsn string) error {
		ctx := context.Background()
		conn, err := sql.Open("pgx", dsn)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()
		mig, err := db.NewMigrator(conn)
		if err != nil {
			return err
		}
		if _, err := mig.Up(ctx); err != nil {
			return err
		}
		if err := db.ApplyRoles(ctx, conn); err != nil {
			return err
		}
		for _, role := range []string{"points_admin", "points_app"} {
			if _, err := conn.ExecContext(ctx, fmt.Sprintf(`ALTER ROLE %s PASSWORD '%s'`, role, role)); err != nil {
				return err
			}
		}
		if owner, err = pgxpool.New(ctx, dsn); err != nil {
			return err
		}
		if app, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_app", "points_app")); err != nil {
			return err
		}
		admin, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_admin", "points_admin"))
		return err
	}))
}

var lao = time.FixedZone("Asia/Vientiane", 7*3600)

var settings = payout.Settings{MinimumLAK: 100_000, DeletionMinimumLAK: 20_000, CarryMonths: 6, BuildDay: 21,
	LaunchDay: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), DeletionGrace: 30 * 24 * time.Hour, Loc: lao}

// accounts is identity: a verified account for the users listed, 404 for everyone else.
type accounts map[string]bool

func (a accounts) PayoutAccount(_ context.Context, user string) (payout.Account, bool, error) {
	if !a[user] {
		return payout.Account{}, false, nil
	}
	return payout.Account{Bank: "BCEL", AccountName: "Creator " + user, AccountNumber: "0100001234" + "5678"}, true, nil
}

// numbers is identity with the account number each listed user has, as identity formats it.
type numbers map[string]string

func (n numbers) PayoutAccount(_ context.Context, user string) (payout.Account, bool, error) {
	number, ok := n[user]
	return payout.Account{Bank: "BCEL", AccountName: "Creator " + user, AccountNumber: number}, ok, nil
}

type switches struct{ off *atomic.Bool }

func (s switches) Off(_ context.Context, keys ...string) ([]string, error) {
	if s.off != nil && s.off.Load() && slices.Contains(keys, payout.PayoutSwitch) {
		return []string{payout.PayoutSwitch}, nil
	}
	return nil, nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

var seq atomic.Int64

func user(t *testing.T) string {
	return fmt.Sprintf("u%d_%d", time.Now().UnixNano()%1_000_000_000, seq.Add(1))
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func closeMonth(t *testing.T, month string) {
	exec(t, `INSERT INTO creator_month_closes (period_month, budget_lak, cap_lak, reel_rate_lak, reel_floor_lak,
		photo_rate_lak, photo_floor_lak, floor_ratio_num, floor_ratio_den, full_lak, capped_lak, cut_lak, held_lak, final_lak,
		factor_num, factor_den, started_at, finished_at) VALUES (($1::text || '-01')::date, 1, 1, 5, 3, 1.25, 0.75, 3, 5, 0, 0, 0, 0, 0, 1, 1, now(), now())
		ON CONFLICT DO NOTHING`, month)
}

// creator adds a creators row, payout-ready since readyAt when it is not nil.
func creator(t *testing.T, u string, readyAt *time.Time) {
	exec(t, `INSERT INTO creators (user_id, version, payout_ready, payout_ready_first_at, updated_at) VALUES ($1, 1, $2, $3, now())`,
		u, readyAt != nil, readyAt)
}

func migration(t *testing.T, u string, lak int64) {
	exec(t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
		VALUES ($1, 'migration', $2, 'migration:' || $1, 'old wallet cash', 'system', '2026-12-17T00:00:00Z')`, u, lak)
}

// monthClose adds the month_close row of u for month (YYYY-MM).
func monthClose(t *testing.T, u, month string, lak int64) {
	exec(t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, created_by, created_at)
		VALUES ($1, 'month_close', $2, 'month_close:' || $1 || ':' || $3::text, ($3::text || '-01')::date, 'system', now())`, u, lak, month)
}

func postDay(t *testing.T, u, day string, lak int64) {
	exec(t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, post_id, earn_day, metric, quantity, rate_lak, created_by, created_at)
		VALUES ($1, 'post_day', $2::bigint, 'post_day:p-' || $1 || ':' || $3::text, 'p-' || $1, $3::date, 'reel_views_40s', $2::int, 1, 'system', now())`, u, lak, day)
}

func ban(t *testing.T, u string) {
	exec(t, `INSERT INTO user_status (user_id, banned, version, event_id, updated_at) VALUES ($1, true, 1, 'ev-' || $1, now())`, u)
}

func newRepo() *pgrepo.Repo { return pgrepo.New(admin) }

func newService(c *clock, ids payout.Accounts, off *atomic.Bool) *payout.Service {
	return payout.NewService(newRepo(), ids, switches{off}, settings, c.now)
}

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func reasons(c payout.Candidates, users ...string) map[string]string {
	out := map[string]string{}
	for _, l := range c.LeftOut {
		if slices.Contains(users, l.UserID) {
			out[l.UserID] = l.Reason
		}
	}
	for _, l := range c.Lines {
		if slices.Contains(users, l.UserID) {
			out[l.UserID] = "line"
		}
	}
	return out
}

func lineOf(b payout.Batch, u string) payout.Line {
	for _, l := range b.Lines {
		if l.UserID == u {
			return l
		}
	}
	return payout.Line{}
}

func auditActions(t *testing.T, subject string) []string {
	t.Helper()
	rows, err := owner.Query(context.Background(), `SELECT action FROM audit_log WHERE subject_id = $1 ORDER BY id`, subject)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

// TestBuildAndApproveOnPostgres runs the decision table against real rows, then the approve
// refusals in order, and approves with the lines of a creator banned since the build cancelled.
func TestBuildAndApproveOnPostgres(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-01")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	paid, closed, notReady, noRow, banned, small, noAccount := user(t), user(t), user(t), user(t), user(t), user(t), user(t)
	for _, u := range []string{paid, closed, banned, small, noAccount} {
		creator(t, u, &readyAt)
	}
	creator(t, notReady, nil)
	migration(t, paid, 150_000)
	monthClose(t, closed, "2027-01", 120_000)
	monthClose(t, closed, "2027-02", 50_000) // after M: not in Owed(Jan)
	postDay(t, closed, "2027-02-03", 9_000)  // after M: not in Owed(Jan)
	migration(t, notReady, 500_000)
	migration(t, noRow, 300_000)
	migration(t, banned, 400_000)
	ban(t, banned)
	migration(t, small, 50_000)
	migration(t, noAccount, 200_000)
	ids := accounts{paid: true, closed: true, notReady: true, noRow: true, banned: true, small: true}
	c := &clock{t: time.Date(2027, 2, 20, 16, 59, 0, 0, time.UTC)} // 23:59 Lao on the 20th
	off := &atomic.Bool{}
	s := newService(c, ids, off)
	all := []string{paid, closed, notReady, noRow, banned, small, noAccount}

	if _, err := s.Build(ctx, payout.KindMonthly, "2027-01", "staff-a"); code(err) != "PAYOUT_TOO_EARLY" {
		t.Fatalf("build on the 20th: %v", err)
	}
	c.t = time.Date(2027, 2, 20, 17, 0, 0, 0, time.UTC) // 00:00 Lao on the 21st
	cand, err := s.Candidates(ctx, payout.KindMonthly, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{paid: "line", closed: "line", notReady: "not_payout_ready", noRow: "not_payout_ready",
		banned: "held", small: "below_minimum", noAccount: "no_bank_account"}
	if got := reasons(cand, all...); !maps(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}

	off.Store(true)
	if _, err := s.Build(ctx, payout.KindMonthly, "2027-01", "staff-a"); code(err) != "PAYOUTS_PAUSED" {
		t.Fatalf("build while payout.all is off: %v", err)
	}
	off.Store(false)
	b, err := s.Build(ctx, payout.KindMonthly, "2027-01", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if b.Status != payout.StatusPending || b.LineCount != 2 || b.TotalLAK != 270_000 || lineOf(b, closed).GrossLAK != 120_000 ||
		lineOf(b, paid).AccountLast4 != "5678" || lineOf(b, paid).Bank != "BCEL" {
		t.Fatalf("batch = %+v", b)
	}
	var rows int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM creators WHERE user_id = $1`, noRow).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("the build inserted a creators row for %s: %d %v", noRow, rows, err)
	}
	if _, err := s.Build(ctx, payout.KindMonthly, "2027-01", "staff-c"); code(err) != "MONTHLY_BATCH_EXISTS" {
		t.Fatalf("second monthly batch: %v", err)
	}

	if _, err := s.Approve(ctx, b.ID, "staff-a", 270_000); code(err) != "SAME_APPROVER" {
		t.Fatalf("approve by the requester: %v", err)
	}
	off.Store(true)
	if _, err := s.Approve(ctx, b.ID, "staff-b", 270_000); code(err) != "PAYOUTS_PAUSED" {
		t.Fatalf("approve while payout.all is off: %v", err)
	}
	off.Store(false)
	if _, err := s.Approve(ctx, b.ID, "staff-b", 269_999); code(err) != "BATCH_TOTAL_CHANGED" {
		t.Fatalf("approve another total: %v", err)
	}
	ban(t, paid)
	got, err := s.Approve(ctx, b.ID, "staff-b", 270_000)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != payout.StatusApproved || got.ApprovedTotalLAK == nil || *got.ApprovedTotalLAK != 270_000 || *got.DecidedBy != "staff-b" {
		t.Fatalf("approved = %+v", got)
	}
	read, err := s.Get(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if l := lineOf(read, paid); l.Status != payout.LineCancelled || *l.CancelCause != payout.CauseHold {
		t.Errorf("banned creator's line = %+v", l)
	}
	if l := lineOf(read, closed); l.Status != payout.LineOpen {
		t.Errorf("payable line = %+v", l)
	}
	if got := auditActions(t, b.ID); !slices.Equal(got, []string{"payout_batch.requested", "payout_batch.approved"}) {
		t.Errorf("batch audit = %v", got)
	}
	if got := auditActions(t, b.ID+":"+paid); !slices.Equal(got, []string{"payout_line.cancelled"}) {
		t.Errorf("line audit = %v", got)
	}
	if _, err := s.Approve(ctx, b.ID, "staff-c", 270_000); code(err) != "ALREADY_DECIDED" {
		t.Errorf("second approval: %v", err)
	}
}

func maps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// TestRejectWithdrawAndExpiryOnPostgres: a withdrawn batch frees the month and its lines; a batch
// nobody decides in 72 h expires lazily, decided by system at requested_at + 72 h.
func TestRejectWithdrawAndExpiryOnPostgres(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-02")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	u := user(t)
	creator(t, u, &readyAt)
	migration(t, u, 100_000)
	c := &clock{t: time.Date(2027, 3, 21, 2, 0, 0, 0, time.UTC)}
	s := newService(c, accounts{u: true}, nil)

	b, err := s.Build(ctx, payout.KindMonthly, "2027-02", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reject(ctx, b.ID, "staff-a", "bad"); code(err) != "REASON_REQUIRED" {
		t.Fatalf("short reason: %v", err)
	}
	w, err := s.Reject(ctx, b.ID, "staff-a", "built too early")
	if err != nil || w.Status != payout.StatusWithdrawn {
		t.Fatalf("withdraw: %+v %v", w, err)
	}
	if got, _ := s.Get(ctx, b.ID); lineOf(got, u).Status != payout.LineCancelled || *lineOf(got, u).CancelCause != payout.CauseBatchNotApproved {
		t.Fatalf("withdrawn batch line = %+v", lineOf(got, u))
	}

	b2, err := s.Build(ctx, payout.KindMonthly, "2027-02", "staff-a")
	if err != nil {
		t.Fatalf("rebuild after withdraw: %v", err)
	}
	c.t = b2.RequestedAt.Add(payout.BatchTTL)
	got, err := s.Get(ctx, b2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != payout.StatusExpired || *got.DecidedBy != payout.SystemActor || !got.DecidedAt.Equal(b2.RequestedAt.Add(payout.BatchTTL)) ||
		lineOf(got, u).Status != payout.LineCancelled {
		t.Fatalf("expired = %+v", got)
	}
	if _, err := s.Approve(ctx, b2.ID, "staff-b", 100_000); code(err) != "PAYOUT_BATCH_EXPIRED" {
		t.Fatalf("approve an expired batch: %v", err)
	}
	if got := auditActions(t, b2.ID); !slices.Equal(got, []string{"payout_batch.requested", "payout_batch.expired"}) {
		t.Errorf("audit = %v", got)
	}

	b3, err := s.Build(ctx, payout.KindMonthly, "2027-02", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if r, err := s.Reject(ctx, b3.ID, "staff-b", "wrong account list"); err != nil || r.Status != payout.StatusRejected {
		t.Fatalf("reject: %+v %v", r, err)
	}
}

// TestHeldCreatorLeavesAnOlderBatch: a creator held after their line was approved loses that open
// line at the next build (cause hold), and the approved batch left with no open line is closed.
func TestHeldCreatorLeavesAnOlderBatch(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-03")
	closeMonth(t, "2027-04")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	held, other := user(t), user(t)
	creator(t, held, &readyAt)
	migration(t, held, 100_000)
	c := &clock{t: time.Date(2027, 5, 21, 2, 0, 0, 0, time.UTC)}
	s := newService(c, accounts{held: true, other: true}, nil)
	old, err := s.Build(ctx, payout.KindMonthly, "2027-03", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(ctx, old.ID, "staff-b", 100_000); err != nil {
		t.Fatal(err)
	}
	exec(t, `INSERT INTO creator_payout_holds (user_id, kind, reason, placed_by, placed_at) VALUES ($1, 'fraud_review', 'fake views', 'staff-c', now())`, held)
	creator(t, other, &readyAt)
	migration(t, other, 130_000)
	b, err := s.Build(ctx, payout.KindMonthly, "2027-04", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if b.LineCount != 1 || lineOf(b, other).GrossLAK != 130_000 {
		t.Fatalf("batch = %+v", b)
	}
	got, err := s.Get(ctx, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != payout.StatusClosed || got.ClosedAt == nil || lineOf(got, held).Status != payout.LineCancelled ||
		*lineOf(got, held).CancelCause != payout.CauseHold {
		t.Fatalf("older batch = %+v", got)
	}
}

// TestExtraBatchOnPostgres: an extra batch takes only creators whose last line for the month
// failed (or who were paid and are owed a late correction), without the minimum.
func TestExtraBatchOnPostgres(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-05")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	failed, untouched := user(t), user(t)
	creator(t, failed, &readyAt)
	migration(t, failed, 100_000)
	c := &clock{t: time.Date(2027, 6, 21, 2, 0, 0, 0, time.UTC)}
	s := newService(c, accounts{failed: true, untouched: true}, nil)
	if _, err := s.Build(ctx, payout.KindExtra, "2027-05", "staff-a"); code(err) != "NOTHING_TO_PAY" {
		t.Fatalf("extra with no failed or paid line: %v", err)
	}
	b, err := s.Build(ctx, payout.KindMonthly, "2027-05", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(ctx, b.ID, "staff-b", 100_000); err != nil {
		t.Fatal(err)
	}
	creator(t, untouched, &readyAt)
	migration(t, untouched, 500_000)
	exec(t, `UPDATE creator_payout_lines SET status = 'failed', failed_reason = 'account closed', recorded_by = 'staff-a', recorded_at = now()
		WHERE batch_id = $1 AND user_id = $2`, b.ID, failed)
	exec(t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at)
		VALUES ($1, 'adjustment', -60000, 'adjustment:' || $1, 'req-1', 'views were double counted', 'staff-b', now())`, failed)
	x, err := s.Build(ctx, payout.KindExtra, "2027-05", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if x.LineCount != 1 || !lineOf(x, failed).Late || lineOf(x, failed).GrossLAK != 40_000 {
		t.Fatalf("extra batch = %+v", x)
	}
}

// TestSeparatedAccountNumberOnPostgres: identity's number with separators stores its last 4 digits;
// one with fewer than 4 digits leaves the creator out as no_bank_account instead of failing the build.
func TestSeparatedAccountNumberOnPostgres(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-11")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	dashed, short := user(t), user(t)
	for _, u := range []string{dashed, short} {
		creator(t, u, &readyAt)
		migration(t, u, 100_000)
	}
	s := newService(&clock{t: time.Date(2027, 12, 21, 2, 0, 0, 0, time.UTC)}, numbers{dashed: "0100-1234-5", short: "12-3"}, nil)
	cand, err := s.Candidates(ctx, payout.KindMonthly, "2027-11")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := reasons(cand, dashed, short), map[string]string{dashed: "line", short: "no_bank_account"}; !maps(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	b, err := s.Build(ctx, payout.KindMonthly, "2027-11", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	if l := lineOf(b, dashed); l.AccountLast4 != "2345" || l.GrossLAK != 100_000 {
		t.Fatalf("line = %+v", l)
	}
}

// TestMigrationRowsDoNotStartTheCarryClock (proposal 5, decided 2026-12-10): migration and
// to_points rows never make a creator below the minimum paid anyway; their own earnings do.
func TestMigrationRowsDoNotStartTheCarryClock(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-09")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	migrated, returned, earner := user(t), user(t), user(t)
	for _, u := range []string{migrated, returned, earner} {
		creator(t, u, &readyAt)
	}
	migration(t, migrated, 50_000)
	migration(t, returned, 80_000)
	exec(t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
		VALUES ($1, 'to_points', -80000, 'to_points:' || $1, 'returned to points', 'system', '2027-07-01T00:00:00Z')`, returned)
	monthClose(t, returned, "2027-09", 50_000)
	monthClose(t, earner, "2027-04", 30_000) // M − 5: carried six months
	s := newService(&clock{t: time.Date(2027, 10, 21, 2, 0, 0, 0, time.UTC)}, accounts{migrated: true, returned: true, earner: true}, nil)
	cand, err := s.Candidates(ctx, payout.KindMonthly, "2027-09")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{migrated: "below_minimum", returned: "below_minimum", earner: "line"}
	if got := reasons(cand, migrated, returned, earner); !maps(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	for _, l := range cand.Lines {
		if l.UserID == earner && (!l.PaidAnyway || l.GrossLAK != 30_000) {
			t.Fatalf("carried line = %+v", l)
		}
	}
}

// TestFactsOnPostgres pins Owed(M) and the facts the rules read: rows after M are left out, the
// carry-over clock starts after the last payout row, a deletion is final after the grace.
func TestFactsOnPostgres(t *testing.T) {
	ctx := context.Background()
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	u, gone := user(t), user(t)
	creator(t, u, &readyAt)
	migration(t, u, 80_000)
	exec(t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
		VALUES ($1, 'to_points', -80000, 'to_points:' || $1, 'returned to points', 'system', now())`, u)
	postDay(t, u, "2027-01-31", 7_000)
	monthClose(t, u, "2027-01", 3_000)
	exec(t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, payout_batch_id, bank_reference, approval_id, created_by, created_at)
		VALUES ($1, 'payout', -10000, 'payout:b-old:' || $1, 'b-old', 'FT-1', 'b-old', 'staff-a', '2027-02-25T03:00:00Z')`, u)
	monthClose(t, u, "2027-02", 4_000) // the oldest row after the last payout
	postDay(t, u, "2027-03-02", 2_000) // after M = February
	exec(t, `INSERT INTO account_deletions (user_id, pending, requested_at, version, event_id, updated_at)
		VALUES ($1, true, '2027-02-01T00:00:00Z', 1, 'del-1', now())`, gone)
	now := time.Date(2027, 3, 3, 0, 0, 0, 0, time.UTC) // 30 days and a bit after the request

	var facts []payout.Facts
	err := pgrepo.New(admin).InTx(ctx, func(tx payout.Tx) error {
		var err error
		facts, err = tx.Facts(ctx, []string{u, gone}, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), now, settings.DeletionGrace)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 {
		t.Fatalf("facts = %+v", facts)
	}
	f := facts[0]
	if facts[0].UserID != min(u, gone) {
		f = facts[1]
	}
	feb := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	if !f.Creator || !f.PayoutReady || f.OwedLAK != 4_000 || f.MigrationLAK != 80_000 || !f.ToPoints || f.Held || f.DeletionFinal ||
		f.OldestUnpaid == nil || !f.OldestUnpaid.Equal(feb) {
		t.Errorf("facts of %s = %+v (oldest %v)", u, f, f.OldestUnpaid)
	}
	g := facts[0]
	if g.UserID != gone {
		g = facts[1]
	}
	if g.Creator || !g.DeletionFinal || g.OwedLAK != 0 || g.OldestUnpaid != nil {
		t.Errorf("facts of %s = %+v", gone, g)
	}
}

// TestPayoutGuardsOnPostgres: the guard triggers and CHECKs refuse every move outside the state
// machine, for points_admin and the schema owner alike; points_app cannot touch batches. The unique
// index refuses a second open line for a creator, whatever the Go rules say.
func TestPayoutGuardsOnPostgres(t *testing.T) {
	ctx := context.Background()
	closeMonth(t, "2027-07")
	readyAt := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	u := user(t)
	creator(t, u, &readyAt)
	migration(t, u, 100_000)
	s := newService(&clock{t: time.Date(2027, 8, 21, 2, 0, 0, 0, time.UTC)}, accounts{u: true}, nil)
	b, err := s.Build(ctx, payout.KindMonthly, "2027-07", "staff-a")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var other string
	if err := tx.QueryRow(ctx, `INSERT INTO creator_payout_batches (kind, period_month, status, line_count, total_lak, requested_by, requested_at)
		VALUES ('extra', '2027-07-01', 'pending', 1, 100000, 'staff-a', now()) RETURNING id`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO creator_payout_lines (batch_id, user_id, gross_lak, withholding_lak, net_lak, bank, account_last4,
		paid_anyway, deletion, late, status) VALUES ($1, $2, 100000, 0, 100000, 'BCEL', '5678', false, false, true, 'open')`, other, u)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23505" || pe.ConstraintName != "creator_payout_lines_one_open" {
		t.Errorf("second open line for %s: err = %v", u, err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	refused := func(pool *pgxpool.Pool, what, sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || (pe.Code != "23514" && pe.Code != "P0001" && pe.Code != "23001" && pe.Code != "42501") {
			t.Errorf("%s: err = %v", what, err)
		}
	}
	refused(admin, "self-approval", `UPDATE creator_payout_batches SET status = 'approved', decided_by = 'staff-a', decided_at = now(), approved_total_lak = 100000 WHERE id = $1`, b.ID)
	refused(admin, "approved total differs", `UPDATE creator_payout_batches SET status = 'approved', decided_by = 'staff-b', decided_at = now(), approved_total_lak = 99999 WHERE id = $1`, b.ID)
	refused(owner, "pending to closed", `UPDATE creator_payout_batches SET status = 'closed', closed_at = now() WHERE id = $1`, b.ID)
	refused(owner, "total changed on approval", `UPDATE creator_payout_batches SET status = 'approved', decided_by = 'staff-b', decided_at = now(),
		approved_total_lak = 1, total_lak = 1 WHERE id = $1`, b.ID)
	refused(owner, "line amount changed", `UPDATE creator_payout_lines SET gross_lak = 1, net_lak = 1 WHERE batch_id = $1`, b.ID)
	refused(admin, "paid without export", `UPDATE creator_payout_lines SET status = 'paid', bank_reference = 'FT-1', recorded_by = 'staff-a', recorded_at = now() WHERE batch_id = $1`, b.ID)
	refused(owner, "line deleted", `DELETE FROM creator_payout_lines WHERE batch_id = $1`, b.ID)
	refused(owner, "batch deleted", `DELETE FROM creator_payout_batches WHERE id = $1`, b.ID)
	refused(app, "points_app reads batches", `SELECT * FROM creator_payout_batches`)
	refused(app, "points_app writes lines", `UPDATE creator_payout_lines SET status = 'cancelled', cancel_cause = 'hold' WHERE batch_id = $1`, b.ID)
	if _, err := s.Reject(ctx, b.ID, "staff-b", "not this month"); err != nil {
		t.Fatal(err)
	}
	refused(owner, "rejected to approved", `UPDATE creator_payout_batches SET status = 'approved', approved_total_lak = 100000 WHERE id = $1`, b.ID)
	refused(owner, "cancelled line reopened", `UPDATE creator_payout_lines SET status = 'open', cancel_cause = NULL WHERE batch_id = $1`, b.ID)
	if _, err := app.Exec(ctx, `SELECT count(*) FROM creator_payout_lines`); err != nil {
		t.Errorf("points_app reads lines (intent 0046): %v", err)
	}
}
