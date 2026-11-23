package pgrepo_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

var (
	pool     *pgxpool.Pool
	adminDSN string // schema owner (superuser) of the shared test database
)

func TestMain(m *testing.M) {
	os.Exit(testpg.Main(m, func(dsn string) error {
		adminDSN = dsn
		if err := migrateUp(context.Background(), dsn); err != nil {
			return err
		}
		var err error
		pool, err = pgxpool.New(context.Background(), dsn)
		return err
	}))
}

func migrateUp(ctx context.Context, dsn string) error {
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	m, err := db.NewMigrator(conn)
	if err != nil {
		return err
	}
	_, err = m.Up(ctx)
	return err
}

func requireDB(t *testing.T) {
	t.Helper()
	testpg.DSN(t)
}

// day1 10:00 in Vientiane.
var t0 = time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)

func service(now time.Time) *ledger.Service {
	return ledger.NewService(pgrepo.New(pool), switches(pool), earn.Default, func() time.Time { return now })
}

var runs atomic.Int64

// user returns a user id unique to the test run (stable across -count reruns on the same database).
func user(t *testing.T) string {
	return fmt.Sprintf("u-%s-%d", strings.NewReplacer("/", "-", " ", "_").Replace(t.Name()), runs.Add(1))
}

type post struct {
	eventID, postID string
	at              time.Time
	caption         int // 0 means a qualifying 20
}

func send(t *testing.T, svc *ledger.Service, userID string, p post) ledger.EventResult {
	t.Helper()
	ev, raw := postEvent(userID, p)
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil {
		t.Fatalf("HandleEvent(%s): %v", p.eventID, err)
	}
	return res
}

func postEvent(userID string, p post) (ledger.Event, []byte) {
	if p.caption == 0 {
		p.caption = 20
	}
	data := fmt.Sprintf(`{"post_id":%q,"user_id":%q,"place_tagged":true,"new_media_count":1,"caption_length":%d,"phone_verified":true}`, p.postID, userID, p.caption)
	ev := ledger.Event{EventID: userID + ":" + p.eventID, Type: ledger.EventPostCreated, OccurredAt: p.at, Data: []byte(data)}
	raw := fmt.Sprintf(`{"event_id":%q,"type":"post.created","occurred_at":%q,"data":%s}`, ev.EventID, p.at.Format(time.RFC3339), data)
	return ev, []byte(raw)
}

func wallet(t *testing.T, svc *ledger.Service, userID string) ledger.WalletView {
	t.Helper()
	w, err := svc.Wallet(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func countRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func entries(t *testing.T, userID string) int {
	return countRows(t, `SELECT count(*) FROM point_entries WHERE user_id = $1`, userID)
}

func TestMigrationsDownAndUpAgain(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	dsn := testpg.ScratchDB(t, "migrations_roundtrip")
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	m, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	// Every embedded migration must go up, down and up again; adding one must not need a test edit.
	want := len(m.ListSources())
	up, err := m.Up(ctx)
	if err != nil || len(up) != want {
		t.Fatalf("up: %d of %d applied, %v", len(up), want, err)
	}
	for range up {
		if _, err := m.Down(ctx); err != nil {
			t.Fatalf("down: %v", err)
		}
	}
	if up, err = m.Up(ctx); err != nil || len(up) != want {
		t.Fatalf("up again: %d of %d applied, %v", len(up), want, err)
	}
}

func TestEventToWallet(t *testing.T) {
	requireDB(t)
	u := user(t)
	written := t0.Add(time.Hour)
	svc := service(written)
	res := send(t, svc, u, post{"e1", "p1", t0, 0})
	if res.Outcome != earn.OutcomeAwarded || res.Amount != 10 || res.EntryID == nil || res.ActionDay != "2026-11-23" || res.Duplicate {
		t.Fatalf("result = %+v", res)
	}
	w := wallet(t, svc, u)
	if w.Balance != 10 || w.Locked != 10 || w.Spendable != 0 {
		t.Fatalf("wallet = %+v, want 10/10/0", w)
	}
	if w.LastActivityAt == nil || !w.LastActivityAt.Equal(written) {
		t.Errorf("last_activity_at = %v, want the write time %s", w.LastActivityAt, written)
	}

	later := wallet(t, service(written.Add(7*24*time.Hour+time.Second)), u)
	if later.Balance != 10 || later.Locked != 0 || later.Spendable != 10 {
		t.Errorf("wallet after lock = %+v, want 10/0/10", later)
	}
	if w := wallet(t, svc, u+"-nobody"); w != (ledger.WalletView{}) {
		t.Errorf("unknown user wallet = %+v", w)
	}
}

func TestDuplicateEventID(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	first := send(t, svc, u, post{"e1", "p1", t0, 0})
	again := send(t, svc, u, post{"e1", "p1", t0, 0})
	if !again.Duplicate || again.Amount != first.Amount || again.EntryID == nil || *again.EntryID != *first.EntryID {
		t.Fatalf("duplicate = %+v, first %+v", again, first)
	}
	if n := entries(t, u); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
	if w := wallet(t, svc, u); w.Balance != 10 {
		t.Errorf("balance = %d, want 10", w.Balance)
	}
}

func TestSamePostNewEventID(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	send(t, svc, u, post{"e1", "p1", t0, 0})
	res := send(t, svc, u, post{"e2", "p1", t0.Add(time.Minute), 0})
	if res.Duplicate || res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Fatalf("result = %+v", res)
	}
	if n := entries(t, u); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
	if w := wallet(t, svc, u); w.Balance != 10 {
		t.Errorf("balance = %d, want 10", w.Balance)
	}
}

func TestConcurrentPostsSameDay(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := range 20 {
		wg.Go(func() {
			ev, raw := postEvent(u, post{fmt.Sprintf("e%d", i), fmt.Sprintf("p%d", i), t0.Add(time.Duration(i) * time.Second), 0})
			_, err := svc.HandleEvent(context.Background(), ev, raw)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if w := wallet(t, svc, u); w.Balance != 40 {
		t.Errorf("balance = %d, want 3x10 + 2x5 = 40", w.Balance)
	}
	if n := entries(t, u); n != 5 {
		t.Errorf("entries = %d, want 5", n)
	}
	if n := countRows(t, `SELECT count(*) FROM post_decisions WHERE user_id = $1 AND qualified`, u); n != 20 {
		t.Errorf("qualified posts = %d, want 20", n)
	}
	assertWalletMatchesLedger(t, u)
}

// seedEarn inserts a counting earn entry directly, keeping the wallet cache consistent.
func seedEarn(t *testing.T, userID, category string, amount int, at time.Time) {
	t.Helper()
	ctx := context.Background()
	_, err := pool.Exec(ctx, `
		INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id)
		VALUES ($1, 'earn', $2, $3, $4, $5, 'seed', 'seed', 'seed')`,
		userID, category, amount, fmt.Sprintf("seed:%s:%s:%d", userID, category, amount), earn.LaoDay(at))
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO wallets (user_id, balance) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET balance = wallets.balance + EXCLUDED.balance`, userID, amount)
	if err != nil {
		t.Fatal(err)
	}
}

func TestDailyCap(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	seedEarn(t, u, earn.CategoryDaily, 100, t0)
	seedEarn(t, u, earn.CategoryVisit, 45, t0)
	seedEarn(t, u, earn.CategoryPlay, 50, t0) // Play does not count toward the cap

	if res := send(t, svc, u, post{"e1", "p1", t0, 0}); res.Outcome != earn.OutcomeAwarded || res.Amount != 5 {
		t.Fatalf("first post = %+v, want clamped to 5", res)
	}
	if res := send(t, svc, u, post{"e2", "p2", t0.Add(time.Minute), 0}); res.Outcome != earn.OutcomeDailyCapReached || res.Amount != 0 || res.EntryID != nil {
		t.Fatalf("second post = %+v, want daily_cap_reached", res)
	}
	if w := wallet(t, svc, u); w.Balance != 200 {
		t.Errorf("balance = %d, want 150 counting + 50 play", w.Balance)
	}
	if n := countRows(t, `SELECT COALESCE(sum(amount), 0) FROM point_entries WHERE user_id = $1 AND category <> 'play'`, u); n != 150 {
		t.Errorf("counting earn = %d, want 150", n)
	}
}

func TestLaoDayBoundary(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	day1 := time.Date(2026, 11, 22, 16, 0, 0, 0, time.UTC) // 23:00 Vientiane, 22 Nov
	for i, at := range []time.Time{day1, day1.Add(30 * time.Minute), day1.Add(59*time.Minute + 58*time.Second)} {
		if res := send(t, svc, u, post{fmt.Sprintf("d1-%d", i), fmt.Sprintf("d1-%d", i), at, 0}); res.Amount != 10 || res.ActionDay != "2026-11-22" {
			t.Fatalf("day1 post %d = %+v", i, res)
		}
	}
	// 17:00:00Z is midnight in Vientiane: first post of 23 Nov.
	if res := send(t, svc, u, post{"d2-0", "d2-0", time.Date(2026, 11, 22, 17, 0, 0, 0, time.UTC), 0}); res.Amount != 10 || res.ActionDay != "2026-11-23" {
		t.Fatalf("day2 first post = %+v", res)
	}
	// 16:59:59Z, delivered late, is still 22 Nov: its 4th post.
	if res := send(t, svc, u, post{"d1-3", "d1-3", time.Date(2026, 11, 22, 16, 59, 59, 0, time.UTC), 0}); res.Amount != 5 || res.ActionDay != "2026-11-22" {
		t.Fatalf("day1 4th post = %+v", res)
	}
	if w := wallet(t, svc, u); w.Balance != 45 {
		t.Errorf("balance = %d, want 45", w.Balance)
	}
}

func TestPostCountSurvivesInboundEventCleanup(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	for i := range 3 {
		send(t, svc, u, post{fmt.Sprintf("e%d", i), fmt.Sprintf("p%d", i), t0, 0})
	}
	if _, err := pool.Exec(context.Background(), `DELETE FROM inbound_events WHERE event_id LIKE $1 || ':%'`, u); err != nil {
		t.Fatal(err)
	}
	if res := send(t, svc, u, post{"e3", "p3", t0, 0}); res.Amount != 5 {
		t.Fatalf("4th post after inbound_events cleanup = %+v, want 5", res)
	}
}

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func TestPointEntriesAppendOnly(t *testing.T) {
	requireDB(t)
	u := user(t)
	send(t, service(t0), u, post{"e1", "p1", t0, 0})
	ctx := context.Background()
	for _, stmt := range []string{
		`UPDATE point_entries SET amount = 1000 WHERE user_id = $1`,
		`DELETE FROM point_entries WHERE user_id = $1`,
	} {
		_, err := pool.Exec(ctx, stmt, u)
		if code := pgCode(err); code != "23001" { // restrict_violation from the trigger
			t.Errorf("%s: err = %v, want restrict_violation", stmt, err)
		}
	}
	if _, err := pool.Exec(ctx, `TRUNCATE point_entries CASCADE`); pgCode(err) != "23001" {
		t.Errorf("TRUNCATE: err = %v, want restrict_violation", err)
	}
	if n := countRows(t, `SELECT sum(amount) FROM point_entries WHERE user_id = $1`, u); n != 10 {
		t.Errorf("amount = %d after rejected writes, want 10", n)
	}
}

func TestBalanceNeverNegative(t *testing.T) {
	requireDB(t)
	u := user(t)
	send(t, service(t0), u, post{"e1", "p1", t0, 0})
	_, err := pool.Exec(context.Background(), `UPDATE wallets SET balance = balance - 11 WHERE user_id = $1`, u)
	if code := pgCode(err); code != "23514" { // check_violation
		t.Fatalf("err = %v, want check_violation", err)
	}
}

// assertWalletMatchesLedger: the wallet cache equals the sum of the user's ledger entries.
func assertWalletMatchesLedger(t *testing.T, userID string) {
	t.Helper()
	var balance, sum int
	err := pool.QueryRow(context.Background(), `
		SELECT w.balance, (SELECT COALESCE(sum(amount), 0) FROM point_entries e WHERE e.user_id = w.user_id)::int
		FROM wallets w WHERE w.user_id = $1`, userID).Scan(&balance, &sum)
	if err != nil {
		t.Fatal(err)
	}
	if balance != sum {
		t.Errorf("wallet balance %d != ledger sum %d", balance, sum)
	}
}

func TestLateDeliveryLocksFromWriteTime(t *testing.T) {
	requireDB(t)
	u := user(t)
	occurred := t0
	written := t0.Add(48 * time.Hour) // the relay delivered it two days late
	res := send(t, service(written), u, post{"e1", "p1", occurred, 0})
	if res.Amount != 10 || res.ActionDay != "2026-11-23" {
		t.Fatalf("result = %+v, want 10 on the occurred day", res)
	}
	lock := 7 * 24 * time.Hour
	if w := wallet(t, service(written.Add(lock-time.Second)), u); w.Locked != 10 || w.Spendable != 0 {
		t.Errorf("1s before write+7d: %+v, want still locked", w)
	}
	if w := wallet(t, service(written.Add(lock+time.Second)), u); w.Locked != 0 || w.Spendable != 10 {
		t.Errorf("1s after write+7d: %+v, want spendable", w)
	}
	w := wallet(t, service(written), u)
	if w.LastActivityAt == nil || !w.LastActivityAt.Equal(written) {
		t.Errorf("last_activity_at = %v, want write time %s", w.LastActivityAt, written)
	}
}

func TestEntrySignByType(t *testing.T) {
	requireDB(t)
	u := user(t)
	ctx := context.Background()
	insert := func(typ string, category any, amount int) error {
		_, err := pool.Exec(ctx, `
			INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id)
			VALUES ($1, $2, $3, $4, $5, '2026-11-23', 'test', 'test', 'test')`,
			u, typ, category, amount, fmt.Sprintf("%s:%s:%d", u, typ, amount))
		return err
	}
	for _, bad := range []struct {
		typ      string
		category any
		amount   int
	}{
		{"earn", "create", -5}, {"refund", nil, -5}, {"spend", nil, 5}, {"take_back", nil, 5}, {"expiry", nil, 5},
	} {
		if err := insert(bad.typ, bad.category, bad.amount); pgCode(err) != "23514" {
			t.Errorf("%s %d: err = %v, want check_violation", bad.typ, bad.amount, err)
		}
	}
	for _, ok := range []struct {
		typ    string
		amount int
	}{{"admin", 5}, {"admin", -5}} {
		if err := insert(ok.typ, "admin", ok.amount); err != nil {
			t.Errorf("admin %d: %v", ok.amount, err)
		}
	}
}

func TestNonQualifyingPostStaysDecided(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	if res := send(t, svc, u, post{"e1", "p1", t0, 5}); res.Outcome != earn.OutcomeCaptionTooShort {
		t.Fatalf("first = %+v, want caption_too_short", res)
	}
	// The caption was edited later and the post re-sent with a new event_id: it earns nothing.
	if res := send(t, svc, u, post{"e2", "p1", t0.Add(time.Minute), 0}); res.Outcome != earn.OutcomeAlreadyProcessed || res.Amount != 0 {
		t.Fatalf("re-sent = %+v, want already_processed", res)
	}
	if n := entries(t, u); n != 0 {
		t.Errorf("entries = %d, want 0", n)
	}
	// A non-qualifying post does not use up a bracket slot.
	if res := send(t, svc, u, post{"e3", "p2", t0, 0}); res.Amount != 10 {
		t.Errorf("next post = %+v, want 10 as the day's first qualified post", res)
	}
}

func TestEventIDReusedWithDifferentPayload(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	send(t, svc, u, post{"e1", "p1", t0, 0})
	ev, raw := postEvent(u, post{"e1", "p2", t0, 0})
	_, err := svc.HandleEvent(context.Background(), ev, raw)
	be, ok := ledger.IsBusinessError(err)
	if !ok || be.Code != "VALIDATION_ERROR" || be.Message != "event_id reused with a different payload" {
		t.Fatalf("err = %v, want VALIDATION_ERROR for a reused event_id", err)
	}
	if res := send(t, svc, u, post{"e1", "p1", t0, 0}); !res.Duplicate || res.Amount != 10 {
		t.Errorf("identical redelivery = %+v, want duplicate replay", res)
	}
	if n := entries(t, u); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
}

func TestConcurrentSameEventID(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := service(t0)
	ev, raw := postEvent(u, post{"e1", "p1", t0, 0})
	results := make(chan ledger.EventResult, 10)
	errs := make(chan error, 10)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			res, err := svc.HandleEvent(context.Background(), ev, raw)
			results <- res
			errs <- err
		})
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	fresh := 0
	for res := range results {
		if !res.Duplicate {
			fresh++
		}
		if res.Amount != 10 || res.Outcome != earn.OutcomeAwarded {
			t.Errorf("result = %+v", res)
		}
	}
	if fresh != 1 {
		t.Errorf("%d deliveries applied, want exactly 1", fresh)
	}
	if n := entries(t, u); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
	assertWalletMatchesLedger(t, u)
}

var errInjected = errors.New("injected failure")

// failingRepo fails the last write of an event, after the entry and wallet update were made.
type failingRepo struct{ *pgrepo.Repo }

func (f failingRepo) InTx(ctx context.Context, fn func(ledger.Tx) error) error {
	return f.Repo.InTx(ctx, func(tx ledger.Tx) error { return fn(failingTx{tx}) })
}

type failingTx struct{ ledger.Tx }

func (failingTx) CompleteInboundEvent(context.Context, ledger.InboundCompletion) error {
	return errInjected
}

func TestFailureMidTransactionRollsBack(t *testing.T) {
	requireDB(t)
	u := user(t)
	svc := ledger.NewService(failingRepo{pgrepo.New(pool)}, switches(pool), earn.Default, func() time.Time { return t0 })
	ev, raw := postEvent(u, post{"e1", "p1", t0, 0})
	if _, err := svc.HandleEvent(context.Background(), ev, raw); !errors.Is(err, errInjected) {
		t.Fatalf("err = %v, want the injected failure", err)
	}
	for table, query := range map[string]string{
		"inbound_events": `SELECT count(*) FROM inbound_events WHERE event_id = $1 || ':e1'`,
		"point_entries":  `SELECT count(*) FROM point_entries WHERE user_id = $1`,
		"post_decisions": `SELECT count(*) FROM post_decisions WHERE user_id = $1`,
		"wallets":        `SELECT count(*) FROM wallets WHERE user_id = $1`,
	} {
		if n := countRows(t, query, u); n != 0 {
			t.Errorf("%s has %d rows after rollback", table, n)
		}
	}
	// The relay's retry then succeeds.
	if res := send(t, service(t0), u, post{"e1", "p1", t0, 0}); res.Amount != 10 || res.Duplicate {
		t.Errorf("retry = %+v", res)
	}
}

// TestEntryCreatedAtDrivesLockAndActivity: one write instant per transaction; the stored entry and
// wallet agree with each other in the database, not only with the app clock.
func TestEntryCreatedAtDrivesLockAndActivity(t *testing.T) {
	requireDB(t)
	u := user(t)
	written := t0.Add(48*time.Hour + 123456789*time.Nanosecond) // sub-microsecond part is dropped
	send(t, service(written), u, post{"e1", "p1", t0, 0})
	var lockOK, activityOK bool
	var createdAt time.Time
	err := pool.QueryRow(context.Background(), `
		SELECT e.created_at, e.spendable_after = e.created_at + interval '7 days', w.last_activity_at = e.created_at
		FROM point_entries e JOIN wallets w USING (user_id)
		WHERE e.user_id = $1`, u).Scan(&createdAt, &lockOK, &activityOK)
	if err != nil {
		t.Fatal(err)
	}
	if !createdAt.Equal(written.Truncate(time.Microsecond)) {
		t.Errorf("created_at = %s, want the service write time %s", createdAt, written)
	}
	if !lockOK || !activityOK {
		t.Errorf("spendable_after = created_at + 7d: %v; last_activity_at = created_at: %v", lockOK, activityOK)
	}
}
