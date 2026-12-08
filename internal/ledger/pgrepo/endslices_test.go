package pgrepo_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// appLedger is the ledger as points_app on a pool of conns connections, so the end slices also
// prove its grants.
func appLedger(t *testing.T, conns int32, now time.Time) (*pgrepo.Repo, *ledger.Service) {
	t.Helper()
	applyRoles(t)
	cfg, err := pgutil.API(conns).Config(testpg.WithUser(adminDSN, "points_app", "points_app"))
	if err != nil {
		t.Fatal(err)
	}
	app, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	return pgrepo.New(app), ledger.NewService(pgrepo.New(app), switches(app), earn.Default, func() time.Time { return now })
}

func postAs(repo *pgrepo.Repo, svc *ledger.Service, e ledger.NewEntry) (ledger.Posted, error) {
	var p ledger.Posted
	err := repo.InTx(context.Background(), func(tx ledger.Tx) error {
		var err error
		p, err = svc.PostEntry(context.Background(), tx, e)
		return err
	})
	return p, err
}

func mustPostAs(t *testing.T, repo *pgrepo.Repo, svc *ledger.Service, e ledger.NewEntry) ledger.Posted {
	t.Helper()
	p, err := postAs(repo, svc, e)
	if err != nil {
		t.Fatalf("PostEntry(%s): %v", e.RuleKey, err)
	}
	return p
}

// endSlices reads an end account's 16 slices.
func endSlices(t *testing.T, account string) [ledger.Slices]int {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT slice, balance FROM account_slices WHERE account_id = $1`, account)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [ledger.Slices]int
	n := 0
	for rows.Next() {
		var s, b int
		if err := rows.Scan(&s, &b); err != nil {
			t.Fatal(err)
		}
		out[s] = b
		n++
	}
	if err := rows.Err(); err != nil || n != ledger.Slices {
		t.Fatalf("%s: %d slices, %v", account, n, err)
	}
	return out
}

func total(b [ledger.Slices]int) int {
	n := 0
	for _, v := range b {
		n += v
	}
	return n
}

func endGapSum(t *testing.T, account string) int {
	return countRows(t, `SELECT COALESCE(sum(missing), 0)::int FROM end_slice_gaps WHERE account_id = $1`, account)
}

// assertEndAccountsAddUp: every end account's slices = its moves in − out + its gaps (reconcile).
func assertEndAccountsAddUp(t *testing.T) {
	t.Helper()
	sum, err := ledger.ReconcileEndAccounts(context.Background(), pgrepo.New(pool), time.Time{})
	if err != nil || !sum.OK() {
		t.Fatalf("end accounts disagree with their moves: %+v %v", sum.Mismatches, err)
	}
}

func tbEarn(userID, key string, amount int) ledger.NewEntry {
	return ledger.NewEntry{UserID: userID, Type: ledger.TypeEarn, Category: earn.CategoryPlay, Amount: amount, RuleKey: key,
		FundedBy: ledger.FundedTripbuddy, Reason: "Game", SourceType: "game", SourceID: key}
}

func credit(userID, typ, key string, amount int) ledger.NewEntry {
	return ledger.NewEntry{UserID: userID, Type: typ, Amount: amount, RuleKey: key, FundedBy: ledger.FundedTripbuddy,
		Reason: "Reversal", SourceType: "voucher", SourceID: key}
}

// TestEndSlicesOnPostgres: switch on, as points_app. A spend, an expiry and a take-back each add to
// the user's home slice of their end account; a refund takes it back from there. Reconcile finds
// every end account equal to its moves.
func TestEndSlicesOnPostgres(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	repo, svc := appLedger(t, 4, t0)
	u := user(t)
	home := ledger.HomeSlice(u)
	before := map[string][ledger.Slices]int{}
	for _, a := range []string{"end:redeemed", "end:expired", "end:taken_back"} {
		before[a] = endSlices(t, a)
	}
	mustPostAs(t, repo, svc, tbEarn(u, u+":game:1", 1000))
	mustPostAs(t, repo, svc, spendEntry(u, u+":voucher:1", 300))
	mustPostAs(t, repo, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeExpiry, Amount: -50, RuleKey: u + ":expiry:1",
		Reason: "Expired", SourceType: "expiry", SourceID: u})
	mustPostAs(t, repo, svc, ledger.NewEntry{UserID: u, Type: ledger.TypeTakeBack, Amount: -20, RuleKey: u + ":tb:1",
		FundedBy: ledger.FundedTripbuddy, Reason: "Fraud", SourceType: "post", SourceID: "p1"})
	mustPostAs(t, repo, svc, credit(u, ledger.TypeRefund, u+":refund:1", 100))

	for account, delta := range map[string]int{"end:redeemed": 200, "end:expired": 50, "end:taken_back": 20} {
		got := endSlices(t, account)
		for s := range got {
			want := before[account][s]
			if s == home {
				want += delta
			}
			if got[s] != want {
				t.Errorf("%s slice %d = %d, want %d", account, s, got[s], want)
			}
		}
	}
	if n := countRows(t, `SELECT count(*) FROM end_slice_gaps g JOIN point_entries e ON e.id = g.entry_id WHERE e.user_id = $1`, u); n != 0 {
		t.Errorf("%d gaps for moves the home slice held", n)
	}
	assertEndAccountsAddUp(t)
}

// TestEndSlicesNeverBelowZeroOnPostgres (money rule 2): a slice below 0 is refused by the CHECK; 32
// users refunding spends made before the shadow race one account that holds less than all of them:
// every refund is booked as A wrote it, the slices are drained to exactly 0 and the rest is gaps.
func TestEndSlicesNeverBelowZeroOnPostgres(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	var pe *pgconn.PgError
	_, err := pool.Exec(ctx, `UPDATE account_slices SET balance = balance - (balance + 1) WHERE account_id = 'end:redeemed' AND slice = 0`)
	if !errors.As(err, &pe) || pe.Code != "23514" {
		t.Fatalf("end slice below 0: %v", err)
	}

	const users, amount = 32, 1000
	off := service(t0) // switch seeded off: the spends reach no slice
	us := make([]string, users)
	for i := range us {
		us[i] = user(t)
		postEntry(t, off, tbEarn(us[i], us[i]+":game:1", amount))
		postEntry(t, off, spendEntry(us[i], us[i]+":voucher:1", amount))
	}
	shadowOn(t)
	repo, svc := appLedger(t, 16, t0)
	held, gaps := total(endSlices(t, "end:redeemed")), endGapSum(t, "end:redeemed")
	var wg sync.WaitGroup
	errs := make(chan error, users)
	for _, u := range us {
		wg.Go(func() {
			p, err := postAs(repo, svc, credit(u, ledger.TypeRefund, u+":refund:1", amount))
			if err == nil && p.Amount != amount {
				err = fmt.Errorf("refund of %s booked %d", u, p.Amount)
			}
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
	after := endSlices(t, "end:redeemed")
	for s, b := range after {
		if b < 0 {
			t.Fatalf("slice %d = %d", s, b)
		}
	}
	taken := min(held, users*amount)
	if got := total(after); got != held-taken {
		t.Errorf("end:redeemed holds %d after the refunds, want %d", got, held-taken)
	}
	if got := endGapSum(t, "end:redeemed") - gaps; got != users*amount-taken {
		t.Errorf("new gaps add up to %d, want %d", got, users*amount-taken)
	}
	for _, u := range us {
		if w := wallet(t, svc, u); w.Balance != amount {
			t.Errorf("%s wallet %d, want %d", u, w.Balance, amount)
		}
	}
	assertEndAccountsAddUp(t)
}

// TestEndSlicesSpreadConcurrentSpends: 64 users spend at once; each spend lands on its user's home
// slice, the totals are exact and no transaction deadlocks.
func TestEndSlicesSpreadConcurrentSpends(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	repo, svc := appLedger(t, 16, t0)
	const users, amount = 64, 100
	us := make([]string, users)
	want := endSlices(t, "end:redeemed")
	for i := range us {
		us[i] = user(t)
		mustPostAs(t, repo, svc, tbEarn(us[i], us[i]+":game:1", amount))
		want[ledger.HomeSlice(us[i])] += amount
	}
	var wg sync.WaitGroup
	errs := make(chan error, users)
	for _, u := range us {
		wg.Go(func() {
			_, err := postAs(repo, svc, spendEntry(u, u+":voucher:1", amount))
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
	if got := endSlices(t, "end:redeemed"); got != want {
		t.Errorf("end:redeemed = %v, want %v", got, want)
	}
	assertEndAccountsAddUp(t)
}

// TestEndSliceRefundsDoNotDeadlock: 16 refunds race on one end account, one per home slice. Half
// of the home slices hold the refund, half do not, so the short ones level the fullest slices (the
// other racers' homes) while those racers take their own: every refund needs the slices another
// one is changing. Every refund is booked (a deadlock, 40P01, would refuse A's refund as 503
// SERVICE_BUSY; the home-slice-first fast path failed this way) and what the slices lost plus the
// new gaps is exactly what was refunded, round after round.
func TestEndSliceRefundsDoNotDeadlock(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	repo, svc := appLedger(t, ledger.Slices, t0)
	userOn := func(slice int) string { // a fresh user whose home slice is slice
		for {
			if u := user(t); ledger.HomeSlice(u) == slice {
				return u
			}
		}
	}
	for range 20 {
		refund := 1
		for _, b := range endSlices(t, "end:redeemed") {
			refund = max(refund, b+1) // no slice holds a refund yet
		}
		racers := make([]string, ledger.Slices)
		for s := range racers {
			racers[s] = userOn(s)
			if s%2 == 0 { // an even home slice gets one refund's worth: it holds its racer's refund
				feeder := userOn(s)
				mustPostAs(t, repo, svc, tbEarn(feeder, feeder+":game:1", refund))
				mustPostAs(t, repo, svc, spendEntry(feeder, feeder+":voucher:1", refund))
			}
		}
		held, gaps := total(endSlices(t, "end:redeemed")), endGapSum(t, "end:redeemed")
		var wg sync.WaitGroup
		gate := make(chan struct{})
		errs := make(chan error, len(racers))
		for _, u := range racers {
			wg.Go(func() {
				<-gate
				_, err := postAs(repo, svc, credit(u, ledger.TypeRefund, u+":refund:1", refund))
				errs <- err
			})
		}
		close(gate)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("refund refused: %v", err)
			}
		}
		taken := held - total(endSlices(t, "end:redeemed"))
		if missing := endGapSum(t, "end:redeemed") - gaps; taken+missing != len(racers)*refund {
			t.Fatalf("slices gave %d and gaps record %d, want %d refunded", taken, missing, len(racers)*refund)
		}
	}
	assertEndAccountsAddUp(t)
}

// TestEndSliceGapsAreAppendOnly: UPDATE, DELETE and TRUNCATE are refused by the trigger; a gap is
// for an end account only and always positive. Run in one transaction rolled back at the end, so
// the shared database's end accounts still add up.
func TestEndSliceGapsAreAppendOnly(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u := user(t)
	postEntry(t, service(t0), credit(u, ledger.TypeRefund, u+":refund:1", 5))
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	if err := tx.QueryRow(ctx, `SELECT id FROM point_entries WHERE rule_key = $1`, u+":refund:1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	code := func(q string, args ...any) string { // each statement in its own savepoint
		sp, err := tx.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = sp.Rollback(ctx) }()
		_, err = sp.Exec(ctx, q, args...)
		var pe *pgconn.PgError
		if errors.As(err, &pe) {
			return pe.Code
		}
		return fmt.Sprint(err)
	}
	for _, c := range []struct{ account, missing string }{{"budget:content", "5"}, {"end:redeemed", "0"}} {
		if got := code(`INSERT INTO end_slice_gaps (entry_id, account_id, missing) VALUES ($1, $2, `+c.missing+`)`, id, c.account); got != "23514" {
			t.Errorf("gap %+v: %s, want check_violation", c, got)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO end_slice_gaps (entry_id, account_id, missing) VALUES ($1, 'end:converted', 5)`, id); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`UPDATE end_slice_gaps SET missing = missing + 1`, `DELETE FROM end_slice_gaps`, `TRUNCATE end_slice_gaps`} {
		if got := code(q); got != "23001" {
			t.Errorf("%s: %s, want restrict_violation", q, got)
		}
	}
}

// TestEndSlicesSeededFromMoves: migration 00027 fills each end account from the moves already
// stored: the net spread like an approved credit, and an account the moves took more out of than
// they put in at 0 with gaps for its earliest moves out, so reconcile holds from the first run.
func TestEndSlicesSeededFromMoves(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	dsn := testpg.ScratchDB(t, "end_slices_seed")
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	m, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpTo(ctx, 26); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// Entries 1-5 of user u1; their moves: 1000 redeemed and 37 refunded, 20 expired then 30 and 40
	// out of end:expired (more out than in: net -50; the fixture's entry type is only for its sign).
	for i, e := range []struct {
		typ    string
		amount int
		from   string
		to     string
	}{
		{"spend", -1000, "user:u1:tripbuddy", "end:redeemed"},
		{"refund", 37, "end:redeemed", "user:u1:tripbuddy"},
		{"expiry", -20, "user:u1:tripbuddy", "end:expired"},
		{"refund", 30, "end:expired", "user:u1:tripbuddy"},
		{"refund", 40, "end:expired", "user:u1:tripbuddy"},
	} {
		key := fmt.Sprintf("seed:%d", i+1)
		exec(`INSERT INTO point_entries (user_id, type, amount, rule_key, action_day, reason, source_type, source_id, created_at)
		      VALUES ('u1', $1, $2, $3, '2026-11-23', 'Seed', 'test', $3, '2026-11-23T03:00:00Z')`, e.typ, e.amount, key)
		version := any(nil)
		if e.to == "end:redeemed" {
			version = 1
		}
		amount := max(e.amount, -e.amount)
		exec(`INSERT INTO entry_moves (entry_id, seq, from_account, to_account, funder, amount, rule_version, created_at)
		      SELECT id, 1, $2, $3, 'tripbuddy', $4, $5, created_at FROM point_entries WHERE rule_key = $1`, key, e.from, e.to, amount, version)
	}
	if _, err := m.UpTo(ctx, 27); err != nil {
		t.Fatal(err)
	}
	slices := func(account string) [ledger.Slices]int {
		var out [ledger.Slices]int
		rows, err := conn.QueryContext(ctx, `SELECT slice, balance FROM account_slices WHERE account_id = $1`, account)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		n := 0
		for rows.Next() {
			var s, b int
			if err := rows.Scan(&s, &b); err != nil {
				t.Fatal(err)
			}
			out[s] = b
			n++
		}
		if n != ledger.Slices {
			t.Fatalf("%s: %d slices", account, n)
		}
		return out
	}
	for account, want := range map[string][ledger.Slices]int{"end:redeemed": ledger.Spread(963), "end:expired": {}, "end:taken_back": {}, "end:converted": {}} {
		if got := slices(account); got != want {
			t.Errorf("%s = %v, want %v", account, got, want)
		}
	}
	var gaps string
	if err := conn.QueryRowContext(ctx, `SELECT string_agg(format('%s:%s:%s', e.rule_key, g.account_id, g.missing), ' ' ORDER BY g.entry_id)
		FROM end_slice_gaps g JOIN point_entries e ON e.id = g.entry_id`).Scan(&gaps); err != nil {
		t.Fatal(err)
	}
	if gaps != "seed:4:end:expired:30 seed:5:end:expired:20" {
		t.Errorf("seeded gaps %q", gaps)
	}
	for _, view := range []string{"v_end_account_mismatch", "v_account_mismatch"} {
		var n int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM `+view).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows, %v", view, n, err)
		}
	}
	if _, err := m.DownTo(ctx, 26); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM account_slices WHERE account_id LIKE 'end:%'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("after down: %d end slices, %v", n, err)
	}
}
