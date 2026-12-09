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
	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// pool connects as points_admin, the staff API's role, so the tests also prove its grants.
var pool, owner *pgxpool.Pool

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
		if _, err := conn.ExecContext(ctx, `ALTER ROLE points_admin PASSWORD 'points_admin'`); err != nil {
			return err
		}
		if owner, err = pgxpool.New(ctx, dsn); err != nil {
			return err
		}
		pool, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_admin", "points_admin"))
		return err
	}))
}

var at = time.Date(2026, 11, 24, 2, 0, 0, 0, time.UTC)

var seq atomic.Int64

func user() string { return fmt.Sprintf("u-adj-%d-%d", time.Now().UnixNano(), seq.Add(1)) }

func newRepo() *pgrepo.Repo {
	return pgrepo.New(pool, ledger.NewService(ledgerpg.New(pool), nil, earn.Default, func() time.Time { return at }))
}

func services() *adjust.Service {
	return adjust.NewService(newRepo(), adjust.Settings{ApprovalThreshold: 1000}, func() time.Time { return at })
}

func count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func TestApproveFlowOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()

	r, err := svc.Request(ctx, adjust.NewRequest{UserID: u, Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	if r.ID == "" || r.Status != adjust.StatusPending || !r.RequestedAt.Equal(at) {
		t.Fatalf("request = %+v", r)
	}
	got, err := svc.Approve(ctx, r.ID, "staff-b", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != adjust.StatusApproved || got.EntryID == nil || got.DecidedBy != "staff-b" {
		t.Fatalf("approved = %+v", got)
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE rule_key = $1 AND type = 'admin' AND amount = 2000`, "adjustment:"+r.ID); n != 1 {
		t.Errorf("entries = %d", n)
	}
	if n := count(t, `SELECT balance FROM wallets WHERE user_id = $1`, u); n != 2000 {
		t.Errorf("balance = %d", n)
	}
	if n := count(t, `SELECT count(*) FROM audit_log WHERE subject_id = $1 AND after IS NOT NULL`, r.ID); n != 2 {
		t.Errorf("audit rows = %d", n)
	}
	if n := count(t, `SELECT count(*) FROM v_wallet_ledger_mismatch WHERE user_id = $1`, u); n != 0 {
		t.Errorf("wallet and ledger disagree for %s", u)
	}

	listed, err := svc.List(ctx, adjust.Filter{UserID: u})
	if err != nil || len(listed) != 1 || listed[0].ID != r.ID || listed[0].Status != adjust.StatusApproved {
		t.Errorf("list = %+v %v", listed, err)
	}
	if _, err := svc.Get(ctx, "not-a-uuid"); err == nil {
		t.Error("get of a bad id succeeded")
	}
}

// failingAudit is a repo whose transactions write requests normally but fail every audit write.
type failingAudit struct{ adjust.Repo }

func (f failingAudit) InTx(ctx context.Context, fn func(adjust.Tx) error) error {
	return f.Repo.InTx(ctx, func(tx adjust.Tx) error { return fn(auditDown{tx}) })
}

type auditDown struct{ adjust.Tx }

func (auditDown) Audit(context.Context, audit.Entry) error { return errors.New("audit down") }

func TestAuditFailureRollsBackOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	r, err := services().Request(ctx, adjust.NewRequest{UserID: u, Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	broken := adjust.NewService(failingAudit{newRepo()}, adjust.Settings{ApprovalThreshold: 1000}, func() time.Time { return at })
	if _, err := broken.Approve(ctx, r.ID, "staff-b", ""); err == nil {
		t.Fatal("approve without audit succeeded")
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1`, u); n != 0 {
		t.Errorf("entries = %d after rollback", n)
	}
	if n := count(t, `SELECT count(*) FROM adjustment_requests WHERE id = $1 AND status = 'pending'`, r.ID); n != 1 {
		t.Error("request no longer pending after rollback")
	}
}

func TestConcurrentApprovalsPostOneEntry(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	r, err := svc.Request(ctx, adjust.NewRequest{UserID: u, Amount: 5000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Go(func() {
			_, err := svc.Approve(ctx, r.ID, fmt.Sprintf("staff-%d", i+2), "")
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("approve: %v", err)
		}
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1`, u); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
}

func TestDatabaseGuards(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	r, err := services().Request(ctx, adjust.NewRequest{UserID: user(), Amount: 3000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `UPDATE adjustment_requests SET status = 'rejected', decided_by = requested_by, decided_at = now() WHERE id = $1`, r.ID)
	if pgCode(err) != "23514" {
		t.Errorf("self-decision: err = %v, want check_violation", err)
	}
	for _, q := range []string{`UPDATE audit_log SET reason = 'changed later'`, `DELETE FROM audit_log`} {
		if _, err := owner.Exec(ctx, q); pgCode(err) != "23001" {
			t.Errorf("%s: err = %v, want restrict_violation", q, err)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM point_entries`); pgCode(err) != "42501" {
		t.Errorf("points_admin delete entries: err = %v, want insufficient_privilege", err)
	}
	if _, err := pool.Exec(ctx, `SELECT 1 FROM inbound_events LIMIT 1`); pgCode(err) != "42501" {
		t.Errorf("points_admin reads events: err = %v, want insufficient_privilege", err)
	}
}

// Migration 00017's CHECKs: a requester closes their own request only as withdrawn, only the
// requester withdraws, only the system expires, and an expired request has no ledger entry.
func TestStatusChecksOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	small, err := services().Request(ctx, adjust.NewRequest{UserID: user(), Amount: 100, Reason: "event prize", RequestedBy: "staff-z"})
	if err != nil || small.EntryID == nil {
		t.Fatalf("small request: %+v %v", small, err)
	}
	for _, c := range []struct {
		name, set string
		ok        bool
	}{
		{"requester rejects", `status = 'rejected', decided_by = requested_by`, false},
		{"requester withdraws", `status = 'withdrawn', decided_by = requested_by, decision_reason = 'typo in amount'`, true},
		{"another person withdraws", `status = 'withdrawn', decided_by = 'staff-b'`, false},
		{"system expires", `status = 'expired', decided_by = 'system'`, true},
		{"staff expires", `status = 'expired', decided_by = 'staff-b'`, false},
		{"expired with an entry", `status = 'expired', decided_by = 'system', entry_id = $2`, false},
	} {
		r, err := services().Request(ctx, adjust.NewRequest{UserID: user(), Amount: 3000, Reason: "event prize", RequestedBy: "staff-a"})
		if err != nil {
			t.Fatal(err)
		}
		args := []any{r.ID}
		if strings.Contains(c.set, "$2") {
			args = append(args, *small.EntryID)
		}
		_, err = pool.Exec(ctx, `UPDATE adjustment_requests SET `+c.set+`, decided_at = now() WHERE id = $1`, args...)
		if c.ok && err != nil || !c.ok && pgCode(err) != "23514" {
			t.Errorf("%s: err = %v, want ok = %v (else check_violation)", c.name, err, c.ok)
		}
	}
}

func servicesAt(d time.Duration) *adjust.Service {
	return adjust.NewService(newRepo(), adjust.Settings{ApprovalThreshold: 1000}, func() time.Time { return at.Add(d) })
}

// A read 72 h after the request expires it in one transaction with its audit row: the row says
// expired by system at requested_at + 72 h, the ledger has nothing for it, and a second read
// writes nothing more. With the audit write failing, the expiry rolls back with it.
func TestReadExpiresStaleOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	r, err := services().Request(ctx, adjust.NewRequest{UserID: u, Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	broken := adjust.NewService(failingAudit{newRepo()}, adjust.Settings{ApprovalThreshold: 1000}, func() time.Time { return at.Add(adjust.RequestTTL) })
	if _, err := broken.List(ctx, adjust.Filter{UserID: u}); err == nil {
		t.Fatal("list with a failing audit succeeded")
	}
	if n := count(t, `SELECT count(*) FROM adjustment_requests WHERE id = $1 AND status = 'pending'`, r.ID); n != 1 {
		t.Fatal("expiry kept without its audit row")
	}

	svc := servicesAt(adjust.RequestTTL)
	listed, err := svc.List(ctx, adjust.Filter{UserID: u})
	if err != nil || len(listed) != 1 || listed[0].Status != adjust.StatusExpired {
		t.Fatalf("list = %+v %v", listed, err)
	}
	if n := count(t, `SELECT count(*) FROM adjustment_requests WHERE id = $1 AND decided_by = 'system' AND entry_id IS NULL
		AND decided_at = requested_at + interval '72 hours' AND decision_reason = $2`, r.ID, adjust.ExpiredReason); n != 1 {
		t.Error("stored expiry is not system at requested_at + 72 h without an entry")
	}
	if _, err := svc.Get(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, `SELECT count(*) FROM audit_log WHERE subject_id = $1 AND action = 'adjustment.expired' AND actor = 'system'`, r.ID); n != 1 {
		t.Errorf("expiry audit rows = %d, want 1", n)
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1`, u); n != 0 {
		t.Errorf("entries for an expired request = %d", n)
	}
}

// A decision at 72 h is refused, yet the expiry it found is committed (the refusal is returned
// after the transaction, not from it). A withdrawal writes no entry either.
func TestDecisionsOnClosedRequestsOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	old, err := services().Request(ctx, adjust.NewRequest{UserID: u, Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = servicesAt(adjust.RequestTTL).Approve(ctx, old.ID, "staff-b", "")
	if ae, ok := apperr.As(err); !ok || ae.Code != "ADJUSTMENT_EXPIRED" {
		t.Fatalf("approve at 72 h: %v", err)
	}
	if n := count(t, `SELECT count(*) FROM adjustment_requests WHERE id = $1 AND status = 'expired'`, old.ID); n != 1 {
		t.Error("expiry rolled back with the refusal")
	}
	if n := count(t, `SELECT count(*) FROM audit_log WHERE subject_id = $1 AND action = 'adjustment.expired'`, old.ID); n != 1 {
		t.Errorf("expiry audit rows = %d", n)
	}

	r, err := services().Request(ctx, adjust.NewRequest{UserID: u, Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := services().Reject(ctx, r.ID, "staff-a", "typo in amount")
	if err != nil || got.Status != adjust.StatusWithdrawn {
		t.Fatalf("withdraw: %+v %v", got, err)
	}
	if _, err := services().Approve(ctx, r.ID, "staff-b", ""); err == nil {
		t.Error("approving a withdrawn request succeeded")
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1`, u); n != 0 {
		t.Errorf("entries = %d, want 0", n)
	}
}

// AdjustTotals counts only pending and approved requests: rejected, withdrawn and expired ones moved
// no points and leave the threshold sums.
func TestTotalsCountOnlyOpenAndApprovedOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	for status, set := range map[string]string{
		adjust.StatusPending:   ``,
		adjust.StatusRejected:  `, decided_by = 'staff-b'`,
		adjust.StatusWithdrawn: `, decided_by = requested_by`,
		adjust.StatusExpired:   `, decided_by = 'system'`,
	} {
		u := user()
		r, err := services().Request(ctx, adjust.NewRequest{UserID: u, Amount: 1500, Reason: "event prize", RequestedBy: u + "-staff"})
		if err != nil {
			t.Fatal(err)
		}
		if status != adjust.StatusPending {
			if _, err := owner.Exec(ctx, `UPDATE adjustment_requests SET status = $2, decided_at = requested_at`+set+` WHERE id = $1`, r.ID, status); err != nil {
				t.Fatal(err)
			}
		}
		var userSum, mine int
		err = newRepo().InTx(ctx, func(tx adjust.Tx) (err error) {
			userSum, mine, err = tx.Totals(ctx, u, u+"-staff", at.Add(-24*time.Hour), earn.LaoMidnight(at))
			return err
		})
		want := 0
		if status == adjust.StatusPending {
			want = 1500
		}
		if err != nil || userSum != want || mine != want {
			t.Errorf("%s: totals %d and %d, want %d (%v)", status, userSum, mine, want, err)
		}
	}
}

// Decide writes only a pending row: a decision that arrives for a row already decided (the lock was
// skipped or lost) is refused and leaves the stored decision as it was.
func TestDecideRefusesDecidedRow(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	svc := services()
	r, err := svc.Request(ctx, adjust.NewRequest{UserID: user(), Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := svc.Approve(ctx, r.ID, "staff-b", "")
	if err != nil {
		t.Fatal(err)
	}
	late := approved
	late.Status, late.DecidedBy, late.DecisionReason, late.EntryID = adjust.StatusRejected, "staff-c", "not eligible", nil
	err = newRepo().InTx(ctx, func(tx adjust.Tx) error {
		_, err := tx.Decide(ctx, late)
		return err
	})
	if err == nil {
		t.Fatal("deciding an approved row again succeeded")
	}
	if n := count(t, `SELECT count(*) FROM adjustment_requests WHERE id = $1 AND status = 'approved' AND decided_by = 'staff-b' AND entry_id IS NOT NULL`, r.ID); n != 1 {
		t.Errorf("stored decision changed")
	}
}

// Two 600-point requests for one user at the same moment: the advisory lock makes the second see
// the first, so exactly one applies at once and the other waits for a second person (Spec §6 sums).
func TestConcurrentSmallRequestsRespectUserSum(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	u := user()
	svc := services()
	var wg sync.WaitGroup
	results := make(chan adjust.Request, 2)
	for i := range 2 {
		wg.Go(func() {
			// Requesters unique to this run: their daily sums persist in the shared test database.
			r, err := svc.Request(ctx, adjust.NewRequest{UserID: u, Amount: 600, Reason: "event prize", RequestedBy: fmt.Sprintf("%s-staff-%d", u, i)})
			if err != nil {
				t.Error(err)
			}
			results <- r
		})
	}
	wg.Wait()
	close(results)
	statuses := map[string]int{}
	for r := range results {
		statuses[r.Status]++
	}
	if statuses[adjust.StatusApproved] != 1 || statuses[adjust.StatusPending] != 1 {
		t.Errorf("statuses = %v, want one approved and one pending", statuses)
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND approval_id IS NULL`, u); n != 1 {
		t.Errorf("self-applied entries = %d", n)
	}
}

func TestApprovedEntryCarriesApprovalID(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	svc := services()
	r, err := svc.Request(ctx, adjust.NewRequest{UserID: user(), Amount: 1500, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, r.ID, "staff-b", ""); err != nil {
		t.Fatal(err)
	}
	if n := count(t, `SELECT count(*) FROM point_entries WHERE rule_key = $1 AND approval_id = $2`, "adjustment:"+r.ID, r.ID); n != 1 {
		t.Errorf("entry with approval_id = %d", n)
	}
}

// A lock timeout is the database giving up, not a fault: the staff API answers 503, never a raw 500.
func TestLockTimeoutIsBusy(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	r, err := services().Request(ctx, adjust.NewRequest{UserID: user(), Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := pool.Config().Copy()
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "200ms"
	fast, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer fast.Close()
	holder, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `SELECT 1 FROM adjustment_requests WHERE id = $1 FOR UPDATE`, r.ID); err != nil {
		t.Fatal(err)
	}
	svc := adjust.NewService(pgrepo.New(fast, ledger.NewService(ledgerpg.New(fast), nil, earn.Default, nil)),
		adjust.Settings{ApprovalThreshold: 1000}, nil)
	_, err = svc.Approve(ctx, r.ID, "staff-b", "")
	if ae, ok := apperr.As(err); !ok || ae.Kind != apperr.Busy {
		t.Fatalf("err = %v, want apperr.Busy", err)
	}
}

// TestApprovedAdjustmentMovesInShadow: with ledger.funder_shadow on, an approved staff credit,
// written as points_admin, moves budget:system -> the user's TripBuddy account in its transaction
// (intent 0033).
func TestApprovedAdjustmentMovesInShadow(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	set := func(off bool) error {
		_, err := owner.Exec(ctx, `UPDATE kill_switches SET off = $1 WHERE key = 'ledger.funder_shadow'`, off)
		return err
	}
	if err := set(false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := set(true); err != nil {
			t.Error(err)
		}
	})
	u := user()
	svc := services()
	r, err := svc.Request(ctx, adjust.NewRequest{UserID: u, Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, r.ID, "staff-b", ""); err != nil {
		t.Fatal(err)
	}
	if n := count(t, `SELECT count(*) FROM entry_moves m JOIN point_entries e ON e.id = m.entry_id
		WHERE e.rule_key = $1 AND m.seq = 1 AND m.from_account = 'budget:system' AND m.to_account = $2
		  AND m.funder = 'tripbuddy' AND m.amount = 2000 AND m.rule_version IS NULL`,
		"adjustment:"+r.ID, "user:"+u+":tripbuddy"); n != 1 {
		t.Fatalf("moves of the approved credit = %d, want 1", n)
	}
}

// TestApprovedDebitMovesEndSlice: with ledger.funder_shadow on, an approved staff debit, written as
// points_admin, finishes in the user's home slice of end:taken_back in its transaction (intent 0036).
func TestApprovedDebitMovesEndSlice(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	set := func(off bool) error {
		_, err := owner.Exec(ctx, `UPDATE kill_switches SET off = $1 WHERE key = 'ledger.funder_shadow'`, off)
		return err
	}
	// 00022 refuses the switch on while funder_accounts holds rows (another test's shadow run); the
	// restart runbook clears them as the schema owner.
	if _, err := owner.Exec(ctx, `DELETE FROM funder_accounts`); err != nil {
		t.Fatal(err)
	}
	if err := set(false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := set(true); err != nil {
			t.Error(err)
		}
	})
	u := user()
	home := ledger.HomeSlice(u)
	slice := func() int {
		return count(t, `SELECT balance FROM account_slices WHERE account_id = 'end:taken_back' AND slice = $1`, home)
	}
	svc := services()
	for _, amount := range []int{2000, -1500} {
		r, err := svc.Request(ctx, adjust.NewRequest{UserID: u, Amount: amount, Reason: "event prize correction", RequestedBy: "staff-a"})
		if err != nil {
			t.Fatal(err)
		}
		before := slice()
		if _, err := svc.Approve(ctx, r.ID, "staff-b", ""); err != nil {
			t.Fatal(err)
		}
		if want := before + max(-amount, 0); slice() != want {
			t.Errorf("approved %d: end:taken_back slice %d = %d, want %d", amount, home, slice(), want)
		}
	}
	if n := count(t, `SELECT count(*) FROM v_end_account_mismatch`); n != 0 {
		t.Errorf("%d end accounts disagree with their moves", n)
	}
}
