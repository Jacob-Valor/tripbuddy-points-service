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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
	reportpg "github.com/paperplanehq/tripbuddy-points-service/internal/report/pgrepo"
)

// admin connects as points_admin (the staff API), app as points_app (cmd/payables, cmd/reconcile,
// the voucher redeem), reporter as points_report (cmd/report): the tests also prove their grants.
// owner seeds vouchers, as the redeem code of intent 0034 will write them.
var admin, app, reporter, owner *pgxpool.Pool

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
		for _, role := range []string{"points_admin", "points_app", "points_report"} {
			if _, err := conn.ExecContext(ctx, fmt.Sprintf(`ALTER ROLE %s PASSWORD '%s'`, role, role)); err != nil {
				return err
			}
		}
		if owner, err = pgxpool.New(ctx, dsn); err != nil {
			return err
		}
		if app, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_app", "points_app")); err != nil {
			return err
		}
		if reporter, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_report", "points_report")); err != nil {
			return err
		}
		admin, err = pgxpool.New(ctx, testpg.WithUser(dsn, "points_admin", "points_admin"))
		return err
	}))
}

// at: 8 Dec 2026 10:00 Lao; November's statement is ready.
var at = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

var (
	nov    = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	inNov  = time.Date(2026, 11, 20, 5, 0, 0, 0, time.UTC)
	seq    atomic.Int64
	scanNo atomic.Int64
)

func vendor() string { return fmt.Sprintf("v_%d_%d", time.Now().UnixNano()%1_000_000_000, seq.Add(1)) }

func service() *payable.Service {
	return payable.NewService(pgrepo.New(admin), noSwitches{}, func() time.Time { return at })
}

// noSwitches: every kill switch on (payout.all is covered by the service's unit test; switching it
// off here would race the other tests of this package sharing the database).
type noSwitches struct{}

func (noSwitches) Off(context.Context, ...string) ([]string, error) { return nil, nil }

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// redeem seeds one redeemed wheel voucher of vendor (no spend entry; share = face value) received
// at received, the rows a redeem writes: reward snapshot, voucher, redeemed scan, closed voucher.
func redeem(t *testing.T, v string, share int64, received time.Time) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO reward_snapshots (reward_id, vendor_id, cost_points, face_value_lak, tripbuddy_share_lak,
			funded_by, min_bill_lak, min_age, version, updated_at) VALUES ($1, $2, 1000, 10000, 10000, 'tripbuddy', 0, 13, 1, $3)
			ON CONFLICT DO NOTHING`, "r_"+v, v, received); err != nil {
			return err
		}
		n := scanNo.Add(1)
		code := fmt.Sprintf("W%09d", n)
		scan := fmt.Sprintf("00000000-0000-0000-0000-%012d", n)
		if err := tx.QueryRow(ctx, `INSERT INTO vouchers (user_id, reward_id, vendor_id, code, cost_points, face_value_lak,
			tripbuddy_share_lak, funded_by, min_bill_lak, issued_at, expires_at, status)
			VALUES ('u1', $1, $2, $3, 0, $4, $4, 'wheel_budget', 0, $5::timestamptz - interval '1 hour', $5::timestamptz + interval '29 days', 'issued')
			RETURNING id`, "r_"+v, v, code, share, received).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO voucher_scans (scan_id, request_sha256, code, voucher_id, vendor_id, staff_user_id,
			bill_amount_lak, received_at, result) VALUES ($1, decode(repeat('ab', 32), 'hex'), $2, $3, $4, 'staff1', 100000, $5, 'redeemed')`,
			scan, code, id, v, received); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE vouchers SET status = 'redeemed', closed_at = $2, scan_id = $3, bill_amount_lak = 100000, received_at = $2 WHERE id = $1`,
			id, received, scan)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func owedLines(t *testing.T, v string) (n int, sum int64) {
	t.Helper()
	if err := owner.QueryRow(context.Background(), `SELECT count(*), COALESCE(sum(amount_lak), 0) FROM vendor_payable_entries
		WHERE account_id = $1 AND kind = 'owed'`, payable.AccountID(v)).Scan(&n, &sum); err != nil {
		t.Fatal(err)
	}
	return n, sum
}

func postAll(t *testing.T) {
	t.Helper()
	if _, err := payable.NewService(pgrepo.New(app), noSwitches{}, func() time.Time { return at }).PostOwed(context.Background(), 1000); err != nil {
		t.Fatal(err)
	}
}

// TestOwedLinesPostOncePerVoucher: the catch-up (as points_app, concurrently, again and again) and
// the redeem hook post exactly one owed line per redeemed voucher, its share, in its Lao month.
func TestOwedLinesPostOncePerVoucher(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v1, v2 := vendor(), vendor()
	redeem(t, v1, 10_000, inNov)
	redeem(t, v1, 5_000, time.Date(2026, 11, 30, 17, 30, 0, 0, time.UTC)) // 1 Dec 00:30 Lao: December's
	redeem(t, v2, 7_000, inNov)

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() {
			_, err := payable.NewService(pgrepo.New(app), noSwitches{}, func() time.Time { return at }).PostOwed(ctx, 1)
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
	postAll(t)
	if n, sum := owedLines(t, v1); n != 2 || sum != 15_000 {
		t.Errorf("v1: %d lines, %d LAK", n, sum)
	}
	if n, sum := owedLines(t, v2); n != 1 || sum != 7_000 {
		t.Errorf("v2: %d lines, %d LAK", n, sum)
	}
	var decLines int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM vendor_payable_entries WHERE account_id = $1 AND lao_month = '2026-12-01'`,
		payable.AccountID(v1)).Scan(&decLines); err != nil || decLines != 1 {
		t.Errorf("Lao month of a 00:30 Lao redeem: %d lines in December, %v", decLines, err)
	}
	var unit string
	if err := owner.QueryRow(ctx, `SELECT unit FROM point_accounts WHERE id = $1`, payable.AccountID(v1)).Scan(&unit); err != nil || unit != "lak" {
		t.Errorf("vendor account unit %q, %v", unit, err)
	}

	// The redeem hook, in the redeem's own transaction (points_app): a new voucher posts, a retry does not.
	v3 := vendor()
	id := redeem(t, v3, 3_000, inNov)
	for i, want := range []bool{true, false} {
		var posted bool
		err := pgx.BeginFunc(ctx, app, func(tx pgx.Tx) error {
			var err error
			posted, err = pgrepo.PostOwedForVoucher(ctx, tx, id, at)
			return err
		})
		if err != nil || posted != want {
			t.Errorf("hook call %d: posted %v, %v", i, posted, err)
		}
	}
	if n, sum := owedLines(t, v3); n != 1 || sum != 3_000 {
		t.Errorf("v3: %d lines, %d LAK", n, sum)
	}
}

// TestLinesAreAppendOnly: no role, not even the owner, changes or deletes a line, a decided request
// or a closed dispute; points_app cannot write requests.
func TestLinesAreAppendOnly(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v := vendor()
	redeem(t, v, 1_000, inNov)
	postAll(t)
	for _, q := range []string{
		`UPDATE vendor_payable_entries SET amount_lak = 1 WHERE account_id = '` + payable.AccountID(v) + `'`,
		`DELETE FROM vendor_payable_entries WHERE account_id = '` + payable.AccountID(v) + `'`,
		`TRUNCATE vendor_payable_entries CASCADE`,
		`TRUNCATE vendor_payment_requests CASCADE`,
	} {
		if _, err := owner.Exec(ctx, q); code(err) != "23001" {
			t.Errorf("%s: %v", q, err)
		}
	}
	if _, err := app.Exec(ctx, `INSERT INTO vendor_payment_requests (kind, account_id, month, amount_lak, bank_reference, reason, requested_by, created_at, status)
		VALUES ('payment', $1, '2026-11-01', 1, 'x', 'sneaky payment', 'app', now(), 'pending')`, payable.AccountID(v)); code(err) != "42501" {
		t.Errorf("points_app wrote a request: %v", err)
	}
	// An owed line must carry its voucher's key: a second key for one voucher is refused.
	if _, err := owner.Exec(ctx, `INSERT INTO vendor_payable_entries (account_id, kind, amount_lak, lao_month, idempotency_key, voucher_id, created_at)
		SELECT account_id, 'owed', amount_lak, lao_month, 'owed:x', voucher_id, now() FROM vendor_payable_entries WHERE account_id = $1`, payable.AccountID(v)); code(err) != "23514" {
		t.Errorf("bad key: %v", err)
	}
}

// TestPaymentNeedsASecondPersonOnPostgres: the service and the CHECK refuse the requester as
// approver; four concurrent approvals of payments that together exceed what is owed pay at most it.
func TestPaymentNeedsASecondPersonOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s := service()
	v := vendor()
	redeem(t, v, 10_000, inNov)
	redeem(t, v, 10_000, inNov)
	n := payable.NewRequest{Kind: payable.KindPayment, VendorID: v, Month: "2026-11", AmountLAK: 8_000, BankReference: "BCEL 001",
		Reason: "November statement", RequestedBy: "staff-a"}
	var ids []string
	for range 4 {
		r, err := s.RequestPayment(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
	}
	if _, err := s.Approve(ctx, ids[0], "staff-a"); code(err) != "SAME_APPROVER" {
		t.Fatalf("requester approved: %v", err)
	}
	if _, err := owner.Exec(ctx, `UPDATE vendor_payment_requests SET status = 'approved', decided_by = requested_by, decided_at = now() WHERE id = $1`, ids[0]); code(err) != "23514" {
		t.Errorf("CHECK let the requester approve: %v", err)
	}
	var wg sync.WaitGroup
	var approved atomic.Int32
	for _, id := range ids {
		wg.Go(func() {
			_, err := s.Approve(ctx, id, "staff-b")
			switch {
			case err == nil:
				approved.Add(1)
			case code(err) != "INSUFFICIENT_BALANCE" && code(err) != apperr.CodeBusy:
				t.Errorf("approve %s: %v", id, err)
			}
		})
	}
	wg.Wait()
	if approved.Load() != 2 {
		t.Errorf("approved %d payments of 8,000 against 20,000 owed", approved.Load())
	}
	var paid int64
	if err := owner.QueryRow(ctx, `SELECT COALESCE(-sum(amount_lak), 0) FROM vendor_payable_entries WHERE account_id = $1 AND kind = 'paid'`,
		payable.AccountID(v)).Scan(&paid); err != nil || paid != 16_000 {
		t.Errorf("paid %d, %v", paid, err)
	}
	var audits int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE subject_type = 'vendor_payment' AND action = 'vendor_payment.approved'
		AND subject_id = ANY($1)`, ids).Scan(&audits); err != nil || audits != 2 {
		t.Errorf("approval audits %d, %v", audits, err)
	}
}

// TestDisputeAndStatementOnPostgres: a dispute holds its line from payment; the statement adds up,
// lists the line as disputed, and its payable_now excludes it; closing releases it.
func TestDisputeAndStatementOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	s := service()
	v := vendor()
	a := redeem(t, v, 10_000, inNov)
	redeem(t, v, 2_500, inNov)
	d, err := s.OpenDispute(ctx, payable.NewDispute{VendorID: v, Month: "2026-11", VoucherID: &a, Reason: "vendor says not theirs", OpenedBy: "staff-a"})
	if err != nil || d.HeldLAK != 10_000 || !d.Late {
		t.Fatalf("dispute: %+v %v (8 Dec is after the 7th: late)", d, err)
	}
	if _, err := s.OpenDispute(ctx, payable.NewDispute{VendorID: v, Month: "2026-11", VoucherID: &a, Reason: "again the same", OpenedBy: "staff-b"}); code(err) != "DISPUTE_OPEN" {
		t.Errorf("second dispute: %v", err)
	}
	st, err := s.Statement(ctx, v, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if st.OwedLAK != 12_500 || st.OwedLines != 2 || st.ClosingLAK != 12_500 || st.DifferenceLAK != 0 || st.HeldLAK != 10_000 ||
		st.PayableNowLAK != 2_500 || !st.Ready || len(st.Disputes) != 1 || st.UnpostedVouchers != 0 {
		t.Errorf("statement: %+v", st)
	}
	disputed := 0
	for _, l := range st.Lines {
		if l.OpenDispute == d.ID && l.VoucherID == a {
			disputed++
		}
	}
	if disputed != 1 {
		t.Errorf("lines %+v", st.Lines)
	}
	n := payable.NewRequest{Kind: payable.KindPayment, VendorID: v, Month: "2026-11", AmountLAK: 2_501, BankReference: "BCEL 2",
		Reason: "November statement", RequestedBy: "staff-a"}
	if _, err := s.RequestPayment(ctx, n); code(err) != "INSUFFICIENT_BALANCE" {
		t.Errorf("payment over the held line: %v", err)
	}
	if _, err := s.CloseDispute(ctx, d.ID, "staff-b", "voucher scanned at their till"); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `UPDATE vendor_disputes SET reason = 'rewritten' WHERE id = $1`, d.ID); code(err) != "23001" {
		t.Errorf("closed dispute changed: %v", err)
	}
	r, err := s.RequestPayment(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(ctx, r.ID, "staff-b"); err != nil {
		t.Fatal(err)
	}
	st, err = s.Statement(ctx, v, "2026-11")
	if err != nil || st.PayableNowLAK != 12_500-2_501 || len(st.Payments) != 1 || st.Payments[0].Status != payable.StatusApproved {
		t.Errorf("after payment: %+v %v", st, err)
	}
	list, err := s.Vendors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range list {
		if x.VendorID == v {
			found = true
			if x.BalanceLAK != 12_500-2_501 || x.OwedLAK != 12_500 || x.PaidLAK != 2_501 || x.OpenDisputes != 0 || x.LastOwedMonth != "2026-11" {
				t.Errorf("vendor row %+v", x)
			}
		}
	}
	if !found {
		t.Error("vendor not listed")
	}
	if got, err := s.List(ctx, payable.Filter{VendorID: v, Status: payable.StatusApproved}); err != nil || len(got) != 1 {
		t.Errorf("list: %d %v", len(got), err)
	}
	if got, err := s.Disputes(ctx, payable.Filter{VendorID: v}); err != nil || len(got) != 1 || got[0].Status != payable.DisputeClosed {
		t.Errorf("disputes: %+v %v", got, err)
	}
}

// TestReconcileAndReportOnPostgres: as points_app the check passes when every voucher is posted and
// fails for a voucher left unposted past the window; the report's vendor lines add up as points_report.
func TestReconcileAndReportOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	postAll(t)
	check := func() payable.Check {
		t.Helper()
		c, err := payable.Reconcile(ctx, pgrepo.New(app), at)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := check(); !c.OK() || c.OwedTotal != c.RedeemedShare {
		t.Fatalf("all posted: %+v", c)
	}
	v := vendor()
	redeem(t, v, 4_000, at.Add(-time.Hour)) // inside the posting window
	if c := check(); !c.OK() || c.UnpostedShare != 4_000 {
		t.Errorf("recent voucher: %+v", c)
	}
	redeem(t, v, 6_000, inNov)
	if c := check(); c.OK() || c.StaleUnposted != 1 {
		t.Errorf("stale voucher: %+v", c)
	}
	postAll(t)
	c := check()
	if !c.OK() || c.OwedTotal != c.RedeemedShare {
		t.Errorf("after posting: %+v", c)
	}

	_, t1 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)
	rep, err := reportpg.New(reporter).VendorPayables(ctx, nov, t1)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Closing != rep.Opening+rep.Owed+rep.Paid+rep.Refunded || rep.Unposted != 0 || rep.Owed < 6_000 {
		t.Errorf("report vendor lines: %+v", rep)
	}
}

// TestExpiryAndLookupsOnPostgres: the expiry the reads apply in SQL (pending until created_at + 72 h,
// then expired by system at exactly that instant) and the one decisions apply, on Postgres; and the
// adapter answers not found for an unknown id, UUID or not, for requests and disputes alike. Runs
// last: the read expiry sweeps every pending request in the database.
func TestExpiryAndLookupsOnPostgres(t *testing.T) {
	testpg.DSN(t)
	ctx := context.Background()
	v := vendor()
	redeem(t, v, 20_000, inNov)
	now := at
	svc := payable.NewService(pgrepo.New(admin), noSwitches{}, func() time.Time { return now })
	req := func() payable.Request {
		t.Helper()
		r, err := svc.RequestPayment(ctx, payable.NewRequest{Kind: payable.KindPayment, VendorID: v, Month: "2026-11", AmountLAK: 1_000,
			BankReference: "BCEL-9", Reason: "November statement", RequestedBy: "staff-a"})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	audits := func(id string) (n int) {
		t.Helper()
		if err := owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE subject_type = 'vendor_payment' AND subject_id = $1 AND action = 'vendor_payment.expired' AND actor = 'system'`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Read expiry (ExpireVendorPayments): one second short of 72 h it is pending, at 72 h expired.
	a := req()
	now = a.CreatedAt.Add(payable.RequestTTL - time.Second)
	if got, err := svc.Get(ctx, a.ID); err != nil || got.Status != payable.StatusPending {
		t.Fatalf("get before 72 h: %+v %v", got, err)
	}
	now = a.CreatedAt.Add(payable.RequestTTL)
	got, err := svc.Get(ctx, a.ID)
	if err != nil || got.Status != payable.StatusExpired || got.DecidedBy != payable.SystemActor || got.DecidedAt == nil ||
		!got.DecidedAt.Equal(a.CreatedAt.Add(payable.RequestTTL)) || got.DecisionReason != payable.ExpiredReason || audits(a.ID) != 1 {
		t.Fatalf("get at 72 h: %+v %v (audits %d)", got, err, audits(a.ID))
	}
	for name, decide := range map[string]func() error{
		"approve": func() error { _, err := svc.Approve(ctx, a.ID, "staff-b"); return err },
		"reject":  func() error { _, err := svc.Reject(ctx, a.ID, "staff-b", "wrong bank"); return err },
	} {
		if err := decide(); code(err) != "VENDOR_PAYMENT_EXPIRED" {
			t.Errorf("%s an expired request: %v", name, err)
		}
	}

	// Decision expiry (decide): nobody read it first; the approval stores it as expired and refuses.
	now = at.Add(7 * 24 * time.Hour)
	b := req()
	now = b.CreatedAt.Add(payable.RequestTTL)
	if _, err := svc.Approve(ctx, b.ID, "staff-b"); code(err) != "VENDOR_PAYMENT_EXPIRED" {
		t.Fatalf("approve at 72 h: %v", err)
	}
	if got, err := svc.Get(ctx, b.ID); err != nil || got.Status != payable.StatusExpired || !got.DecidedAt.Equal(b.CreatedAt.Add(payable.RequestTTL)) || audits(b.ID) != 1 {
		t.Errorf("stored after the refused approval: %+v %v (audits %d)", got, err, audits(b.ID))
	}
	var lines int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM vendor_payable_entries WHERE request_id IN ($1::uuid, $2::uuid)`, a.ID, b.ID).Scan(&lines); err != nil || lines != 0 {
		t.Errorf("an expired request has %d lines (%v)", lines, err)
	}

	for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
		if _, err := svc.Get(ctx, id); code(err) != "NOT_FOUND" {
			t.Errorf("get %s: %v", id, err)
		}
		if _, err := svc.Approve(ctx, id, "staff-b"); code(err) != "NOT_FOUND" {
			t.Errorf("approve %s: %v", id, err)
		}
		if _, err := svc.Reject(ctx, id, "staff-b", "wrong bank"); code(err) != "NOT_FOUND" {
			t.Errorf("reject %s: %v", id, err)
		}
		if _, err := svc.CloseDispute(ctx, id, "staff-a", "bill checked"); code(err) != "NOT_FOUND" {
			t.Errorf("close dispute %s: %v", id, err)
		}
	}
	if _, err := svc.OpenDispute(ctx, payable.NewDispute{VendorID: vendor(), Month: "2026-11", Reason: "never redeemed here", OpenedBy: "staff-a"}); code(err) != "NOT_FOUND" {
		t.Errorf("dispute for a vendor with no voucher: %v", err)
	}
}
