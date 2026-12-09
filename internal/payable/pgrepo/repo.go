// Package pgrepo implements payable.Repo with pgx and sqlc (payabledb, from db/queries/payable.sql).
package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/paperplanehq/tripbuddy-points-service/internal/audit/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable/pgrepo/payabledb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Repo reads vendor accounts from the pool and runs the write transactions: request, dispute,
// account line and audit row share one.
type Repo struct {
	pool *pgxpool.Pool
	q    *payabledb.Queries
}

var (
	_ payable.Repo    = (*Repo)(nil)
	_ payable.Checker = (*Repo)(nil)
)

func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool, q: payabledb.New(pool)} }

// PostOwedForVoucher posts the owed line of one redeemed voucher inside the caller's transaction:
// the voucher redeem (intent 0034) calls it right after it marks the voucher redeemed, so the line
// commits with the redeem. It adds the vendor's account on its first voucher. false: nothing posted
// (the voucher is not redeemed, its vendor id is outside the grammar, or the line exists already: a
// retry is a no-op).
func PostOwedForVoucher(ctx context.Context, tx pgx.Tx, voucherID int64, now time.Time) (bool, error) {
	n, err := postOwed(ctx, payabledb.New(tx), pgtype.Text{}, pgtype.Int8{Int64: voucherID, Valid: true}, now, 1)
	return n == 1, err
}

func postOwed(ctx context.Context, q *payabledb.Queries, vendor pgtype.Text, voucher pgtype.Int8, now time.Time, limit int) (int, error) {
	if err := q.EnsureVendorAccounts(ctx, payabledb.EnsureVendorAccountsParams{VendorID: vendor, VoucherID: voucher}); err != nil {
		return 0, err
	}
	ids, err := q.PostOwed(ctx, payabledb.PostOwedParams{Now: ts(now), VendorID: vendor, VoucherID: voucher, RowLimit: int32(limit)}) //nolint:gosec // callers pass small batches
	return len(ids), err
}

// PostOwed posts up to limit owed lines of any vendor in one transaction.
func (r *Repo) PostOwed(ctx context.Context, now time.Time, limit int) (int, error) {
	var n int
	err := pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		var err error
		n, err = postOwed(ctx, payabledb.New(t), pgtype.Text{}, pgtype.Int8{}, now, limit)
		return err
	})
	return n, pgutil.Busy(ctx, err)
}

func (r *Repo) Vendors(ctx context.Context) ([]payable.Vendor, error) {
	rows, err := r.q.ListVendors(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]payable.Vendor, 0, len(rows))
	for _, v := range rows {
		x := payable.Vendor{VendorID: payable.VendorOf(v.ID), AccountID: v.ID, BalanceLAK: v.Balance, OwedLAK: v.Owed, PaidLAK: v.Paid,
			RefundedLAK: v.Refunded, HeldLAK: v.Held, OpenDisputes: int(v.OpenDisputes), PendingPayments: int(v.PendingPayments),
			PendingLAK: v.PendingLak}
		if v.LastOwedMonth.Valid {
			x.LastOwedMonth = payable.FormatMonth(v.LastOwedMonth.Time)
		}
		out = append(out, x)
	}
	return out, nil
}

func (r *Repo) Exists(ctx context.Context, vendor string) (bool, error) {
	ok, err := r.q.VendorExists(ctx, vendor)
	return ok, pgutil.Busy(ctx, err)
}

func (r *Repo) Get(ctx context.Context, id string) (payable.Request, bool, error) {
	req, ok, err := get(ctx, id, r.q.GetVendorPayment)
	return req, ok, pgutil.Busy(ctx, err)
}

func (r *Repo) List(ctx context.Context, f payable.Filter) ([]payable.Request, error) {
	rows, err := r.q.ListVendorPayments(ctx, payabledb.ListVendorPaymentsParams{
		Status: text(f.Status), AccountID: account(f.VendorID), Month: month(f.Month), RowLimit: int32(f.Limit), //nolint:gosec // capped at 200
	})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	return toRequests(rows), nil
}

func (r *Repo) Disputes(ctx context.Context, f payable.Filter) ([]payable.Dispute, error) {
	rows, err := r.q.ListDisputes(ctx, payabledb.ListDisputesParams{
		Status: text(f.Status), AccountID: account(f.VendorID), Month: month(f.Month), RowLimit: int32(f.Limit), //nolint:gosec // capped at 200
	})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	return toDisputes(rows), nil
}

// StatementData reads the totals, lines, disputes, payments and what may be paid in one read-only
// snapshot, so the statement adds up even while vouchers are redeemed.
func (r *Repo) StatementData(ctx context.Context, vendor string, m time.Time) (payable.StatementData, error) {
	var out payable.StatementData
	acc := payable.AccountID(vendor)
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, r.pool, opts, func(t pgx.Tx) error {
		q := r.q.WithTx(t)
		tot, err := q.StatementTotals(ctx, payabledb.StatementTotalsParams{Month: date(m), AccountID: acc})
		if err != nil {
			return err
		}
		out.Opening, out.Owed, out.OwedLines, out.Paid, out.Refunded, out.Closing = tot.Opening, tot.Owed, int(tot.OwedLines), tot.Paid, tot.Refunded, tot.Closing
		lines, err := q.StatementLines(ctx, payabledb.StatementLinesParams{AccountID: acc, Month: date(m)})
		if err != nil {
			return err
		}
		for _, l := range lines {
			line := payable.Line{VoucherID: l.VoucherID, RewardID: l.RewardID, ReceivedAt: l.ReceivedAt.Time.UTC(), BillAmountLAK: l.BillAmountLak,
				FaceValueLAK: l.FaceValueLak, ShareLAK: l.ShareLak, FundedBy: l.FundedBy}
			if l.OpenDispute.Valid {
				line.OpenDispute = l.OpenDispute.String()
			}
			out.Lines = append(out.Lines, line)
		}
		disputes, err := q.ListDisputes(ctx, payabledb.ListDisputesParams{AccountID: text(acc), Month: date(m), RowLimit: payable.MaxListLimit})
		if err != nil {
			return err
		}
		out.Disputes = toDisputes(disputes)
		payments, err := q.ListVendorPayments(ctx, payabledb.ListVendorPaymentsParams{AccountID: text(acc), Month: date(m), RowLimit: payable.MaxListLimit})
		if err != nil {
			return err
		}
		out.Payments = toRequests(payments)
		from, to := earn.LaoMonthBounds(m)
		un, err := q.StatementUnposted(ctx, payabledb.StatementUnpostedParams{VendorID: vendor, StartAt: ts(from), EndAt: ts(to)})
		if err != nil {
			return err
		}
		out.UnpostedVouchers, out.UnpostedLAK = int(un.Vouchers), un.ShareLak
		out.Payable, err = payableOf(ctx, q, vendor, m)
		return err
	})
	return out, pgutil.Busy(ctx, err)
}

func payableOf(ctx context.Context, q *payabledb.Queries, vendor string, m time.Time) (payable.Payable, error) {
	p, err := q.VendorPayable(ctx, payabledb.VendorPayableParams{Month: date(m), AccountID: payable.AccountID(vendor)})
	return payable.Payable{OwedThrough: p.OwedThrough, Paid: p.Paid, Refunded: p.Refunded, Balance: p.Balance, Held: p.Held}, err
}

// Check is cmd/reconcile's vendor payable check (as points_app).
func (r *Repo) Check(ctx context.Context, postedBy time.Time) (payable.Check, error) {
	c, err := r.q.VendorPayableCheck(ctx, ts(postedBy))
	if err != nil {
		return payable.Check{}, pgutil.Busy(ctx, err)
	}
	return payable.Check{OwedTotal: c.OwedTotal, RedeemedShare: c.RedeemedShare, UnpostedShare: c.UnpostedShare,
		StaleUnposted: int(c.StaleUnposted), OwedMismatches: int(c.OwedMismatches), PaymentMismatches: int(c.PaymentMismatches),
		NegativeVendors: int(c.NegativeVendors)}, nil
}

func (r *Repo) InTx(ctx context.Context, fn func(payable.Tx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(tx{q: payabledb.New(t), Writer: auditpg.NewWriter(t)})
	}))
}

type tx struct {
	q *payabledb.Queries
	auditpg.Writer
}

func (t tx) LockVendor(ctx context.Context, vendor string) (bool, error) {
	row, err := t.q.LockVendor(ctx, payable.AccountID(vendor))
	return row.Found, err
}

func (t tx) PostOwed(ctx context.Context, vendor string, now time.Time) (int, error) {
	total := 0
	for {
		n, err := postOwed(ctx, t.q, text(vendor), pgtype.Int8{}, now, 1000)
		total += n
		if err != nil || n < 1000 {
			return total, err
		}
	}
}

func (t tx) Payable(ctx context.Context, vendor string, m time.Time) (payable.Payable, error) {
	return payableOf(ctx, t.q, vendor, m)
}

func (t tx) Insert(ctx context.Context, r payable.Request) (payable.Request, error) {
	row, err := t.q.InsertVendorPayment(ctx, payabledb.InsertVendorPaymentParams{
		Kind: r.Kind, AccountID: payable.AccountID(r.VendorID), Month: month(r.Month), AmountLak: r.AmountLAK,
		BankReference: r.BankReference, Reason: r.Reason, RequestedBy: r.RequestedBy, CreatedAt: ts(r.CreatedAt),
	})
	return toRequest(row), err
}

func (t tx) Lock(ctx context.Context, id string) (payable.Request, bool, error) {
	return get(ctx, id, t.q.LockVendorPayment)
}

func (t tx) Decide(ctx context.Context, r payable.Request) (payable.Request, error) {
	var id pgtype.UUID
	if err := id.Scan(r.ID); err != nil {
		return payable.Request{}, err
	}
	p := payabledb.DecideVendorPaymentParams{ID: id, Status: r.Status, DecidedBy: text(r.DecidedBy), DecisionReason: text(r.DecisionReason)}
	if r.DecidedAt != nil {
		p.DecidedAt = ts(*r.DecidedAt)
	}
	row, err := t.q.DecideVendorPayment(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return payable.Request{}, errors.New("vendor payment request was not pending")
	}
	if err != nil {
		return payable.Request{}, err
	}
	return toRequest(row), nil
}

func (t tx) Expire(ctx context.Context, now time.Time, ttl time.Duration, reason string) ([]payable.Request, error) {
	rows, err := t.q.ExpireVendorPayments(ctx, payabledb.ExpireVendorPaymentsParams{
		Ttl: pgtype.Interval{Microseconds: ttl.Microseconds(), Valid: true}, Reason: reason, Cutoff: ts(now.Add(-ttl)),
	})
	if err != nil {
		return nil, err
	}
	return toRequests(rows), nil
}

func (t tx) AppendEntry(ctx context.Context, e payable.Entry) error {
	var id pgtype.UUID
	if err := id.Scan(e.RequestID); err != nil {
		return err
	}
	return t.q.InsertPaymentEntry(ctx, payabledb.InsertPaymentEntryParams{AccountID: payable.AccountID(e.VendorID), Kind: e.Kind,
		AmountLak: e.AmountLAK, LaoMonth: date(e.LaoMonth), RequestID: id, CreatedAt: ts(e.CreatedAt)})
}

func (t tx) OwedLine(ctx context.Context, voucherID int64) (payable.OwedLine, bool, error) {
	row, err := t.q.OwedLine(ctx, pgtype.Int8{Int64: voucherID, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return payable.OwedLine{}, false, nil
	}
	if err != nil {
		return payable.OwedLine{}, false, err
	}
	return payable.OwedLine{VendorID: payable.VendorOf(row.AccountID), LaoMonth: row.LaoMonth.Time, AmountLAK: row.AmountLak}, true, nil
}

func (t tx) InsertDispute(ctx context.Context, d payable.Dispute) (payable.Dispute, error) {
	p := payabledb.InsertDisputeParams{AccountID: payable.AccountID(d.VendorID), Month: month(d.Month), HeldLak: d.HeldLAK,
		Reason: d.Reason, OpenedBy: d.OpenedBy, OpenedAt: ts(d.OpenedAt)}
	if d.VoucherID != nil {
		p.VoucherID = pgtype.Int8{Int64: *d.VoucherID, Valid: true}
	}
	row, err := t.q.InsertDispute(ctx, p)
	if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "vendor_disputes_one_open_idx" {
		return payable.Dispute{}, payable.ErrDisputeOpen
	}
	return toDispute(row), err
}

func (t tx) LockDispute(ctx context.Context, id string) (payable.Dispute, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return payable.Dispute{}, false, nil
	}
	row, err := t.q.LockDispute(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return payable.Dispute{}, false, nil
	}
	if err != nil {
		return payable.Dispute{}, false, err
	}
	return toDispute(row), true, nil
}

func (t tx) CloseDispute(ctx context.Context, d payable.Dispute) (payable.Dispute, error) {
	var id pgtype.UUID
	if err := id.Scan(d.ID); err != nil {
		return payable.Dispute{}, err
	}
	p := payabledb.CloseDisputeParams{ID: id, ClosedBy: text(d.ClosedBy), Resolution: text(d.Resolution)}
	if d.ClosedAt != nil {
		p.ClosedAt = ts(*d.ClosedAt)
	}
	row, err := t.q.CloseDispute(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return payable.Dispute{}, errors.New("vendor dispute was not open")
	}
	return toDispute(row), err
}

// get reads one request; an id that is not a UUID is simply not found.
func get(ctx context.Context, id string, q func(context.Context, pgtype.UUID) (payabledb.VendorPaymentRequest, error)) (payable.Request, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return payable.Request{}, false, nil
	}
	row, err := q(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return payable.Request{}, false, nil
	}
	if err != nil {
		return payable.Request{}, false, err
	}
	return toRequest(row), true, nil
}

func toRequests(rows []payabledb.VendorPaymentRequest) []payable.Request {
	out := make([]payable.Request, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRequest(row))
	}
	return out
}

func toRequest(r payabledb.VendorPaymentRequest) payable.Request {
	out := payable.Request{
		ID: r.ID.String(), Kind: r.Kind, VendorID: payable.VendorOf(r.AccountID), Month: payable.FormatMonth(r.Month.Time),
		AmountLAK: r.AmountLak, BankReference: r.BankReference, Reason: r.Reason, RequestedBy: r.RequestedBy,
		CreatedAt: r.CreatedAt.Time.UTC(), Status: r.Status, DecidedBy: r.DecidedBy.String, DecisionReason: r.DecisionReason.String,
	}
	if r.DecidedAt.Valid {
		t := r.DecidedAt.Time.UTC()
		out.DecidedAt = &t
	}
	return out
}

func toDisputes(rows []payabledb.VendorDispute) []payable.Dispute {
	out := make([]payable.Dispute, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDispute(row))
	}
	return out
}

func toDispute(r payabledb.VendorDispute) payable.Dispute {
	out := payable.Dispute{
		ID: r.ID.String(), VendorID: payable.VendorOf(r.AccountID), Month: payable.FormatMonth(r.Month.Time), HeldLAK: r.HeldLak,
		Reason: r.Reason, OpenedBy: r.OpenedBy, OpenedAt: r.OpenedAt.Time.UTC(), Status: r.Status, ClosedBy: r.ClosedBy.String,
		Resolution: r.Resolution.String, Late: payable.IsLate(r.Month.Time, r.OpenedAt.Time),
	}
	if r.VoucherID.Valid {
		v := r.VoucherID.Int64
		out.VoucherID = &v
	}
	if r.ClosedAt.Valid {
		t := r.ClosedAt.Time.UTC()
		out.ClosedAt = &t
	}
	return out
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func account(vendor string) pgtype.Text {
	if vendor == "" {
		return pgtype.Text{}
	}
	return text(payable.AccountID(vendor))
}

// month is a YYYY-MM (already checked by the service) as a date; "" is no filter.
func month(s string) pgtype.Date {
	m, err := payable.ParseMonth(s)
	if s == "" || err != nil {
		return pgtype.Date{}
	}
	return date(m)
}

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

// ts is how every instant reaches Postgres, which keeps microseconds.
func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.Truncate(time.Microsecond), Valid: true}
}
