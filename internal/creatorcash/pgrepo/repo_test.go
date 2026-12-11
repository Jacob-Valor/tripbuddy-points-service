package pgrepo_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	creatorpg "github.com/paperplanehq/tripbuddy-points-service/internal/creator/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	cashhttp "github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// app writes as points_app (the event port and cmd/creatorclose), admin reads as points_admin (the
// staff API), owner sets up what other modules own (bans, a closed month).
var app, admin, owner *pgxpool.Pool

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
		if _, err := conn.ExecContext(ctx, `ALTER ROLE points_admin PASSWORD 'points_admin'; ALTER ROLE points_app PASSWORD 'points_app'`); err != nil {
			return err
		}
		if app, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_app", "points_app")); err != nil {
			return err
		}
		if admin, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_admin", "points_admin")); err != nil {
			return err
		}
		owner, err = pgxpool.New(ctx, dsn)
		return err
	}))
}

var (
	lao    = time.FixedZone("Asia/Vientiane", 7*60*60)
	launch = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	// received is 10:00 on 20 Jan 2027 in Vientiane: every day up to 19 January is over.
	received = time.Date(2027, 1, 20, 3, 0, 0, 0, time.UTC)
	seq      atomic.Int64
)

func id(t *testing.T, what string) string {
	return fmt.Sprintf("%s-%s-%d", what, strings.ReplaceAll(t.Name(), "/", "-"), seq.Add(1))
}

func rates(t *testing.T) creatorcash.Rates {
	t.Helper()
	r, err := creatorcash.NewRates(creatorcash.RateSettings{ReelRatePer1000: "5000", ReelFloorPer1000: "3000", PhotoRate: "1.25", PhotoFloor: "0.75", MonthlyCap: 2_000_000})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// eligible stores a met-target snapshot for userID that applies from the Lao day of occurred.
func eligible(t *testing.T, userID string, version int64, occurred time.Time) {
	t.Helper()
	data := fmt.Sprintf(`{"user_id":%q,"version":%d,"payout_ready":false,"founding_from":null,"founding_until":null,`+
		`"target":{"month":"2026-08","met":true,"followers":240,"followers_target":100,"views_30d":3150,"views_target":1500}}`, userID, version)
	err := pgx.BeginFunc(context.Background(), app, func(tx pgx.Tx) error {
		_, err := creatorpg.EventsIn(tx, launch, lao).ApplyEligibility(context.Background(), id(t, "elig"), occurred, occurred, []byte(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

type count struct {
	post, user, metric, earnDay, posted string
	quantity, revision                  int
}

func (c count) data() []byte {
	return fmt.Appendf(nil, `{"post_id":%q,"user_id":%q,"metric":%q,"quantity":%d,"earn_day":%q,"posted_at":%q,"revision":%d}`,
		c.post, c.user, c.metric, c.quantity, c.earnDay, c.posted, c.revision)
}

// apply runs one count through the event port in its own transaction, as the ledger does.
func apply(t *testing.T, views *creatorcash.Views, c count, paused bool) (string, int64, error) {
	t.Helper()
	var outcome string
	var lak int64
	err := pgx.BeginFunc(context.Background(), app, func(tx pgx.Tx) error {
		var err error
		outcome, lak, err = pgrepo.EventsIn(tx, views).ApplyViews(context.Background(), id(t, "ev"), received, paused, c.data())
		return err
	})
	return outcome, lak, err
}

func mustApply(t *testing.T, views *creatorcash.Views, c count, paused bool, outcome string, lak int64) {
	t.Helper()
	got, gotLAK, err := apply(t, views, c, paused)
	if err != nil || got != outcome || gotLAK != lak {
		t.Fatalf("%+v: got %s %d %v, want %s %d", c, got, gotLAK, err, outcome, lak)
	}
}

func scalar[T any](t *testing.T, q string, args ...any) T {
	t.Helper()
	var v T
	if err := owner.QueryRow(context.Background(), q, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v
}

func earnings(t *testing.T, userID string) int64 {
	return scalar[int64](t, `SELECT count(*) FROM creator_earnings WHERE user_id = $1`, userID)
}

// TestViewsOnPostgres: each outcome as points_app, the post_day row in the 00014 shape, revisions,
// replays, the 422 cases (nothing stored), eligibility decided once per post, and bans.
func TestViewsOnPostgres(t *testing.T) {
	views := creatorcash.NewViews(rates(t))
	u := id(t, "u")
	eligible(t, u, 1, time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC))
	post := id(t, "p")
	c := count{post: post, user: u, metric: creatorcash.MetricReel, earnDay: "2027-01-05", posted: "2027-01-02T04:10:00Z", quantity: 412, revision: 1}

	mustApply(t, views, c, false, creatorcash.OutcomeCounted, 2060)
	var kind, key, rate, createdBy, metric string
	var amount, quantity int64
	if err := owner.QueryRow(context.Background(), `SELECT kind, idempotency_key, rate_lak::text, created_by, metric, amount_lak, quantity
		FROM creator_earnings WHERE user_id = $1`, u).Scan(&kind, &key, &rate, &createdBy, &metric, &amount, &quantity); err != nil {
		t.Fatal(err)
	}
	if kind != "post_day" || key != "post_day:"+post+":2027-01-05" || rate != "5.0000" || createdBy != "creator.views_qualified" ||
		metric != creatorcash.MetricReel || amount != 2060 || quantity != 412 {
		t.Errorf("post_day row: %s %s %s %s %s %d %d", kind, key, rate, createdBy, metric, amount, quantity)
	}
	if basis := scalar[string](t, `SELECT eligibility_basis || ':' || eligibility_version || ':' || eligible FROM creator_posts WHERE post_id = $1`, post); basis != "target:1:true" {
		t.Errorf("post eligibility %s", basis)
	}
	if n := scalar[int64](t, `SELECT count(*) FROM creator_post_days d JOIN creator_earnings e ON e.id = d.entry_id WHERE d.post_id = $1 AND d.outcome = 'counted'`, post); n != 1 {
		t.Errorf("day rows linked to the entry: %d", n)
	}

	// Replay, revisions, and the refusals: each refusal stores nothing.
	mustApply(t, views, c, false, creatorcash.OutcomeAlreadyProcessed, 0)
	c3 := c
	c3.revision, c3.quantity = 3, 300
	mustApply(t, views, c3, false, creatorcash.OutcomeRevised, 0)
	c2 := c
	c2.revision, c2.quantity = 2, 350
	mustApply(t, views, c2, false, creatorcash.OutcomeStaleRevision, 0)
	if n := earnings(t, u); n != 1 {
		t.Errorf("revisions wrote money: %d rows", n)
	}
	before := scalar[int64](t, `SELECT count(*) FROM creator_view_counts WHERE post_id = $1`, post)
	for name, bad := range map[string]count{
		"same revision, other quantity": func() count { b := c; b.quantity = 413; return b }(),
		"other user":                    func() count { b := c; b.user, b.revision = "u-other", 4; return b }(),
		"other metric":                  func() count { b := c; b.metric, b.revision = creatorcash.MetricPhoto, 4; return b }(),
		"other posted_at":               func() count { b := c; b.posted, b.revision = "2027-01-02T04:11:00Z", 4; return b }(),
		"earn_day not over":             func() count { b := c; b.earnDay, b.revision = "2027-01-20", 4; return b }(),
	} {
		_, _, err := apply(t, views, bad, false)
		var e *apperr.Error
		if !errors.As(err, &e) || e.Kind != apperr.Invalid {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if after := scalar[int64](t, `SELECT count(*) FROM creator_view_counts WHERE post_id = $1`, post); after != before {
		t.Errorf("a refused count was stored: %d → %d", before, after)
	}

	// Day 61 (posted 20 Nov Lao) is outside the window, day 60 counts; quantity 0 and photo.
	old := c
	old.post, old.posted, old.earnDay = id(t, "p"), "2026-11-20T03:00:00Z", "2027-01-19"
	mustApply(t, views, old, false, creatorcash.OutcomeOutsideWindow, 0)
	old.earnDay = "2027-01-18"
	mustApply(t, views, old, false, creatorcash.OutcomeCounted, 2060)
	zero := c
	zero.earnDay, zero.quantity = "2027-01-06", 0
	mustApply(t, views, zero, false, creatorcash.OutcomeCounted, 0)
	photo := count{post: id(t, "p"), user: u, metric: creatorcash.MetricPhoto, earnDay: "2027-01-06", posted: "2027-01-06T01:00:00Z", quantity: 7, revision: 1}
	mustApply(t, views, photo, false, creatorcash.OutcomeCounted, 8)
	if n := earnings(t, u); n != 3 {
		t.Errorf("post_day rows %d, want 3 (no row for quantity 0)", n)
	}

	// The switch, then a ban: decided, never paid by a later revision.
	paused := c
	paused.earnDay = "2027-01-07"
	mustApply(t, views, paused, true, creatorcash.OutcomePaused, 0)
	paused.revision = 2
	mustApply(t, views, paused, false, creatorcash.OutcomeRevised, 0)
	if _, err := owner.Exec(context.Background(), `INSERT INTO user_status (user_id, banned, version, event_id, updated_at) VALUES ($1, true, 1, $2, now())`, u, id(t, "ban")); err != nil {
		t.Fatal(err)
	}
	banned := c
	banned.earnDay = "2027-01-08"
	mustApply(t, views, banned, false, creatorcash.OutcomeUserBanned, 0)
	if n := earnings(t, u); n != 3 {
		t.Errorf("paused or banned days paid: %d rows", n)
	}
}

// TestEligibilityDecidedOncePerPost: no snapshot on the posting day → not_eligible, no creators row
// inserted; a snapshot sent later never flips the post's remaining days.
func TestEligibilityDecidedOncePerPost(t *testing.T) {
	views := creatorcash.NewViews(rates(t))
	u := id(t, "u")
	c := count{post: id(t, "p"), user: u, metric: creatorcash.MetricReel, earnDay: "2027-01-05", posted: "2027-01-02T04:10:00Z", quantity: 100, revision: 1}
	mustApply(t, views, c, false, creatorcash.OutcomeNotEligible, 0)
	if n := scalar[int64](t, `SELECT count(*) FROM creators WHERE user_id = $1`, u); n != 0 {
		t.Error("a creators row was inserted")
	}
	if basis := scalar[string](t, `SELECT eligibility_basis || ':' || COALESCE(eligibility_version::text, 'null') FROM creator_posts WHERE post_id = $1`, c.post); basis != "none:null" {
		t.Errorf("basis %s", basis)
	}
	eligible(t, u, 1, time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC))
	c.earnDay = "2027-01-06"
	mustApply(t, views, c, false, creatorcash.OutcomeNotEligible, 0)
	// A new post on a day the snapshot applies earns.
	fresh := c
	fresh.post = id(t, "p")
	mustApply(t, views, fresh, false, creatorcash.OutcomeCounted, 500)
}

func closeRow(t *testing.T, month string) {
	t.Helper()
	if _, err := owner.Exec(context.Background(), `INSERT INTO creator_month_closes (period_month, budget_lak, cap_lak, reel_rate_lak, reel_floor_lak,
		photo_rate_lak, photo_floor_lak, floor_ratio_num, floor_ratio_den, full_lak, capped_lak, cut_lak, held_lak, final_lak,
		factor_num, factor_den, started_at, finished_at) VALUES ($1, 1, 1, 5, 3, 1.25, 0.75, 3, 5, 0, 0, 0, 0, 0, 1, 1, now(), now())`, month); err != nil {
		t.Fatal(err)
	}
}

// TestMonthClosedOnPostgres: after the close, a new revision is month_closed and stores nothing; the
// stored revision still answers already_processed.
func TestMonthClosedOnPostgres(t *testing.T) {
	views := creatorcash.NewViews(rates(t))
	c := count{post: id(t, "p"), user: id(t, "u"), metric: creatorcash.MetricReel, earnDay: "2026-08-05", posted: "2026-08-02T04:10:00Z", quantity: 100, revision: 1}
	mustApply(t, views, c, false, creatorcash.OutcomeNotEligible, 0)
	closeRow(t, "2026-08-01")
	mustApply(t, views, c, false, creatorcash.OutcomeAlreadyProcessed, 0)
	c.revision = 2
	mustApply(t, views, c, false, creatorcash.OutcomeMonthClosed, 0)
	other := c
	other.post, other.revision = id(t, "p"), 1
	mustApply(t, views, other, false, creatorcash.OutcomeMonthClosed, 0)
	if n := scalar[int64](t, `SELECT count(*) FROM creator_view_counts WHERE post_id IN ($1, $2)`, c.post, other.post); n != 1 {
		t.Errorf("counts stored after the close: %d", n)
	}
}

// TestCloseOnPostgres: the close as points_app with the floor and a hold; lines, month_close rows,
// holds and the run row add up; a creator's rows for the month sum to F; a re-run writes nothing;
// too early writes nothing; a count after the close is month_closed.
func TestCloseOnPostgres(t *testing.T) {
	r := rates(t)
	views := creatorcash.NewViews(r)
	a, b, none := id(t, "a"), id(t, "b"), id(t, "none")
	for _, u := range []string{a, b} {
		eligible(t, u, 1, time.Date(2026, 9, 20, 3, 0, 0, 0, time.UTC))
	}
	// a: 500,000 views (2,500,000, capped at 2,000,000). b: 200,000 then corrected to 100,000 (500,000),
	// plus a day first counted 0 and revised to 20,000 (100,000).
	pa := count{post: id(t, "p"), user: a, metric: creatorcash.MetricReel, earnDay: "2026-10-03", posted: "2026-10-01T04:00:00Z", quantity: 500_000, revision: 1}
	mustApply(t, views, pa, false, creatorcash.OutcomeCounted, 2_500_000)
	pb := count{post: id(t, "p"), user: b, metric: creatorcash.MetricReel, earnDay: "2026-10-04", posted: "2026-10-01T04:00:00Z", quantity: 200_000, revision: 1}
	mustApply(t, views, pb, false, creatorcash.OutcomeCounted, 1_000_000)
	pb.revision, pb.quantity = 2, 100_000
	mustApply(t, views, pb, false, creatorcash.OutcomeRevised, 0)
	zb := pb
	zb.earnDay, zb.revision, zb.quantity = "2026-10-05", 1, 0
	mustApply(t, views, zb, false, creatorcash.OutcomeCounted, 0)
	zb.revision, zb.quantity = 2, 20_000
	mustApply(t, views, zb, false, creatorcash.OutcomeRevised, 0)
	mustApply(t, views, count{post: id(t, "p"), user: none, metric: creatorcash.MetricReel, earnDay: "2026-10-04", posted: "2026-10-01T04:00:00Z", quantity: 9, revision: 1},
		false, creatorcash.OutcomeNotEligible, 0)

	oct := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	st := pgrepo.NewStore(app)
	early := creatorcash.NewCloser(st, r, 1_000_000, func() time.Time { return time.Date(2026, 11, 14, 18, 59, 0, 0, time.UTC) })
	if _, err := early.Close(context.Background(), oct); !errors.Is(err, creatorcash.ErrTooEarly) {
		t.Fatalf("early: %v", err)
	}
	c := creatorcash.NewCloser(st, r, 1_000_000, func() time.Time { return time.Date(2026, 11, 14, 19, 0, 0, 0, time.UTC) })
	res, err := c.Close(context.Background(), oct)
	if err != nil || res.AlreadyClosed {
		t.Fatalf("close: %+v %v", res, err)
	}
	// E = 2,000,000 + 600,000 > B = 1,000,000; B/E = 5/13 < 3/5: the floor. P = 1,200,000 + 360,000.
	run := res.Run
	if run.FactorNum != 3 || run.FactorDen != 5 || run.Full != 3_100_000 || run.Capped != 2_600_000 || run.Cut != 1_560_000 || run.Final > 1_000_000 {
		t.Fatalf("run %+v", run)
	}
	want := map[string][2]int64{a: {1_200_000 - 769_230, 769_230}, b: {360_000 - 230_769, 230_769}} // held, final
	for _, u := range []string{a, b} {
		held := scalar[int64](t, `SELECT amount_lak FROM creator_budget_holds WHERE user_id = $1 AND period_month = '2026-10-01'`, u)
		sum := scalar[int64](t, `SELECT sum(amount_lak)::bigint FROM creator_earnings WHERE user_id = $1 AND (earn_day >= '2026-10-01' AND earn_day < '2026-11-01' OR period_month = '2026-10-01')`, u)
		if held != want[u][0] || sum != want[u][1] {
			t.Errorf("%s: held %d, owed for October %d, want %v", u, held, sum, want[u])
		}
	}
	if n := scalar[int64](t, `SELECT count(*) FROM creator_month_lines WHERE user_id = $1`, none); n != 0 {
		t.Error("a creator without a counted day got a line")
	}
	stored := scalar[string](t, `SELECT budget_lak || ' ' || reel_rate_lak || ' ' || photo_floor_lak || ' ' || final_lak || ' ' || held_lak FROM creator_month_closes WHERE period_month = '2026-10-01'`)
	if stored != fmt.Sprintf("1000000 5.0000 0.7500 %d %d", run.Final, run.Held) {
		t.Errorf("run row %s", stored)
	}

	rows := scalar[int64](t, `SELECT count(*) FROM creator_earnings`)
	again, err := c.Close(context.Background(), oct)
	if err != nil || !again.AlreadyClosed || scalar[int64](t, `SELECT count(*) FROM creator_earnings`) != rows {
		t.Errorf("re-run: %+v %v", again, err)
	}
	pa.revision = 2
	mustApply(t, views, pa, false, creatorcash.OutcomeMonthClosed, 0)

	staffReads(t, a)
}

// staffReads: the staff routes on the October close as points_admin.
func staffReads(t *testing.T, a string) {
	t.Helper()
	h := cashhttp.Staff{Months: creatorcash.NewMonths(pgrepo.New(admin), rates(t)), Log: slog.New(slog.DiscardHandler)}
	r := chi.NewRouter()
	r.Get("/closes", h.Closes)
	r.Get("/closes/{month}", h.Close)
	r.Get("/creators/{user_id}", h.Creator)
	r.Get("/holds", h.Holds)
	get := func(path string, status int, v any) {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &env) != nil || (v != nil && json.Unmarshal(env.Data, v) != nil) {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
	}
	var closes []struct {
		Month     string `json:"month"`
		FactorNum int64  `json:"factor_num"`
	}
	get("/closes", http.StatusOK, &closes)
	found := false
	for _, c := range closes {
		found = found || (c.Month == "2026-10" && c.FactorNum == 3)
	}
	if !found {
		t.Errorf("closes %+v", closes)
	}
	var detail struct {
		FinalLAK int64 `json:"final_lak"`
		Lines    []struct {
			UserID        string `json:"user_id"`
			FinalLAK      int64  `json:"final_lak"`
			MonthCloseLAK int64  `json:"month_close_lak"`
		} `json:"lines"`
	}
	get("/closes/2026-10", http.StatusOK, &detail)
	if len(detail.Lines) != 2 || detail.Lines[0].UserID != a || detail.Lines[0].FinalLAK != 769_230 || detail.Lines[0].MonthCloseLAK != 769_230-2_500_000 {
		t.Errorf("detail %+v", detail)
	}
	get("/closes/2026-07", http.StatusNotFound, nil)
	get("/closes/2026-7", http.StatusUnprocessableEntity, nil)
	var cv struct {
		Closed            bool   `json:"closed"`
		EstimateLAK       int64  `json:"estimate_lak"`
		EstimateCappedLAK int64  `json:"estimate_capped_lak"`
		FinalLAK          *int64 `json:"final_lak"`
		HeldLAK           *int64 `json:"held_lak"`
		OverCapLAK        *int64 `json:"over_cap_lak"`
		Days              []struct {
			Outcome string `json:"outcome"`
		} `json:"days"`
		Holds []struct {
			State     string `json:"state"`
			AmountLAK int64  `json:"amount_lak"`
		} `json:"holds"`
	}
	get("/creators/"+a+"?month=2026-10", http.StatusOK, &cv)
	if !cv.Closed || cv.EstimateLAK != 2_500_000 || cv.EstimateCappedLAK != 2_000_000 || cv.FinalLAK == nil || *cv.FinalLAK != 769_230 ||
		*cv.HeldLAK != 430_770 || *cv.OverCapLAK != 500_000 || len(cv.Days) != 1 || len(cv.Holds) != 1 || cv.Holds[0].State != "open" {
		t.Errorf("creator %+v", cv)
	}
	get("/creators/"+a+"?month=bad", http.StatusUnprocessableEntity, nil)
	var holds []struct {
		UserID string `json:"user_id"`
	}
	get("/holds?state=open", http.StatusOK, &holds)
	if len(holds) < 2 {
		t.Errorf("holds %+v", holds)
	}
	get("/holds?state=done", http.StatusUnprocessableEntity, nil)
}

// TestCreatorCashTablesAppendOnly: on a row of each table, seeded here so a row trigger has a row to
// fire on, UPDATE, DELETE and TRUNCATE are refused for the owner (trigger, 23001) and points_app has
// no UPDATE or DELETE grant (42501).
func TestCreatorCashTablesAppendOnly(t *testing.T) {
	ctx := context.Background()
	post, user := id(t, "p"), id(t, "u")
	mustApply(t, creatorcash.NewViews(rates(t)), count{post: post, user: user, metric: creatorcash.MetricReel, earnDay: "2027-01-05", posted: "2027-01-02T04:10:00Z", quantity: 1, revision: 1},
		false, creatorcash.OutcomeNotEligible, 0)
	closeRow(t, "2025-04-01")
	entry := scalar[int64](t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, period_month, created_by, created_at)
		VALUES ($1, 'month_close', 0, 'month_close:' || $1 || ':2025-04', '2025-04-01', 'creatorclose', now()) RETURNING id`, user)
	if _, err := owner.Exec(ctx, `INSERT INTO creator_month_lines (period_month, user_id, full_lak, capped_lak, cut_lak, held_lak, final_lak, estimate_lak,
		month_close_entry_id, created_at) VALUES ('2025-04-01', $1, 1, 1, 1, 1, 0, 1, $2, now())`, user, entry); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO creator_budget_holds (period_month, user_id, amount_lak, created_at) VALUES ('2025-04-01', $1, 1, now())`, user); err != nil {
		t.Fatal(err)
	}
	refused := func(pool *pgxpool.Pool, code, q string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, q, args...)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != code {
			t.Errorf("%s %v: %v, want %s", q, args, err, code)
		}
	}
	for _, row := range []struct {
		table, column, key string
		value              any
	}{
		{"creator_posts", "created_at", "post_id", post},
		{"creator_post_days", "created_at", "post_id", post},
		{"creator_view_counts", "created_at", "post_id", post},
		{"creator_month_closes", "started_at", "period_month", "2025-04-01"},
		{"creator_month_lines", "created_at", "user_id", user},
		{"creator_budget_holds", "created_at", "user_id", user},
	} {
		for _, q := range []string{"UPDATE %[1]s SET %[2]s = %[2]s WHERE %[3]s = $1", "DELETE FROM %[1]s WHERE %[3]s = $1"} {
			q = fmt.Sprintf(q, row.table, row.column, row.key)
			refused(owner, "23001", q, row.value)
			refused(app, "42501", q, row.value)
		}
		refused(owner, "23001", "TRUNCATE "+row.table+" CASCADE")
	}
}

// TestGuaranteeLinesGuard: as the owner, so no grant refuses first, the 00068 trigger refuses DELETE,
// TRUNCATE, a decision that also changes an amount or key, and any change to a line that is not
// pending; a pending line takes one decision, approved or excluded.
func TestGuaranteeLinesGuard(t *testing.T) {
	ctx := context.Background()
	closeRow(t, "2025-06-01")
	paid, dropped, enough := id(t, "paid"), id(t, "dropped"), id(t, "enough")
	for _, l := range []struct {
		user, outcome string
		earned        int64
		topup         any
	}{{paid, "pending", 300_000, 700_000}, {dropped, "pending", 300_000, 700_000}, {enough, "earned_enough", 1_200_000, nil}} {
		if _, err := owner.Exec(ctx, `INSERT INTO guarantee_lines (user_id, period_month, posts, earned_lak, guarantee_lak, topup_lak, outcome, created_at)
			VALUES ($1, '2025-06-01', 20, $2, 1000000, $3, $4, now())`, l.user, l.earned, l.topup, l.outcome); err != nil {
			t.Fatal(err)
		}
	}
	topup := func(user string) int64 {
		return scalar[int64](t, `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, approval_id, period_month, reason, created_by, created_at)
			VALUES ($1, 'guarantee_topup', 700000, 'guarantee_topup:' || $1 || ':2025-06', 'guarantee_topup:' || $1 || ':2025-06', '2025-06-01',
			'Founding guarantee top-up', 'staff-a', now()) RETURNING id`, user)
	}
	refused := func(q string, args ...any) {
		t.Helper()
		_, err := owner.Exec(ctx, q, args...)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "23001" {
			t.Errorf("%s %v: %v, want restrict_violation 23001", q, args, err)
		}
	}
	const (
		approve = `UPDATE guarantee_lines SET outcome = 'approved', entry_id = $2, decided_by = 'staff-b', decided_at = now()`
		exclude = `UPDATE guarantee_lines SET outcome = 'excluded', decided_by = 'staff-b', decided_at = now(), reason = 'Posts were reposts'`
	)
	paidEntry := topup(paid)

	refused(`DELETE FROM guarantee_lines WHERE user_id = $1`, paid)
	refused(`TRUNCATE guarantee_lines`)
	refused(`UPDATE guarantee_lines SET created_at = created_at WHERE user_id = $1`, paid)
	refused(`UPDATE guarantee_lines SET outcome = 'earned_enough', topup_lak = NULL WHERE user_id = $1`, paid)
	for _, change := range []string{"user_id = user_id || '-x'", "period_month = '2025-07-01'", "posts = posts + 1", "earned_lak = earned_lak - 1",
		"guarantee_lak = guarantee_lak + 1", "topup_lak = topup_lak + 1", "created_at = created_at - interval '1 day'"} {
		refused(approve+", "+change+" WHERE user_id = $1", paid, paidEntry)
		refused(exclude+", "+change+" WHERE user_id = $1", dropped)
	}

	if _, err := owner.Exec(ctx, approve+" WHERE user_id = $1", paid, paidEntry); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, exclude+" WHERE user_id = $1", dropped); err != nil {
		t.Fatal(err)
	}

	refused(`UPDATE guarantee_lines SET outcome = 'excluded', entry_id = NULL, reason = 'Approved by mistake' WHERE user_id = $1`, paid)
	refused(`UPDATE guarantee_lines SET decided_by = 'staff-c' WHERE user_id = $1`, paid)
	refused(`UPDATE guarantee_lines SET outcome = 'approved', entry_id = $2, reason = NULL WHERE user_id = $1`, dropped, topup(dropped))
	refused(`UPDATE guarantee_lines SET reason = 'Another reason' WHERE user_id = $1`, dropped)
	refused(`UPDATE guarantee_lines SET created_at = created_at WHERE user_id = $1`, enough)

	for user, want := range map[string]string{
		paid:    fmt.Sprintf("approved 20 300000 1000000 700000 %d staff-b ", paidEntry),
		dropped: "excluded 20 300000 1000000 700000  staff-b Posts were reposts",
		enough:  "earned_enough 20 1200000 1000000    ",
	} {
		got := scalar[string](t, `SELECT format('%s %s %s %s %s %s %s %s', outcome, posts, earned_lak, guarantee_lak, topup_lak, entry_id, decided_by, reason)
			FROM guarantee_lines WHERE user_id = $1 AND period_month = '2025-06-01'`, user)
		if got != want {
			t.Errorf("%s: line %q, want %q", user, got, want)
		}
	}
}
