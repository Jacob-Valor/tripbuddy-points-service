package pgrepo_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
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
	got, err := svc.Approve(ctx, r.ID, "staff-b")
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
	if _, err := broken.Approve(ctx, r.ID, "staff-b"); err == nil {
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
			_, err := svc.Approve(ctx, r.ID, fmt.Sprintf("staff-%d", i+2))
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
	approved, err := svc.Approve(ctx, r.ID, "staff-b")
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
	if _, err := svc.Approve(ctx, r.ID, "staff-b"); err != nil {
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
	_, err = svc.Approve(ctx, r.ID, "staff-b")
	if ae, ok := apperr.As(err); !ok || ae.Kind != apperr.Busy {
		t.Fatalf("err = %v, want apperr.Busy", err)
	}
}
