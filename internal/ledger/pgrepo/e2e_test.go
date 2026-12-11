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
	"strings"
	"testing"
	"time"

	ledgerhttp "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/handler"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/authtest"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/pgnonces"
	creatorpg "github.com/paperplanehq/tripbuddy-points-service/internal/creator/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	creatorcashpg "github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	killswitchpg "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	payoutpg "github.com/paperplanehq/tripbuddy-points-service/internal/payout/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
	"github.com/paperplanehq/tripbuddy-points-service/internal/server/public"
)

// Test-only keys.
const (
	e2eJWTSecret    = "e2e-jwt-secret-0123456789abcdef01234" //nolint:gosec // test fixture
	e2eEventsSecret = "e2e-events-secret-0123456789abcdef01" //nolint:gosec // test fixture
	e2eAdminSecret  = "e2e-admin-secret-0123456789abcdef012" //nolint:gosec // test fixture
)

// switches is the kill switch repo the ledger reads, as cmd/api wires it.
func switches(p *pgxpool.Pool) *killswitchpg.Repo { return killswitchpg.New(p) }

// e2eLaunchDay is CREATOR_LAUNCH_DAY in these tests: before every test's Founding window.
var e2eLaunchDay = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

// e2eRates are the default creator cash rates (Business:241-242).
var e2eRates = func() creatorcash.Rates {
	r, err := creatorcash.NewRates(creatorcash.RateSettings{ReelRatePer1000: "5000", ReelFloorPer1000: "3000", PhotoRate: "1.25", PhotoFloor: "0.75", MonthlyCap: 2_000_000})
	if err != nil {
		panic(err)
	}
	return r
}()

// e2eBanHoldDays is CREATOR_BAN_HOLD_DAYS in these tests (the default).
const e2eBanHoldDays = 90

// banHolds is cmd/api's ban port: user.banned and user.unbanned reach internal/payout's holds.
func banHolds(t pgx.Tx) ledger.BanHolds { return payoutpg.BanHoldsIn(t, e2eBanHoldDays) }

// router is cmd/api's router: creator events reach internal/creator and internal/creatorcash, and
// user status events internal/payout, through the ledger's ports.
func router(p *pgxpool.Pool) http.Handler {
	ks := switches(p)
	creators := func(t pgx.Tx) ledger.CreatorEvents { return creatorpg.EventsIn(t, e2eLaunchDay, earn.Lao) }
	views := creatorcash.NewViews(e2eRates)
	cash := func(t pgx.Tx) ledger.CreatorCashEvents { return creatorcashpg.EventsIn(t, views) }
	repo := pgrepo.New(p).WithCreators(creators).WithCreatorCash(cash).WithBanHolds(banHolds)
	svc := ledger.NewService(repo, ks, earn.Default, nil)
	return public.NewRouter(public.Deps{
		CreatorCash:  creatorcash.NewMonths(creatorcashpg.New(p), e2eRates),
		Ledger:       svc,
		Vouchers:     ledger.NewVouchers(svc, repo, ks, ledger.DefaultVoucherSettings, nil, nil),
		KillSwitches: killswitch.NewService(ks, nil),
		Ping:         p.Ping,
		Log:          slog.New(slog.DiscardHandler),
		Tokens:       auth.HS256(e2eJWTSecret),
		EventsSecret: e2eEventsSecret,
		AdminSecret:  e2eAdminSecret,
		Nonces:       pgnonces.New(p),
	})
}

type envelope struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func do(t *testing.T, h http.Handler, r *http.Request) (*httptest.ResponseRecorder, envelope) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var env envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
	return w, env
}

func postBody(userID, eventID, postID string, occurred time.Time) string {
	return fmt.Sprintf(`{"event_id":%q,"type":"post.created","occurred_at":%q,"data":`+
		`{"post_id":%q,"user_id":%q,"place_tagged":true,"new_media_count":1,"caption_length":20,"phone_verified":true}}`,
		eventID, occurred.UTC().Format(time.RFC3339), postID, userID)
}

func signedPost(userID, eventID, postID string, occurred time.Time) *http.Request {
	return signedBody(eventID, postBody(userID, eventID, postID, occurred))
}

func signedBody(eventID, body string) *http.Request {
	ts := time.Now().Unix()
	r := httptest.NewRequest(http.MethodPost, "/internal/v1/events", bytes.NewBufferString(body))
	r.Header.Set(ledgerhttp.HeaderEventID, eventID)
	authtest.SignRequest(r, e2eEventsSecret, ts, []byte(body))
	return r
}

func walletGet(t *testing.T, userID string) *http.Request {
	t.Helper()
	return userGet(t, userID, "/api/v1/buddy-points/wallet")
}

// userGet is an app call with userID's access token.
func userGet(t *testing.T, userID, path string) *http.Request {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": userID, "type": auth.TypeAccess, "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(e2eJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	return r
}

// TestHTTPEventToWallet: signed HTTP event → real service → Postgres → JWT wallet read.
func TestHTTPEventToWallet(t *testing.T) {
	requireDB(t)
	u := user(t)
	h := router(pool)
	at := time.Now().Add(-time.Minute)

	w, env := do(t, h, signedPost(u, u+":e1", "p1", at))
	var res ledger.EventResult
	if err := json.Unmarshal(env.Data, &res); err != nil || w.Code != http.StatusOK || !env.Success {
		t.Fatalf("event: %d %s (%v)", w.Code, w.Body, err)
	}
	if res.Outcome != earn.OutcomeAwarded || res.Amount != 10 {
		t.Fatalf("event result = %+v", res)
	}

	w, env = do(t, h, signedPost(u, u+":e1", "p1", at))
	if err := json.Unmarshal(env.Data, &res); err != nil || w.Code != http.StatusOK || !res.Duplicate {
		t.Fatalf("redelivery: %d %s", w.Code, w.Body)
	}

	w, env = do(t, h, walletGet(t, u))
	var view ledger.WalletView
	if err := json.Unmarshal(env.Data, &view); err != nil || w.Code != http.StatusOK {
		t.Fatalf("wallet: %d %s (%v)", w.Code, w.Body, err)
	}
	if view.Balance != 10 || view.Locked != 10 || view.Spendable != 0 || view.LastActivityAt == nil {
		t.Errorf("wallet = %+v, want 10/10/0", view)
	}
}

// TestHTTPBusyWalletReturns503: a wallet row held past lock_timeout answers 503 SERVICE_BUSY, writes nothing,
// and the relay's retry succeeds once the lock is released.
func TestHTTPBusyWalletReturns503(t *testing.T) {
	requireDB(t)
	u := user(t)
	ctx := context.Background()
	cfg, err := pgutil.API(4).Config(adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "200ms"
	fast, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer fast.Close()

	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `INSERT INTO wallets (user_id) VALUES ($1)`, u); err != nil {
		t.Fatal(err)
	}

	h := router(fast)
	at := time.Now()
	w, env := do(t, h, signedPost(u, u+":e1", "p1", at))
	if w.Code != http.StatusServiceUnavailable || env.Error.Code != "SERVICE_BUSY" || w.Header().Get("Retry-After") == "" {
		t.Fatalf("busy: %d %s", w.Code, w.Body)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, `SELECT count(*) FROM inbound_events WHERE event_id = $1`, u+":e1"); n != 0 {
		t.Errorf("busy request left %d inbound_events rows", n)
	}
	if w, _ := do(t, h, signedPost(u, u+":e1", "p1", at)); w.Code != http.StatusOK {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
}

// applyRoles runs db/roles.sql as the owner (what `migrate roles` does) and sets a test password.
func applyRoles(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	conn, err := sql.Open("pgx", adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := db.ApplyRoles(ctx, conn); err != nil {
		t.Fatalf("roles.sql: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `ALTER ROLE points_app PASSWORD 'points_app'`); err != nil {
		t.Fatal(err)
	}
}

// noAccessTables are public tables and views points_app deliberately cannot touch. A new one must be
// granted in db/roles.sql or listed here, or TestEveryTableHasRuntimeGrants fails. The staff
// tables and the ledger picture views (00020) belong to points_admin (cmd/admin) and points_report
// (cmd/report), never to the public API. point_accounts (00021) has no reader until step 3 of intent 0028;
// the issue log, account balances and campaign refunds (00024-00025, intent 0030) are the staff
// API's; campaigns are read by campaign earns (00028, intent 0037).
// period_closes (00026) belongs to points_report (cmd/close, intent 0031). point_accounts is
// granted since 00061 (cmd/payables adds vendor accounts); vendor disputes and
// voucher_refusal_requests (00064, intent 0056) are the staff API's.
var noAccessTables = map[string]bool{"goose_db_version": true, "adjustment_requests": true, "audit_log": true, "report_runs": true,
	"v_points_given_monthly": true, "v_end_totals_monthly": true, "v_sponsor_statement_monthly": true, "v_wallet_picture": true,
	"issue_log": true, "account_balances": true, "campaign_refunds": true, "period_closes": true, "vendor_disputes": true,
	"voucher_refusal_requests": true, "creator_disputes": true, "creator_payout_batches": true, "creator_payout_exports": true}

// TestEveryTableHasRuntimeGrants: every public table and view is granted to points_app or listed in
// noAccessTables, so a migration that adds one without a grant fails here, not at runtime.
func TestEveryTableHasRuntimeGrants(t *testing.T) {
	requireDB(t)
	applyRoles(t)
	rows, err := pool.Query(context.Background(), `
		SELECT c.relname,
		       has_table_privilege('points_app', c.oid, 'SELECT,INSERT,UPDATE,DELETE') AS granted
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'v', 'm')
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var table string
		var granted bool
		if err := rows.Scan(&table, &granted); err != nil {
			t.Fatal(err)
		}
		seen++
		switch {
		case noAccessTables[table] && granted:
			t.Errorf("%s is in noAccessTables but points_app has privileges on it", table)
		case !noAccessTables[table] && !granted:
			t.Errorf("table %s has no points_app grant: add it to db/roles.sql or to noAccessTables", table)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if seen < 6 {
		t.Fatalf("only %d public tables found", seen)
	}
}

// TestRuntimeRoleCannotRewriteLedger: as points_app (db/roles.sql) the API works, but the ledger
// cannot be changed and its append-only trigger cannot be removed.
func TestRuntimeRoleCannotRewriteLedger(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	applyRoles(t)
	applyRoles(t) // idempotent
	appDSN := testpg.WithUser(adminDSN, "points_app", "points_app")
	cfg, err := pgutil.API(4).Config(appDSN)
	if err != nil {
		t.Fatal(err)
	}
	app, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	u := user(t)
	h := router(app)
	at := time.Now()
	if w, _ := do(t, h, signedPost(u, u+":e1", "p1", at)); w.Code != http.StatusOK {
		t.Fatalf("event as points_app: %d %s", w.Code, w.Body)
	}
	if w, _ := do(t, h, signedPost(u, u+":e1", "p1", at)); w.Code != http.StatusOK {
		t.Fatalf("duplicate as points_app: %d %s", w.Code, w.Body)
	}
	w, env := do(t, h, walletGet(t, u))
	var view ledger.WalletView
	if err := json.Unmarshal(env.Data, &view); err != nil || w.Code != http.StatusOK || view.Balance != 10 {
		t.Fatalf("wallet as points_app: %d %s", w.Code, w.Body)
	}

	for _, stmt := range []string{
		`UPDATE point_entries SET amount = 1000`,
		`DELETE FROM point_entries`,
		`TRUNCATE point_entries`,
		`ALTER TABLE point_entries DISABLE TRIGGER point_entries_no_update_delete`,
		`DROP TRIGGER point_entries_no_update_delete ON point_entries`,
		`ALTER TABLE point_entries DROP CONSTRAINT point_entries_amount_sign_by_type`,
		`UPDATE post_decisions SET qualified = false`,
		`DELETE FROM inbound_events`,
		`CREATE TABLE sneaky (id int)`,
	} {
		if _, err := app.Exec(ctx, stmt); pgCode(err) != "42501" { // insufficient_privilege
			t.Errorf("%s: err = %v, want insufficient_privilege", stmt, err)
		}
	}
}

// TestHTTPRedeliveryReencoded: a relay that re-encodes the same event (key order, whitespace) gets the
// duplicate replay; a changed value under the same event_id is rejected.
func TestHTTPRedeliveryReencoded(t *testing.T) {
	requireDB(t)
	u := user(t)
	h := router(pool)
	at := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	id := u + ":e1"
	first := fmt.Sprintf(`{"event_id":%q,"type":"post.created","occurred_at":%q,"data":{"post_id":"p1","user_id":%q,"place_tagged":true,"new_media_count":1,"caption_length":20,"phone_verified":true}}`, id, at, u)
	reencoded := fmt.Sprintf(`{
	  "data": { "phone_verified": true, "caption_length": 20, "new_media_count": 1, "place_tagged": true, "user_id": %q, "post_id": "p1" },
	  "occurred_at": %q,
	  "type": "post.created",
	  "event_id": %q
	}`, u, at, id)
	changed := strings.Replace(first, `"caption_length":20`, `"caption_length":21`, 1)

	if w, _ := do(t, h, signedBody(id, first)); w.Code != http.StatusOK {
		t.Fatalf("first: %d %s", w.Code, w.Body)
	}
	w, env := do(t, h, signedBody(id, reencoded))
	var res ledger.EventResult
	if err := json.Unmarshal(env.Data, &res); err != nil || w.Code != http.StatusOK || !res.Duplicate || res.Amount != 10 {
		t.Fatalf("re-encoded redelivery: %d %s", w.Code, w.Body)
	}
	if w, env := do(t, h, signedBody(id, changed)); w.Code != http.StatusUnprocessableEntity || env.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("changed payload: %d %s", w.Code, w.Body)
	}
	if n := entries(t, u); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
}

// TestHTTPClientGoneIsNotBusy: a caller that disconnects while the wallet row is locked is logged as 499,
// not answered as 503 SERVICE_BUSY, and nothing is written.
func TestHTTPClientGoneIsNotBusy(t *testing.T) {
	requireDB(t)
	u := user(t)
	ctx := context.Background()
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `INSERT INTO wallets (user_id) VALUES ($1)`, u); err != nil {
		t.Fatal(err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	router(pool).ServeHTTP(w, signedPost(u, u+":e1", "p1", time.Now()).WithContext(reqCtx))
	if w.Code != httpx.StatusClientClosedRequest || w.Body.Len() != 0 {
		t.Fatalf("client gone: %d %q, want 499 with no body", w.Code, w.Body)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, `SELECT count(*) FROM inbound_events WHERE event_id = $1`, u+":e1"); n != 0 {
		t.Errorf("canceled request left %d inbound_events rows", n)
	}

	canceled, cancelNow := context.WithCancel(ctx)
	cancelNow()
	err = pgrepo.New(pool).InTx(canceled, func(ledger.Tx) error { return nil })
	if ae, ok := apperr.As(err); err == nil || (ok && ae.Kind == apperr.Busy) {
		t.Errorf("InTx with a canceled context: err = %v, want a non-busy error", err)
	}
}

// TestReconcileWallets: a consistent database reconciles clean; a corrupted cache is reported.
func TestReconcileWallets(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	dsn := testpg.ScratchDB(t, "reconcile_check")
	if err := migrateUp(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	p, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	repo := pgrepo.New(p)
	svc := ledger.NewService(repo, switches(p), earn.Default, func() time.Time { return t0.Add(time.Hour) })
	for i, u := range []string{"alice", "bob"} {
		for j := range 2 {
			ev, raw := postEvent(u, post{fmt.Sprintf("e%d", j), fmt.Sprintf("p%d-%d", i, j), t0, 0})
			if _, err := svc.HandleEvent(ctx, ev, raw); err != nil {
				t.Fatal(err)
			}
		}
	}
	ev, raw := postEvent("carol", post{"e0", "p0", t0, 5}) // not qualifying: wallet with no entries
	if _, err := svc.HandleEvent(ctx, ev, raw); err != nil {
		t.Fatal(err)
	}
	if sum, err := ledger.Reconcile(ctx, repo); err != nil || !sum.OK() {
		t.Fatalf("consistent db: %+v %v", sum, err)
	}

	// Corrupt as the owner: one balance, one last_activity_at.
	if _, err := p.Exec(ctx, `UPDATE wallets SET balance = balance + 5 WHERE user_id = 'alice'`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exec(ctx, `UPDATE wallets SET last_activity_at = last_activity_at - interval '1 day' WHERE user_id = 'bob'`); err != nil {
		t.Fatal(err)
	}
	sum, err := ledger.Reconcile(ctx, repo)
	if err != nil || len(sum.Mismatches) != 2 || sum.BalanceMismatches != 1 || sum.ActivityMismatches != 1 {
		t.Fatalf("corrupted db: %+v %v", sum, err)
	}
	m := sum.Mismatches
	if m[0].UserID != "alice" || m[0].WalletBalance != 25 || m[0].LedgerBalance != 20 {
		t.Errorf("alice = %+v", m[0])
	}
	if m[1].UserID != "bob" || m[1].WalletBalance != m[1].LedgerBalance || m[1].WalletLastActivityAt.Equal(*m[1].LedgerLastActivityAt) {
		t.Errorf("bob = %+v", m[1])
	}
}
