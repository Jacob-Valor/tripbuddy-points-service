package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	adjustpg "github.com/paperplanehq/tripbuddy-points-service/internal/adjust/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var (
	quiet  = slog.New(slog.DiscardHandler)
	launch = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	// 03:00 on 15 Feb 2027 in Vientiane: January 2027 is the previous Lao month.
	jobTime = time.Date(2027, 2, 14, 20, 0, 0, 0, time.UTC)
)

// guaranteeDB is a migrated scratch database with roles; it returns the points_app and points_admin
// URLs and an owner pool.
func guaranteeDB(t *testing.T) (string, string, *pgxpool.Pool) {
	t.Helper()
	dsn := testpg.ScratchDB(t, "cmd_guarantee")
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
	if _, err := conn.ExecContext(ctx, `ALTER ROLE points_app PASSWORD 'points_app'; ALTER ROLE points_admin PASSWORD 'points_admin'`); err != nil {
		t.Fatal(err)
	}
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	return testpg.WithUser(dsn, "points_app", "points_app"), testpg.WithUser(dsn, "points_admin", "points_admin"), owner
}

func exec(t *testing.T, owner *pgxpool.Pool, q string, args ...any) {
	t.Helper()
	if _, err := owner.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

// creator adds a creators row and one eligibility snapshot effective at launch: a founding window
// from launch for 12 months, or a met target when founding is false.
func creator(t *testing.T, owner *pgxpool.Pool, u string, founding bool) {
	t.Helper()
	exec(t, owner, `INSERT INTO creators (user_id, version, updated_at) VALUES ($1, 1, now())`, u)
	if founding {
		exec(t, owner, `INSERT INTO creator_eligibility (user_id, version, effective_on, occurred_at, payout_ready, founding_from, founding_until, event_id, received_at)
			VALUES ($1, 1, '2026-12-17', '2026-12-17T03:00:00Z', false, '2026-12-17', '2027-12-16', 'elig-' || $1, now())`, u)
		return
	}
	exec(t, owner, `INSERT INTO creator_eligibility (user_id, version, effective_on, occurred_at, payout_ready, target_month, target_met,
		followers, followers_target, views_30d, views_target, event_id, received_at)
		VALUES ($1, 1, '2026-12-17', '2026-12-17T03:00:00Z', true, '2026-11-01', true, 200, 100, 2000, 1500, 'elig-' || $1, now())`, u)
}

// revise adds a later snapshot effective on effective: founding with the launch window, or none.
func revise(t *testing.T, owner *pgxpool.Pool, u string, version int, effective string, founding bool) {
	t.Helper()
	from, until := any(nil), any(nil)
	if founding {
		from, until = "2026-12-17", "2027-12-16"
	}
	exec(t, owner, `INSERT INTO creator_eligibility (user_id, version, effective_on, occurred_at, payout_ready, founding_from, founding_until, event_id, received_at)
		VALUES ($1, $2::bigint, $3::date, $3::date, false, $4::date, $5::date, format('elig-%s-%s', $1::text, $2::bigint), now())`, u, version, effective, from, until)
}

// post adds a post with one decided day (outcome) and its counts by revision.
func post(t *testing.T, owner *pgxpool.Pool, u, id, postedAt, outcome string, quantities ...int) {
	t.Helper()
	exec(t, owner, `INSERT INTO creator_posts (post_id, user_id, metric, posted_at, eligible, eligibility_basis, eligibility_version, event_id, created_at)
		VALUES ($1, $2, 'reel_views_40s', $3, true, 'founding', 1, 'ev-' || $1, now())`, id, u, postedAt)
	day := earn.LaoDay(mustTime(t, postedAt))
	for i, q := range quantities {
		exec(t, owner, `INSERT INTO creator_view_counts (post_id, earn_day, revision, quantity, event_id, created_at) VALUES ($1, $2, $3, $4, 'ev-' || $1, now())`,
			id, day, i+1, q)
	}
	exec(t, owner, `INSERT INTO creator_post_days (post_id, earn_day, user_id, outcome, rate_lak, event_id, created_at) VALUES ($1, $2, $3, $4, 5, 'ev-' || $1, now())`,
		id, day, u, outcome)
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// posts adds n plain January posts with 100 counted views each.
func posts(t *testing.T, owner *pgxpool.Pool, u string, n int) {
	t.Helper()
	for i := range n {
		post(t, owner, u, fmt.Sprintf("%s-p%d", u, i), fmt.Sprintf("2027-01-%02dT05:00:00Z", 10+i), "counted", 100)
	}
}

// line adds the creator's January close line with final F and hold H (cut = F + H), and the hold.
func line(t *testing.T, owner *pgxpool.Pool, u string, final, held int64) int64 {
	t.Helper()
	exec(t, owner, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, created_by, created_at)
		VALUES ($1, 'month_close', $2, 'month_close:' || $1 || ':2027-01', '2027-01-01', 'creatorclose', now())`, u, final)
	exec(t, owner, `INSERT INTO creator_month_lines (period_month, user_id, full_lak, capped_lak, cut_lak, held_lak, final_lak, estimate_lak,
		month_close_entry_id, created_at) VALUES ('2027-01-01', $1, $2, $2, $2, $3, $4, 0,
		(SELECT id FROM creator_earnings WHERE idempotency_key = 'month_close:' || $1 || ':2027-01'), now())`, u, final+held, held, final)
	if held == 0 {
		return 0
	}
	var id int64
	if err := owner.QueryRow(context.Background(), `INSERT INTO creator_budget_holds (period_month, user_id, amount_lak, created_at)
		VALUES ('2027-01-01', $1, $2, now()) RETURNING id`, u, held).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// closeJanuary writes January's run row: the month is closed for cmd/guarantee.
func closeJanuary(t *testing.T, owner *pgxpool.Pool) {
	t.Helper()
	exec(t, owner, `INSERT INTO creator_month_closes (period_month, budget_lak, cap_lak, reel_rate_lak, reel_floor_lak, photo_rate_lak,
		photo_floor_lak, floor_ratio_num, floor_ratio_den, full_lak, capped_lak, cut_lak, held_lak, final_lak, factor_num, factor_den,
		started_at, finished_at) VALUES ('2027-01-01', 10000000, 2000000, 5, 3, 1.25, 0.75, 3, 5, 0, 0, 0, 0, 0, 1, 1, now(), now())`)
}

func switchOn(t *testing.T, owner *pgxpool.Pool) {
	exec(t, owner, `UPDATE kill_switches SET off = false WHERE key = 'creator.guarantee'`)
}

func lines(t *testing.T, owner *pgxpool.Pool) map[string]string {
	t.Helper()
	rows, err := owner.Query(context.Background(), `SELECT user_id, format('%s posts=%s earned=%s topup=%s', outcome, posts, earned_lak, coalesce(topup_lak::text, '-'))
		FROM guarantee_lines WHERE period_month = '2027-01-01' AND guarantee_lak = 150000`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for rows.Next() {
		var u, s string
		if err := rows.Scan(&u, &s); err != nil {
			t.Fatal(err)
		}
		out[u] = s
	}
	return out
}

// TestGuaranteeLinesAsPointsApp (req. 6-8): the default month is the previous Lao month; each
// founding creator gets the first outcome that applies; posts count by the Lao day of posted_at with
// a counted day whose latest revision is > 0; earned adds the hold_release rows of the month's hold;
// a target-only creator and one revoked before the month's last day get no line, one revoked and
// restored inside it is not_eligible; a re-run exits 0 and writes nothing; while the line is pending
// the creator's hold release is refused with GUARANTEE_PENDING (req. 13).
func TestGuaranteeLinesAsPointsApp(t *testing.T) {
	appURL, adminURL, owner := guaranteeDB(t)
	ctx := context.Background()
	for _, u := range []string{"a", "b", "c", "d", "g", "h", "p", "r", "z"} {
		creator(t, owner, u, true)
	}
	creator(t, owner, "e", false)
	revise(t, owner, "g", 2, "2027-01-10", false)
	revise(t, owner, "g", 3, "2027-01-20", true)
	revise(t, owner, "r", 2, "2027-01-10", false)
	// a: 7 plain posts and one at 03:00 on 1 January Lao time (31 December UTC); a post whose latest
	// count is 0 and a paused-only post do not count.
	posts(t, owner, "a", 7)
	post(t, owner, "a", "a-newyear", "2027-01-01T03:00:00+07:00", "counted", 50)
	post(t, owner, "a", "a-zeroed", "2027-01-20T05:00:00Z", "counted", 300, 0)
	post(t, owner, "a", "a-paused", "2027-01-21T05:00:00Z", "paused", 300)
	// b: 7 plain posts and one at 03:00 on 1 February Lao time (31 January UTC).
	posts(t, owner, "b", 7)
	post(t, owner, "b", "b-february", "2027-02-01T03:00:00+07:00", "counted", 50)
	for _, u := range []string{"c", "d", "e", "g", "h", "p", "r"} {
		posts(t, owner, u, 8)
	}
	exec(t, owner, `INSERT INTO user_status (user_id, banned, version, event_id, updated_at) VALUES ('d', true, 1, 'ban-d', now())`)
	closeJanuary(t, owner)
	line(t, owner, "a", 100_000, 0)
	line(t, owner, "b", 10_000, 0)
	line(t, owner, "c", 150_000, 0)
	line(t, owner, "d", 0, 0)
	line(t, owner, "e", 0, 0)
	released := line(t, owner, "h", 60_000, 40_000)
	exec(t, owner, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, reason, created_by, created_at)
		VALUES ('h', 'hold_release', 40000, 'hold_release:' || $1::bigint, 'req-h', 'budget allows it now', 'staff-b', now())`, released)
	open := line(t, owner, "p", 20_000, 50_000)
	switchOn(t, owner)

	cfg := config.Guarantee{DatabaseURL: appURL, LaunchDay: launch}
	if err := run(ctx, cfg, quiet, jobTime); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"a": "pending posts=8 earned=100000 topup=50000",
		"b": "too_few_posts posts=7 earned=10000 topup=-",
		"c": "earned_enough posts=8 earned=150000 topup=-",
		"d": "not_eligible posts=8 earned=0 topup=-",
		"g": "not_eligible posts=8 earned=0 topup=-",
		"h": "pending posts=8 earned=100000 topup=50000",
		"p": "pending posts=8 earned=20000 topup=130000",
		"z": "too_few_posts posts=0 earned=0 topup=-",
	}
	assertLines(t, owner, want)
	if err := run(ctx, cfg, quiet, jobTime.Add(time.Hour)); err != nil {
		t.Fatalf("re-run: %v", err)
	}
	assertLines(t, owner, want)

	// p's open hold: its release is refused while p's line is pending, and writes nothing.
	admin, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	now := func() time.Time { return jobTime }
	svc := adjust.NewService(adjustpg.New(admin, ledger.NewService(ledgerpg.New(admin), nil, earn.Default, now)), adjust.Settings{ApprovalThreshold: 1000}, now)
	r, err := svc.Request(ctx, adjust.NewRequest{UserID: "p", Amount: 50_000, Reason: "budget allows the held cash now", RequestedBy: "staff-a",
		Target: adjust.TargetCreatorCash, CreatorKind: adjust.CashHoldRelease, HoldID: new(open)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, r.ID, "staff-b", ""); !errors.Is(err, creatorcash.ErrGuaranteePending) {
		t.Errorf("release with a pending line: %v, want GUARANTEE_PENDING", err)
	}
	if n := count(t, owner, `SELECT count(*) FROM creator_earnings WHERE user_id = 'p' AND kind = 'hold_release'`); n != 0 {
		t.Errorf("refused release wrote %d rows", n)
	}
}

func assertLines(t *testing.T, owner *pgxpool.Pool, want map[string]string) {
	t.Helper()
	got := lines(t, owner)
	if len(got) != len(want) {
		t.Errorf("lines = %v", got)
	}
	for u, w := range want {
		if got[u] != w {
			t.Errorf("%s: %q, want %q", u, got[u], w)
		}
	}
}

func count(t *testing.T, owner *pgxpool.Pool, q string) int64 {
	t.Helper()
	var n int64
	if err := owner.QueryRow(context.Background(), q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestGuaranteeRefusesAndSwitchOffIsFinal: before the close, before the launch and with an
// unreachable database the job fails and writes nothing; with the switch off every line is
// guarantee_off, and turning it on later changes none.
func TestGuaranteeRefusesAndSwitchOffIsFinal(t *testing.T) {
	appURL, _, owner := guaranteeDB(t)
	ctx := context.Background()
	creator(t, owner, "a", true)
	posts(t, owner, "a", 8)
	cfg := config.Guarantee{DatabaseURL: appURL, LaunchDay: launch}
	if err := run(ctx, cfg, quiet, jobTime); !errors.Is(err, creatorcash.ErrMonthNotClosed) {
		t.Errorf("not closed: %v", err)
	}
	early := cfg
	early.Month = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if err := run(ctx, early, quiet, jobTime); !errors.Is(err, creatorcash.ErrBeforeLaunch) {
		t.Errorf("before launch: %v", err)
	}
	down := cfg
	down.DatabaseURL = "postgres://points_app:points_app@127.0.0.1:1/points?sslmode=disable"
	if err := run(ctx, down, quiet, jobTime); err == nil {
		t.Error("unreachable database accepted")
	}
	if n := count(t, owner, `SELECT count(*) FROM guarantee_lines`); n != 0 {
		t.Fatalf("a refused run wrote %d lines", n)
	}
	closeJanuary(t, owner)
	if err := run(ctx, cfg, quiet, jobTime); err != nil {
		t.Fatal(err)
	}
	switchOn(t, owner)
	if err := run(ctx, cfg, quiet, jobTime); err != nil {
		t.Fatal(err)
	}
	assertLines(t, owner, map[string]string{"a": "guarantee_off posts=8 earned=0 topup=-"})
}
