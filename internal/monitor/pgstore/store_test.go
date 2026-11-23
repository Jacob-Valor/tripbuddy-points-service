package pgstore_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgstore"
	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

// dbs is one scratch database: owner seeds the ledger; app is points_app (db/roles.sql), what
// cmd/monitor runs as. The ledger is append-only, so every test (and every -count run) starts fresh.
type dbs struct {
	owner, app *pgxpool.Pool
	appDSN     string
}

func setup(t *testing.T, name string) dbs {
	t.Helper()
	ownerURL := testpg.ScratchDB(t, name)
	ctx := context.Background()
	conn, err := sql.Open("pgx", ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	mig, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mig.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRoles(ctx, conn); err != nil {
		t.Fatalf("roles: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `ALTER ROLE points_app PASSWORD 'points_app'`); err != nil {
		t.Fatal(err)
	}
	d := dbs{appDSN: testpg.WithUser(ownerURL, "points_app", "points_app")}
	if d.owner, err = pgxpool.New(ctx, ownerURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.owner.Close)
	cfg, err := pgstore.PoolConfig(d.appDSN)
	if err != nil {
		t.Fatal(err)
	}
	if d.app, err = pgxpool.NewWithConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.app.Close)
	return d
}

func lao(y int, m time.Month, d, h, mi int) time.Time {
	return time.Date(y, m, d, h, mi, 0, 0, time.UTC).Add(-7 * time.Hour)
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func earnEntry(t *testing.T, owner *pgxpool.Pool, user, category string, amount int, day time.Time, at time.Time) {
	t.Helper()
	_, err := owner.Exec(context.Background(), `
		INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id, created_at)
		VALUES ($1, 'earn', $2, $3, gen_random_uuid()::text, $4, 'test', 'post', 'p', $5)`, user, category, amount, day, at)
	if err != nil {
		t.Fatal(err)
	}
}

func TestMetrics(t *testing.T) {
	d := setup(t, "pgstore_metrics")
	owner, app := d.owner, d.app
	ctx := context.Background()
	now := lao(2026, 11, 23, 10, 0) // Monday
	mon := date(2026, 11, 23)
	earn := func(user, category string, amount int, day, at time.Time) {
		t.Helper()
		earnEntry(t, owner, user, category, amount, day, at)
	}
	// Spike window (last hour) and today.
	earn("a", "create", 500, mon, now.Add(-30*time.Minute))
	earn("a", "create", 5, mon, lao(2026, 11, 23, 0, 10))
	earn("a", "create", 7, mon, now) // the window is [from, to): not counted yet
	// Same hour on previous days: in the spike history and in the day history.
	earn("b", "create", 100, date(2026, 11, 22), now.Add(-24*time.Hour-30*time.Minute))
	earn("b", "create", 70, date(2026, 11, 21), now.Add(-48*time.Hour-10*time.Minute))
	// Day history only.
	earn("b", "create", 40, date(2026, 11, 22), now.Add(-26*time.Hour))
	// 8 days ago: neither.
	earn("b", "create", 1000, date(2026, 11, 15), now.AddDate(0, 0, -8))
	// cap_streak: "capper" hit 150 on 20–22 Nov (split over two entries on the 21st); "near" only
	// 149; "player" earned 150 in play, which does not count.
	for _, day := range []int{20, 22} {
		earn("capper", "create", 150, date(2026, 11, day), lao(2026, 11, day, 12, 0))
	}
	earn("capper", "daily", 50, date(2026, 11, 21), lao(2026, 11, 21, 9, 0))
	earn("capper", "visit", 100, date(2026, 11, 21), lao(2026, 11, 21, 15, 0))
	earn("near", "create", 149, date(2026, 11, 22), lao(2026, 11, 22, 12, 0))
	earn("player", "play", 150, date(2026, 11, 22), lao(2026, 11, 22, 12, 0))
	// Too old for the streak window (since 20 Nov).
	earn("old", "create", 150, date(2026, 11, 19), lao(2026, 11, 19, 12, 0))
	// One user whose wallet matches the ledger; every other user has no wallet row → mismatch.
	if _, err := owner.Exec(ctx, `INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id, created_at)
		VALUES ('ok', 'admin', 'admin', 10, 'ok-1', '2026-11-01', 'test', 'admin', 'x', '2026-11-01T00:00:00Z');
		INSERT INTO wallets (user_id, balance, last_activity_at) VALUES ('ok', 10, '2026-11-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	for id, at := range map[string]time.Time{"e1": now.Add(-3 * time.Hour), "e2": now.Add(-5 * time.Hour), "e0": now.AddDate(0, 0, -8)} {
		if _, err := owner.Exec(ctx, `INSERT INTO inbound_events (event_id, type, payload, received_at) VALUES ($1, 'post.created', '{}', $2)`, id, at); err != nil {
			t.Fatal(err)
		}
	}

	m, err := pgstore.New(app).Metrics(ctx, monitor.Default, now)
	if err != nil {
		t.Fatal(err)
	}
	// Spike history: b's 100 + 70, and capper's 50 on Saturday 09:00. Day history (16–22 Nov): b 210,
	// capper 450, near 149, player 150, old 150.
	if m.EarnSpikeWindow != 500 || m.EarnSpikeHistory != 220 || m.EarnToday != 505 || m.EarnDayHistory != 1109 {
		t.Errorf("earn sums: window %d history %d today %d days %d; want 500 220 505 1109",
			m.EarnSpikeWindow, m.EarnSpikeHistory, m.EarnToday, m.EarnDayHistory)
	}
	if m.MismatchedWallets != 6 { // a, b, capper, near, player, old
		t.Errorf("mismatched wallets %d, want 6", m.MismatchedWallets)
	}
	// "a" reached the cap today too (one day: no streak).
	if got := m.CappedDays; len(got) != 2 || len(got["a"]) != 1 || len(got["capper"]) != 3 || !got["capper"][0].Equal(date(2026, 11, 20)) {
		t.Errorf("capped days %v", got)
	}
	if !m.LastEventAt.Equal(now.Add(-3 * time.Hour)) {
		t.Errorf("last event %v", m.LastEventAt)
	}
	r := monitor.Default.Evaluate(now, m)
	if len(r.Breaches) != 3 { // wallet mismatch, cap_streak:capper, events_stalled
		t.Errorf("breaches %+v", r.Breaches)
	}

	// No events this week: zero LastEventAt.
	m, err = pgstore.New(app).Metrics(ctx, monitor.Default, now.AddDate(0, 1, 0))
	if err != nil || !m.LastEventAt.IsZero() {
		t.Errorf("a month later: last event %v, %v", m.LastEventAt, err)
	}
}

func TestAlertRows(t *testing.T) {
	d := setup(t, "pgstore_alerts")
	owner, app := d.owner, d.app
	ctx := context.Background()
	s := pgstore.New(app)
	t0 := lao(2026, 11, 23, 10, 0)
	b := monitor.Breach{Fingerprint: "rows:test", Rule: monitor.RuleWalletLedgerMismatch, Severity: monitor.P1, Summary: "2 wallets"}

	for i, want := range []bool{true, false} {
		opened, err := s.OpenAlert(ctx, b, t0)
		if err != nil || opened != want {
			t.Fatalf("open #%d: opened %v, err %v; want %v", i+1, opened, err, want)
		}
	}
	active := activeByFingerprint(t, s, b.Fingerprint)
	if len(active) != 1 {
		t.Fatalf("open twice: %d alerts", len(active))
	}
	a := active[0]
	if a.Rule != b.Rule || a.Severity != monitor.P1 || !a.OpenedAt.Equal(t0) || !a.LastSeenAt.Equal(t0) || !a.NotifiedAt.IsZero() {
		t.Fatalf("opened alert %+v", a)
	}

	t1 := t0.Add(5 * time.Minute)
	must(t, s.TouchAlert(ctx, monitor.Touch{ID: a.ID, Summary: "3 wallets"}, t1))
	must(t, s.MarkNotified(ctx, a.ID, t1, monitor.MessageRef{ChatID: -100, MessageID: 7}))
	a = activeByFingerprint(t, s, b.Fingerprint)[0]
	if !a.LastSeenAt.Equal(t1) || a.Summary != "3 wallets" || a.Message != (monitor.MessageRef{ChatID: -100, MessageID: 7}) || !a.NotifiedAt.Equal(t1) {
		t.Fatalf("touched and notified %+v", a)
	}

	got, acked, err := s.AckAlert(ctx, a.ID, "@noy", t1)
	if err != nil || !acked || got.AckedBy != "@noy" || !got.AckedAt.Equal(t1) {
		t.Fatalf("ack: %+v %v %v", got, acked, err)
	}
	got, acked, err = s.AckAlert(ctx, a.ID, "@other", t1.Add(time.Minute))
	if err != nil || acked || got.AckedBy != "@noy" {
		t.Fatalf("second ack: %+v %v %v", got, acked, err)
	}
	if _, _, err := s.AckAlert(ctx, 999999, "@noy", t1); !errors.Is(err, monitor.ErrNotFound) {
		t.Fatalf("unknown ack: %v", err)
	}

	must(t, s.MarkEscalated(ctx, a.ID, t1))
	must(t, s.ResolveAlert(ctx, a.ID, t1.Add(time.Hour)))
	a = activeByFingerprint(t, s, b.Fingerprint)[0] // still active: "resolved" message owed
	if !a.ResolvedAt.Equal(t1.Add(time.Hour)) || !a.EscalatedAt.Equal(t1) {
		t.Fatalf("resolved %+v", a)
	}
	must(t, s.MarkResolveNotified(ctx, a.ID, t1.Add(time.Hour)))
	if n := len(activeByFingerprint(t, s, b.Fingerprint)); n != 0 {
		t.Fatalf("%d active after the resolved message", n)
	}

	// Breached again: a new row; a never-announced alert drops out of ActiveAlerts once resolved.
	mustOpen(t, s, b, t1.Add(2*time.Hour))
	again := activeByFingerprint(t, s, b.Fingerprint)
	if len(again) != 1 || again[0].ID == a.ID {
		t.Fatalf("reopened %+v", again)
	}
	must(t, s.ResolveAlert(ctx, again[0].ID, t1.Add(3*time.Hour)))
	if n := len(activeByFingerprint(t, s, b.Fingerprint)); n != 0 {
		t.Fatalf("%d active after resolving an unannounced alert", n)
	}
	// The log sink has no message: chat and message ids stay NULL.
	mustOpen(t, s, monitor.Breach{Fingerprint: "rows:log", Rule: "r", Severity: monitor.P2, Summary: "s"}, t0)
	l := activeByFingerprint(t, s, "rows:log")[0]
	must(t, s.MarkNotified(ctx, l.ID, t0, monitor.MessageRef{}))
	var chat *int64
	if err := owner.QueryRow(ctx, `SELECT chat_id FROM monitor_alerts WHERE id = $1`, l.ID).Scan(&chat); err != nil || chat != nil {
		t.Fatalf("log sink chat_id %v %v", chat, err)
	}
}

func activeByFingerprint(t *testing.T, s *pgstore.Store, fp string) []monitor.Alert {
	t.Helper()
	all, err := s.ActiveAlerts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []monitor.Alert
	for _, a := range all {
		if a.Fingerprint == fp {
			out = append(out, a)
		}
	}
	return out
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func mustOpen(t *testing.T, s *pgstore.Store, b monitor.Breach, at time.Time) {
	t.Helper()
	if opened, err := s.OpenAlert(context.Background(), b, at); err != nil || !opened {
		t.Fatalf("open %s: opened %v, err %v", b.Fingerprint, opened, err)
	}
}

func TestState(t *testing.T) {
	d := setup(t, "pgstore_state")
	ctx := context.Background()
	s := pgstore.New(d.app)
	if _, ok, err := s.State(ctx, "test.missing"); ok || err != nil {
		t.Fatalf("missing key: %v %v", ok, err)
	}
	must(t, s.SetState(ctx, "test.k", "1"))
	must(t, s.SetState(ctx, "test.k", "2"))
	if v, ok, err := s.State(ctx, "test.k"); v != "2" || !ok || err != nil {
		t.Fatalf("state = %q %v %v", v, ok, err)
	}
}

func TestLock(t *testing.T) {
	d := setup(t, "pgstore_lock")
	owner, app, appDS := d.owner, d.app, d.appDSN
	ctx := context.Background()
	other, err := pgxpool.New(ctx, appDS)
	must(t, err)
	defer other.Close()

	first, err := pgstore.TryLock(ctx, app)
	if err != nil || first == nil {
		t.Fatalf("first lock: %v %v", first, err)
	}
	must(t, first.Check(ctx))
	if l, err := pgstore.TryLock(ctx, other); l != nil || err != nil {
		t.Fatalf("second instance got the lock: %v %v", l, err)
	}
	waits := 0
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	_, err = pgstore.WaitLock(short, other, 10*time.Millisecond, func() { waits++ })
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || waits != 1 {
		t.Fatalf("WaitLock while held: %v, waiting called %d times", err, waits)
	}

	first.Release(ctx)
	second, err := pgstore.WaitLock(ctx, other, 10*time.Millisecond, func() {})
	if err != nil || second == nil {
		t.Fatalf("lock after release: %v", err)
	}
	// The holder's session dies (e.g. connection lost): Check fails, so the monitor stops.
	if _, err := owner.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_locks WHERE locktype = 'advisory' AND granted`); err != nil {
		t.Fatal(err)
	}
	if err := second.Check(ctx); err == nil {
		t.Fatal("Check passed after the session was terminated")
	}
	second.Release(ctx)

	dead, err := pgxpool.New(ctx, appDS)
	must(t, err)
	dead.Close()
	if _, err := pgstore.TryLock(ctx, dead); err == nil {
		t.Error("TryLock on a closed pool succeeded")
	}
	if _, err := pgstore.PoolConfig("postgres://%%"); err == nil {
		t.Error("bad DSN accepted")
	}
}
