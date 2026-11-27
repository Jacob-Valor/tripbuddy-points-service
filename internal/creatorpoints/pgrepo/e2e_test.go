package pgrepo_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/api"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorpoints"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorpoints/pgrepo"
	killswitchpg "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

const jwtSecret = "creator-jwt-secret-0123456789abcdef01" //nolint:gosec // test fixture

// now is Monday 2026-11-23 12:00 UTC; every entry is placed relative to it.
var now = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

var (
	owner, app *pgxpool.Pool // schema owner (seeding), points_app (what the API runs as)
	handler    http.Handler
	users      atomic.Int64
	ticks      atomic.Int64
)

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
		if _, err := conn.ExecContext(ctx, `ALTER ROLE points_app PASSWORD 'points_app'`); err != nil {
			return err
		}
		if owner, err = pgxpool.New(ctx, dsn); err != nil {
			return err
		}
		cfg, err := pgutil.API(12).Config(testpg.WithUser(dsn, "points_app", "points_app"))
		if err != nil {
			return err
		}
		if app, err = pgxpool.NewWithConfig(ctx, cfg); err != nil {
			return err
		}
		ks := killswitchpg.New(app)
		svc := creatorpoints.NewService(pgrepo.New(app), ks, creatorpoints.Settings{
			LAKPerPoint: 10, MinCashOutPoints: 5000, PayoutDaysMin: 1, PayoutDaysMax: 3,
			ViewPointsPer1000: 100, ClickPoints: 2, MinWatchSeconds: 10,
		}, clock, uuid.NewString)
		handler = api.NewRouter(api.Deps{Creator: svc, Ping: app.Ping, Log: slog.New(slog.DiscardHandler), Tokens: authn.HS256(jwtSecret)})
		return nil
	}))
}

// clock is now plus 1 ms per call, so two requests never share a timestamp.
func clock() time.Time { return now.Add(time.Duration(ticks.Add(1)) * time.Millisecond) }

func newUser(t *testing.T) string {
	t.Helper()
	testpg.DSN(t)
	return fmt.Sprintf("creator-%s-%d", strings.NewReplacer("/", "-", " ", "_").Replace(t.Name()), users.Add(1))
}

func exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := owner.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// earn inserts one earn entry created createdAgo before now; availableIn is when it clears the check.
func earn(t *testing.T, user, source, post string, points, count int, createdAgo, availableIn time.Duration) {
	t.Helper()
	exec(t, `INSERT INTO creator_point_entries (user_id, points, kind, source, post_id, count, rule_key, available_at, created_at)
	         VALUES ($1, $2, 'earn', $3, NULLIF($4, ''), $5, $6, $7, $8)`,
		user, points, source, post, count, uuid.NewString(), now.Add(availableIn), now.Add(-createdAgo))
}

const dayD = 24 * time.Hour

func account(t *testing.T, user string, verified bool) string {
	t.Helper()
	var id string
	err := owner.QueryRow(context.Background(), `INSERT INTO creator_payout_accounts (user_id, bank_name, account_name, last4, verified)
	  VALUES ($1, 'BCEL One', 'Somchai Vong', '1234', $2) RETURNING id`, user, verified).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func token(t *testing.T, user, typ string) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": user, "type": typ, "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(jwtSecret))
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func call(t *testing.T, user, method, path string, body any) (int, []byte) {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(method, "/api/v1/creator/points"+path, rd)
	if user != "" {
		r.Header.Set("Authorization", "Bearer "+token(t, user, authn.TypeAccess))
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w.Code, w.Body.Bytes()
}

func get[T any](t *testing.T, user, path string) T {
	t.Helper()
	code, body := call(t, user, http.MethodGet, path, nil)
	var v T
	if code != http.StatusOK || json.Unmarshal(body, &v) != nil {
		t.Fatalf("GET %s: %d %s", path, code, body)
	}
	return v
}

func errCode(t *testing.T, body []byte) string {
	t.Helper()
	var e struct{ Error struct{ Code string } }
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("not an error envelope: %s", body)
	}
	return e.Error.Code
}

type cashBody struct {
	Points         int    `json:"points"`
	AccountID      string `json:"accountId"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func available(t *testing.T, user string) int64 {
	t.Helper()
	return get[creatorpoints.Overview](t, user, "/overview").AvailablePoints
}

func debits(t *testing.T, user string) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(context.Background(), `SELECT count(*) FROM creator_point_entries WHERE user_id = $1 AND kind = 'cash_out'`, user).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seedOverview: 100+20+40 available, 56 pending, 30 activity, 108 in October.
func seedOverview(t *testing.T, u string) {
	earn(t, u, "views", "p1", 100, 1000, 10*dayD, -3*dayD)  // Nov 13, available
	earn(t, u, "clicks", "p1", 20, 10, 9*dayD, -2*dayD)     // Nov 14, available
	earn(t, u, "views", "p1", 40, 400, 8*dayD, -1*dayD)     // Nov 15, available
	earn(t, u, "views", "p2", 50, 500, 2*dayD, 5*dayD)      // Nov 21, pending
	earn(t, u, "clicks", "p2", 6, 3, 1*dayD, 6*dayD)        // Nov 22, pending
	earn(t, u, "activity", "", 30, 0, 1*dayD, 0)            // Nov 22, activity: never cashable
	earn(t, u, "views", "p1", 108, 1080, 30*dayD, -23*dayD) // Oct 24, available
}

func TestOverviewAvailablePendingActivity(t *testing.T) {
	u := newUser(t)
	seedOverview(t, u)
	o := get[creatorpoints.Overview](t, u, "/overview?range=7d")
	if o.AvailablePoints != 268 || o.PendingPoints != 56 || o.ActivityPoints != 30 {
		t.Errorf("available/pending/activity = %d/%d/%d, want 268/56/30", o.AvailablePoints, o.PendingPoints, o.ActivityPoints)
	}
	if o.LAKPerPoint != 10 || o.MinCashOutPoints != 5000 || o.PayoutDays != (creatorpoints.PayoutDays{Min: 1, Max: 3}) {
		t.Errorf("settings = %+v", o)
	}
	if len(o.Daily) != 7 || o.Daily[0].Day != "2026-11-17" || o.Daily[6].Day != "2026-11-23" {
		t.Fatalf("daily = %+v", o.Daily)
	}
	if o.Daily[4] != (creatorpoints.DailyPoints{Day: "2026-11-21", ViewPoints: 50}) || o.Daily[5] != (creatorpoints.DailyPoints{Day: "2026-11-22", ClickPoints: 6}) || o.Daily[6].ViewPoints != 0 {
		t.Errorf("daily = %+v", o.Daily)
	}
}

func TestOverviewRangeTotalsAndDeltas(t *testing.T) {
	u := newUser(t)
	seedOverview(t, u)
	ptr := func(v float64) *float64 { return &v }
	cases := []struct {
		rng        string
		earned     int64
		views      creatorpoints.Source
		clicks     creatorpoints.Source
		changePct  *float64
		comparedTo string
		clickRate  float64
	}{
		// This week: 56 earned; the week before: 100+20+40 = 160 → -65%.
		{"7d", 56, creatorpoints.Source{Points: 50, Count: 500, Rate: 100}, creatorpoints.Source{Points: 6, Count: 3, Rate: 2}, ptr(-65), "Nov 10–Nov 16", 0.006},
		// November so far: 216; October: 108 → +100%.
		{"month", 216, creatorpoints.Source{Points: 190, Count: 1900, Rate: 100}, creatorpoints.Source{Points: 26, Count: 13, Rate: 2}, ptr(100), "Oct", 0.0068},
		{"all", 324, creatorpoints.Source{Points: 298, Count: 2980, Rate: 100}, creatorpoints.Source{Points: 26, Count: 13, Rate: 2}, nil, "", 0.0044},
	}
	for _, c := range cases {
		r := get[creatorpoints.Overview](t, u, "/overview?range="+c.rng).Range
		if r.EarnedPoints != c.earned || r.Views != c.views || r.Clicks != c.clicks || r.ClickRate != c.clickRate {
			t.Errorf("%s: %+v", c.rng, r)
		}
		if (r.EarnedChangePct == nil) != (c.changePct == nil) || (c.changePct != nil && *r.EarnedChangePct != *c.changePct) {
			t.Errorf("%s: earnedChangePct = %v, want %v", c.rng, r.EarnedChangePct, c.changePct)
		}
		if (r.ComparedTo == nil) != (c.comparedTo == "") || (r.ComparedTo != nil && *r.ComparedTo != c.comparedTo) {
			t.Errorf("%s: comparedTo = %v, want %q", c.rng, r.ComparedTo, c.comparedTo)
		}
		if r.CountedViews.Value != c.views.Count || r.ClicksToPlaces.Value != c.clicks.Count || r.NewFollowers != (creatorpoints.Delta{}) {
			t.Errorf("%s: deltas %+v %+v %+v", c.rng, r.CountedViews, r.ClicksToPlaces, r.NewFollowers)
		}
	}
	// No history at all: zeros, no percentages, a zero-filled week.
	empty := get[creatorpoints.Overview](t, newUser(t), "/overview")
	if empty.AvailablePoints != 0 || empty.Range.EarnedChangePct != nil || empty.Range.ComparedTo != nil || len(empty.Daily) != 7 {
		t.Errorf("empty overview = %+v", empty)
	}
	if code, body := call(t, u, http.MethodGet, "/overview?range=year", nil); code != http.StatusUnprocessableEntity || errCode(t, body) != "VALIDATION_ERROR" {
		t.Errorf("bad range: %d %s", code, body)
	}
}

func TestCashOutRefusals(t *testing.T) {
	u := newUser(t)
	earn(t, u, "views", "p1", 6000, 60000, 20*dayD, -13*dayD)
	earn(t, u, "views", "p1", 9000, 90000, 2*dayD, 5*dayD) // pending
	earn(t, u, "activity", "", 9000, 0, 2*dayD, 0)         // activity
	acct := account(t, u, true)
	cases := []struct {
		name, code string
		status     int
		body       cashBody
	}{
		{"below minimum", "BELOW_MINIMUM", 422, cashBody{4999, acct, "k1"}},
		{"pending and activity are not spendable", "INSUFFICIENT_POINTS", 422, cashBody{6001, acct, "k2"}},
		{"someone else's account", "NO_PAYOUT_ACCOUNT", 422, cashBody{5000, uuid.NewString(), "k3"}},
		{"no key", "VALIDATION_ERROR", 422, cashBody{5000, acct, ""}},
	}
	for _, c := range cases {
		code, body := call(t, u, http.MethodPost, "/cash-outs", c.body)
		if code != c.status || errCode(t, body) != c.code {
			t.Errorf("%s: %d %s, want %d %s", c.name, code, body, c.status, c.code)
		}
	}
	noAcct := newUser(t)
	earn(t, noAcct, "views", "p1", 6000, 60000, 20*dayD, -13*dayD)
	unverified := newUser(t)
	earn(t, unverified, "views", "p1", 6000, 60000, 20*dayD, -13*dayD)
	pending := account(t, unverified, false)
	for name, c := range map[string]struct {
		user string
		body cashBody
	}{"no account": {noAcct, cashBody{5000, acct, "k"}}, "unverified account": {unverified, cashBody{5000, pending, "k"}}} {
		code, body := call(t, c.user, http.MethodPost, "/cash-outs", c.body)
		if code != 422 || errCode(t, body) != "NO_PAYOUT_ACCOUNT" {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if code, body := call(t, u, http.MethodPost, "/cash-outs", map[string]string{"accountId": acct, "idempotencyKey": "k"}); code != 422 || errCode(t, body) != "VALIDATION_ERROR" {
		t.Errorf("missing points: %d %s", code, body)
	}
	if n := debits(t, u) + debits(t, noAcct) + debits(t, unverified); n != 0 {
		t.Errorf("refused requests left %d debits", n)
	}
	if got := get[struct{ Account *creatorpoints.Account }](t, noAcct, "/payout-account"); got.Account != nil {
		t.Errorf("payout-account without one = %+v, want null", got.Account)
	}
}

func TestCashOutIdempotentReplay(t *testing.T) {
	u, other := newUser(t), newUser(t)
	earn(t, u, "views", "p1", 12000, 120000, 20*dayD, -13*dayD)
	acct := account(t, u, true)
	pa := get[struct{ Account *creatorpoints.Account }](t, u, "/payout-account").Account
	if pa == nil || *pa != (creatorpoints.Account{ID: acct, BankName: "BCEL One", AccountName: "Somchai Vong", Last4: "1234"}) {
		t.Fatalf("payout account = %+v", pa)
	}

	body := cashBody{5000, acct, "key-1"}
	code, raw := call(t, u, http.MethodPost, "/cash-outs", body)
	var first creatorpoints.CashOut
	if code != http.StatusCreated || json.Unmarshal(raw, &first) != nil {
		t.Fatalf("first: %d %s", code, raw)
	}
	if first.Points != 5000 || first.LAK != 50000 || first.RemainingPoints != 7000 || first.Status != "requested" || first.CheckWithinDays != 3 || first.Account.Last4 != "1234" {
		t.Errorf("first = %+v", first)
	}
	// A repeat, even with another amount, is the first request: 200, same id, no second debit.
	body.Points = 6000
	code, raw = call(t, u, http.MethodPost, "/cash-outs", body)
	var again creatorpoints.CashOut
	if code != http.StatusOK || json.Unmarshal(raw, &again) != nil || again != first {
		t.Fatalf("replay: %d %s", code, raw)
	}
	if n, av := debits(t, u), available(t, u); n != 1 || av != 7000 {
		t.Errorf("after replay: %d debits, available %d; want 1 and 7000", n, av)
	}
	// A new key is a new request.
	code, _ = call(t, u, http.MethodPost, "/cash-outs", cashBody{5000, acct, "key-2"})
	if code != http.StatusCreated || available(t, u) != 2000 {
		t.Errorf("second request: %d, available %d", code, available(t, u))
	}

	list := get[struct{ Items []creatorpoints.CashOut }](t, u, "/cash-outs").Items
	if len(list) != 2 || list[0].ID == first.ID || list[1].ID != first.ID {
		t.Errorf("list (newest first) = %+v", list)
	}
	if got := get[creatorpoints.CashOut](t, u, "/cash-outs/"+first.ID); got != first {
		t.Errorf("get = %+v", got)
	}
	// Another creator sees none of it.
	if got := get[struct{ Items []creatorpoints.CashOut }](t, other, "/cash-outs").Items; len(got) != 0 {
		t.Errorf("other user's list = %+v", got)
	}
	if code, body := call(t, other, http.MethodGet, "/cash-outs/"+first.ID, nil); code != http.StatusNotFound || errCode(t, body) != "CASH_OUT_NOT_FOUND" {
		t.Errorf("other user's cash-out: %d %s", code, body)
	}
	// The same key by another creator is that creator's own request.
	earn(t, other, "views", "p9", 5000, 50000, 20*dayD, -13*dayD)
	if code, body := call(t, other, http.MethodPost, "/cash-outs", cashBody{5000, account(t, other, true), "key-1"}); code != http.StatusCreated {
		t.Errorf("same key, other user: %d %s", code, body)
	}
}

func TestCashOutConcurrentNeverOverspends(t *testing.T) {
	t.Run("distinct keys", func(t *testing.T) {
		u := newUser(t)
		earn(t, u, "views", "p1", 12000, 120000, 20*dayD, -13*dayD) // room for two
		acct := account(t, u, true)
		codes := race(20, func(i int) int {
			code, _ := call(t, u, http.MethodPost, "/cash-outs", cashBody{5000, acct, fmt.Sprintf("k%d", i)})
			return code
		})
		if codes[http.StatusCreated] != 2 || codes[http.StatusUnprocessableEntity] != 18 {
			t.Errorf("codes = %v, want 2x201 and 18x422", codes)
		}
		if av := available(t, u); av != 2000 || debits(t, u) != 2 {
			t.Errorf("available %d after %d debits, want 2000 after 2", av, debits(t, u))
		}
	})
	t.Run("same key", func(t *testing.T) {
		u := newUser(t)
		earn(t, u, "views", "p1", 20000, 200000, 20*dayD, -13*dayD)
		acct := account(t, u, true)
		codes := race(20, func(int) int {
			code, _ := call(t, u, http.MethodPost, "/cash-outs", cashBody{5000, acct, "double-tap"})
			return code
		})
		if codes[http.StatusCreated] != 1 || codes[http.StatusOK] != 19 {
			t.Errorf("codes = %v, want 1x201 and 19x200", codes)
		}
		if av := available(t, u); av != 15000 || debits(t, u) != 1 {
			t.Errorf("available %d after %d debits, want 15000 after 1", av, debits(t, u))
		}
	})
}

func race(n int, f func(i int) int) map[int]int {
	var mu sync.Mutex
	codes := map[int]int{}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			c := f(i)
			mu.Lock()
			codes[c]++
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()
	return codes
}

func TestCashOutPausedBySwitch(t *testing.T) {
	u := newUser(t)
	earn(t, u, "views", "p1", 6000, 60000, 20*dayD, -13*dayD)
	acct := account(t, u, true)
	exec(t, `INSERT INTO kill_switches (key, off, reason, changed_by) VALUES ('payout.all', true, 'finance pause', 'test')
	         ON CONFLICT (key) DO UPDATE SET off = true`)
	t.Cleanup(func() { exec(t, `UPDATE kill_switches SET off = false WHERE key = 'payout.all'`) })

	code, body := call(t, u, http.MethodPost, "/cash-outs", cashBody{5000, acct, "paused"})
	if code != http.StatusServiceUnavailable || errCode(t, body) != "CASH_OUT_PAUSED" || debits(t, u) != 0 {
		t.Fatalf("paused: %d %s, %d debits", code, body, debits(t, u))
	}
	if _, ok := get[creatorpoints.Overview](t, u, "/overview"), true; !ok { // reads stay open
		t.Fatal("overview")
	}
	exec(t, `UPDATE kill_switches SET off = false WHERE key = 'payout.all'`)
	if code, body := call(t, u, http.MethodPost, "/cash-outs", cashBody{5000, acct, "paused"}); code != http.StatusCreated {
		t.Fatalf("after resume: %d %s", code, body)
	}
}

func TestCreatorRoutesNeedAnAccessToken(t *testing.T) {
	testpg.DSN(t)
	for _, p := range []struct{ method, path string }{
		{http.MethodGet, "/overview"}, {http.MethodGet, "/posts"}, {http.MethodGet, "/posts/p1/insights"},
		{http.MethodGet, "/payout-account"}, {http.MethodGet, "/cash-outs"}, {http.MethodGet, "/cash-outs/x"}, {http.MethodPost, "/cash-outs"},
	} {
		if code, body := call(t, "", p.method, p.path, nil); code != http.StatusUnauthorized || errCode(t, body) != "AUTHENTICATION_ERROR" {
			t.Errorf("%s %s without a token: %d %s", p.method, p.path, code, body)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/creator/points/overview", nil)
	r.Header.Set("Authorization", "Bearer "+token(t, "u", "refresh"))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || errCode(t, w.Body.Bytes()) != "AUTH_INVALID_TOKEN_TYPE" {
		t.Errorf("refresh token: %d %s", w.Code, w.Body)
	}
}

func TestPostsAndInsights(t *testing.T) {
	u := newUser(t)
	earn(t, u, "views", "p1", 100, 1000, 3*dayD, 4*dayD) // pending
	earn(t, u, "views", "p1", 40, 400, 2*dayD, 5*dayD)   // pending
	earn(t, u, "clicks", "p1", 8, 4, 2*dayD, 5*dayD)
	earn(t, u, "views", "p2", 10, 100, 2*dayD, 5*dayD)
	earn(t, u, "clicks", "p2", 60, 30, 1*dayD, 6*dayD)
	earn(t, u, "views", "old", 500, 5000, 40*dayD, -33*dayD) // outside 7d
	earn(t, newUser(t), "views", "p1", 999, 9990, 1*dayD, 0) // another creator's post p1

	byPoints := get[creatorpoints.PostsResponse](t, u, "/posts?sort=points&range=7d")
	if byPoints.Total != 2 || len(byPoints.Items) != 2 {
		t.Fatalf("posts = %+v", byPoints)
	}
	want := []creatorpoints.PostPoints{
		{PostID: "p1", Kind: "post", Views: 1400, Clicks: 4, Points: 148},
		{PostID: "p2", Kind: "post", Views: 100, Clicks: 30, Points: 70},
	}
	if byPoints.Items[0] != want[0] || byPoints.Items[1] != want[1] {
		t.Errorf("by points = %+v", byPoints.Items)
	}
	if first := get[creatorpoints.PostsResponse](t, u, "/posts?sort=clicks&range=7d").Items[0].PostID; first != "p2" {
		t.Errorf("by clicks first = %s, want p2", first)
	}
	if all := get[creatorpoints.PostsResponse](t, u, "/posts?sort=views&range=all"); all.Total != 3 || all.Items[0].PostID != "old" {
		t.Errorf("all by views = %+v", all)
	}
	if code, body := call(t, u, http.MethodGet, "/posts?sort=likes", nil); code != 422 || errCode(t, body) != "VALIDATION_ERROR" {
		t.Errorf("bad sort: %d %s", code, body)
	}

	in := get[creatorpoints.ReelInsights](t, u, "/posts/p1/insights")
	if in.Points != 148 || in.PendingPoints != 148 || in.Views != (creatorpoints.Source{Points: 140, Count: 1400, Rate: 100}) ||
		in.Clicks != (creatorpoints.Source{Points: 8, Count: 4, Rate: 2}) || in.CountedViews != 1400 || in.LAKPerPoint != 10 || in.MinWatchSeconds != 10 {
		t.Errorf("insights = %+v", in)
	}
	if !in.PostedAt.Equal(now.Add(-3 * dayD)) { // no post_decisions row: the first entry
		t.Errorf("postedAt = %v", in.PostedAt)
	}
	if len(in.DailyViews) != 14 || in.DailyViews[0].Views != 1000 || in.DailyViews[1].Views != 400 || in.DailyViews[2].Views != 0 {
		t.Errorf("dailyViews = %+v", in.DailyViews)
	}
	if in.ClickRate != 0.0029 || in.AverageClickRate != 0.0052 { // 4/1400; every post of the creator: 34/6500
		t.Errorf("clickRate %v avg %v", in.ClickRate, in.AverageClickRate)
	}
	// What the platform has not sent yet is empty, never made up.
	if in.NotCountedViews != 0 || in.NotCounted != (creatorpoints.NotCounted{}) || in.AvgWatchSeconds != 0 || in.CompletionRate != 0 ||
		in.Audience != (creatorpoints.Audience{}) || in.ClicksWentTo == nil || len(in.ClicksWentTo) != 0 || in.ViewSources == nil || len(in.ViewSources) != 0 ||
		in.Title != "" || in.ThumbnailURL != nil || in.DurationSeconds != nil || in.PlaceName != nil {
		t.Errorf("empty fields not empty: %+v", in)
	}
	if code, body := call(t, newUser(t), http.MethodGet, "/posts/p1/insights", nil); code != http.StatusNotFound || errCode(t, body) != "POST_NOT_FOUND" {
		t.Errorf("another creator's post: %d %s", code, body)
	}
}

// TestRuntimeRoleOnlyAppends: points_app can read and append but never rewrite creator money.
func TestRuntimeRoleOnlyAppends(t *testing.T) {
	u := newUser(t)
	earn(t, u, "views", "p1", 10, 100, dayD, 0)
	acct := account(t, u, true)
	for _, q := range []string{
		`UPDATE creator_point_entries SET points = 1`, `DELETE FROM creator_point_entries`,
		`UPDATE creator_cash_outs SET status = 'paid'`, `DELETE FROM creator_cash_outs`,
		`INSERT INTO creator_payout_accounts (user_id, bank_name, account_name, last4, verified) VALUES ('x', 'b', 'n', '1111', true)`,
		`UPDATE creator_payout_accounts SET verified = true`,
	} {
		if _, err := app.Exec(context.Background(), q); err == nil {
			t.Errorf("points_app ran %q", q)
		}
	}
	if _, err := owner.Exec(context.Background(), `UPDATE creator_point_entries SET points = 1 WHERE user_id = $1`, u); err == nil {
		t.Error("the append-only trigger let the owner rewrite an entry")
	}
	if _, err := owner.Exec(context.Background(), `INSERT INTO creator_point_entries (user_id, points, kind, source, rule_key, available_at) VALUES ($1, 5, 'cash_out', 'cash_out', $2, now())`, u, uuid.NewString()); err == nil {
		t.Error("a positive cash_out entry passed the shape CHECK")
	}
	_ = acct
}
