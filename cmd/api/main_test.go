package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	ledgerhttp "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/handler"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/authtest"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var quiet = slog.New(slog.DiscardHandler)

func testConfig(dsn string) config.Config {
	return config.Config{ //nolint:gosec // test-only secrets
		DatabaseURL:        dsn,
		DBMaxConns:         2,
		JWTSecret:          "cmd-api-jwt-0123456789abcdef0123456789",
		EventsSecret:       "cmd-api-events-0123456789abcdef012345",
		AdminSecret:        "cmd-api-admin-0123456789abcdef0123456",
		Port:               0,
		ShutdownTimeout:    2 * time.Second,
		CreatorRates:       config.CreatorRates{ReelRatePer1000: "5000", ReelFloorPer1000: "3000", PhotoRate: "1.25", PhotoFloor: "0.75", MonthlyCap: 2_000_000},
		CreatorBanHoldDays: 90,
	}
}

// TestNewServerRefusesBadCreatorRates: the rates check runs before anything connects (intent 0042 req. 11).
func TestNewServerRefusesBadCreatorRates(t *testing.T) {
	cfg := testConfig("postgres://points:points@127.0.0.1:1/points?sslmode=disable")
	cfg.CreatorRates.PhotoFloor = "0.70" // floor-to-rate ratio differs from the reel one
	if _, _, err := newServer(context.Background(), cfg, quiet); err == nil || !strings.Contains(err.Error(), "ratio") {
		t.Fatalf("err = %v", err)
	}
}

func migratedDB(t *testing.T) string {
	t.Helper()
	dsn := testpg.ScratchDB(t, "cmd_api")
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	m, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	return dsn
}

func TestNewServerServesHealthz(t *testing.T) {
	srv, pool, err := newServer(context.Background(), testConfig(migratedDB(t)), quiet)
	if err != nil {
		t.Fatal(err)
	}
	if got := pool.Config().MaxConns; got != 2 {
		t.Errorf("MaxConns = %d, want DB_MAX_CONNS", got)
	}
	if got := pool.Config().ConnConfig.RuntimeParams["lock_timeout"]; got != "5s" {
		t.Errorf("lock_timeout = %q", got)
	}
	w := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK || w.Body.String() != "{\"status\":\"ok\"}\n" {
		t.Errorf("healthz = %d %q", w.Code, w.Body)
	}

	pool.Close() // database gone → 503
	w = httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("healthz with closed pool = %d", w.Code)
	}
}

// TestNewServerHoldsABannedCreator: cmd/api wires the ban port, so a signed user.banned of a user
// with creator cash opens a creator payout hold in the event transaction (intent 0043 req. 13).
func TestNewServerHoldsABannedCreator(t *testing.T) {
	cfg := testConfig(migratedDB(t))
	srv, pool, err := newServer(context.Background(), cfg, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(context.Background(), `INSERT INTO creator_earnings (user_id, kind, amount_lak, idempotency_key, reason, created_by, created_at)
		VALUES ('u-ban', 'migration', 50000, 'migration:u-ban', 'old wallet cash', 'system', now())`); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	body := fmt.Sprintf(`{"event_id":"ev-ban","type":"user.banned","occurred_at":%q,"data":{"user_id":"u-ban","version":1,"kind":"cheating"}}`,
		at.Format(time.RFC3339))
	r := httptest.NewRequest(http.MethodPost, "/internal/v1/events", strings.NewReader(body))
	r.Header.Set(ledgerhttp.HeaderEventID, "ev-ban")
	authtest.SignRequest(r, cfg.EventsSecret, time.Now().Unix(), []byte(body))
	w := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("user.banned = %d %s", w.Code, w.Body)
	}
	var kind, eventID string
	var due time.Time
	if err := pool.QueryRow(context.Background(), `SELECT kind, event_id, review_due_at FROM creator_payout_holds WHERE user_id = 'u-ban' AND outcome IS NULL`).
		Scan(&kind, &eventID, &due); err != nil {
		t.Fatal(err)
	}
	if kind != "ban_cheating" || eventID != "ev-ban" || !due.Equal(at.AddDate(0, 0, 90)) {
		t.Errorf("hold = %s %s %s", kind, eventID, due)
	}
}

func TestNewServerFailsWithoutDatabase(t *testing.T) {
	testpg.DSN(t)
	if _, _, err := newServer(context.Background(), testConfig("postgres://points:points@127.0.0.1:1/points?sslmode=disable"), quiet); err == nil {
		t.Fatal("want an error when the database is unreachable")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}

func startRun(t *testing.T, ctx context.Context, cfg config.Config) (base string, done <-chan error) {
	t.Helper()
	errc := make(chan error, 1)
	go func() { errc <- run(ctx, cfg, quiet) }()
	base = fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	deadline := time.Now().Add(5 * time.Second)
	for {
		res, err := http.Get(base + "/healthz")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return base, errc
			}
		}
		select {
		case err := <-errc:
			t.Fatalf("run exited before serving: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server not ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitRun(t *testing.T, done <-chan error, within time.Duration) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(within):
		t.Fatalf("run did not return within %s", within)
	}
}

// TestShutdownDrainsInFlightRequest: an event blocked on a wallet row lock when shutdown starts still
// gets its 200; run returns nil within SHUTDOWN_TIMEOUT.
func TestShutdownDrainsInFlightRequest(t *testing.T) {
	dsn := migratedDB(t)
	cfg := testConfig(dsn)
	cfg.Port = freePort(t)
	cfg.ShutdownTimeout = 5 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	base, done := startRun(t, ctx, cfg)

	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	holder, err := conn.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback() }()
	if _, err := holder.Exec(`INSERT INTO wallets (user_id) VALUES ('u1')`); err != nil {
		t.Fatal(err)
	}

	body := fmt.Sprintf(`{"event_id":"e1","type":"post.created","occurred_at":%q,"data":`+
		`{"post_id":"p1","user_id":"u1","place_tagged":true,"new_media_count":1,"caption_length":20,"phone_verified":true}}`,
		time.Now().UTC().Format(time.RFC3339))
	ts := time.Now().Unix()
	req, err := http.NewRequest(http.MethodPost, base+"/internal/v1/events", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(ledgerhttp.HeaderEventID, "e1")
	authtest.SignRequest(req, cfg.EventsSecret, ts, []byte(body))
	type result struct {
		status int
		err    error
	}
	inflight := make(chan result, 1)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			inflight <- result{err: err}
			return
		}
		_ = res.Body.Close()
		inflight <- result{status: res.StatusCode}
	}()

	time.Sleep(300 * time.Millisecond) // the request is now waiting on the row lock
	cancel()
	time.Sleep(300 * time.Millisecond) // shutdown has started and is draining
	select {
	case err := <-done:
		t.Fatalf("run returned before the in-flight request finished: %v", err)
	case r := <-inflight:
		t.Fatalf("in-flight request finished before the lock was released: %+v", r)
	default:
	}
	if res, err := http.Get(base + "/healthz"); err == nil {
		_ = res.Body.Close()
		t.Error("server still accepts new connections while draining")
	}

	if err := holder.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-inflight:
		if r.err != nil || r.status != http.StatusOK {
			t.Fatalf("in-flight request = %+v, want 200", r)
		}
	case <-time.After(cfg.ShutdownTimeout):
		t.Fatal("in-flight request did not finish")
	}
	waitRun(t, done, cfg.ShutdownTimeout)
}

func TestRunFailsWhenPortTaken(t *testing.T) {
	ln, err := net.Listen("tcp", ":0") //nolint:gosec // must clash with run's all-interfaces listener
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	cfg := testConfig(migratedDB(t))
	cfg.Port = ln.Addr().(*net.TCPAddr).Port
	if err := run(context.Background(), cfg, quiet); err == nil {
		t.Fatal("want an error when the port is taken")
	}
}

func TestRunRejectsBadDatabaseURL(t *testing.T) {
	testpg.DSN(t)
	cfg := testConfig("postgres://points@localhost:5432/points?pool_max_conns=lots")
	if err := run(context.Background(), cfg, quiet); err == nil || !strings.Contains(err.Error(), "database url") {
		t.Fatalf("err = %v, want a database url error", err)
	}
}

// TestMainServesUntilSIGTERM drives main itself: config from the environment, serve, stop on SIGTERM.
func TestMainServesUntilSIGTERM(t *testing.T) {
	cfg := testConfig(migratedDB(t))
	cfg.Port = freePort(t)
	t.Setenv("DATABASE_URL", cfg.DatabaseURL)
	t.Setenv("JWT_SECRET", cfg.JWTSecret)
	t.Setenv("EVENTS_SECRET", cfg.EventsSecret)
	t.Setenv("ADMIN_SECRET", cfg.AdminSecret)
	t.Setenv("PORT", strconv.Itoa(cfg.Port))
	t.Setenv("LOG_LEVEL", "error")
	t.Setenv("SHUTDOWN_TIMEOUT", "2s")
	t.Setenv("DB_MAX_CONNS", "2")
	t.Setenv("CREATOR_LAUNCH_DAY", "2026-12-17")
	defer slog.SetDefault(slog.Default())

	done := make(chan struct{})
	go func() { main(); close(done) }()
	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", cfg.Port)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if res, err := http.Get(url); err == nil { //nolint:gosec // loopback test URL
			_ = res.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("main did not start serving")
		}
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("main did not return after SIGTERM")
	}
}
