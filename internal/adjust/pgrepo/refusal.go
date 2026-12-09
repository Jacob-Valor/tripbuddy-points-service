package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust/pgrepo/adjustdb"
	auditpg "github.com/paperplanehq/tripbuddy-points-service/internal/audit/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

var _ adjust.RefusalRepo = (*Repo)(nil)

func (r *Repo) GetRefusal(ctx context.Context, id string) (adjust.Refusal, bool, error) {
	req, ok, err := getRefusal(ctx, id, r.q.GetVoucherRefusal)
	return req, ok, pgutil.Busy(ctx, err)
}

func (r *Repo) ListRefusals(ctx context.Context, f adjust.RefusalFilter) ([]adjust.Refusal, error) {
	rows, err := r.q.ListVoucherRefusals(ctx, adjustdb.ListVoucherRefusalsParams{
		Status: text(f.Status), UserID: text(f.UserID), VoucherID: pgtype.Int8{Int64: f.VoucherID, Valid: f.VoucherID != 0},
		RowLimit: int32(f.Limit), //nolint:gosec // adjust.Refusals caps it at 200
	})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]adjust.Refusal, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRefusal(row))
	}
	return out, nil
}

// InRefusalTx runs fn in one transaction: request row, audit row and the ledger's voucher close
// and refund entry (led through ledgerpg.WithVoucherTx) commit together.
func (r *Repo) InRefusalTx(ctx context.Context, fn func(adjust.RefusalTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(refusalTx{q: adjustdb.New(t), Writer: auditpg.NewWriter(t), led: r.led, vtx: ledgerpg.WithVoucherTx(t)})
	}))
}

type refusalTx struct {
	q *adjustdb.Queries
	auditpg.Writer
	led *ledger.Service
	vtx ledger.VoucherTx
}

func (t refusalTx) Voucher(ctx context.Context, id int64) (ledger.Voucher, error) {
	return ledger.RefusableVoucher(ctx, t.vtx, id)
}

func (t refusalTx) Refuse(ctx context.Context, id int64) (ledger.Voucher, error) {
	return t.led.RefuseVoucher(ctx, t.vtx, id)
}

func (t refusalTx) InsertRefusal(ctx context.Context, r adjust.Refusal) (adjust.Refusal, bool, error) {
	row, err := t.q.InsertVoucherRefusal(ctx, adjustdb.InsertVoucherRefusalParams{
		VoucherID: r.VoucherID, UserID: r.UserID, VendorID: r.VendorID, CostPoints: int32(r.CostPoints), //nolint:gosec // copied from an int4 column
		Reason: r.Reason, RequestedBy: r.RequestedBy, RequestedAt: ts(r.RequestedAt),
	})
	if errors.Is(err, pgx.ErrNoRows) { // ON CONFLICT DO NOTHING: the voucher has an open request
		return adjust.Refusal{}, false, nil
	}
	if err != nil {
		return adjust.Refusal{}, false, err
	}
	return toRefusal(row), true, nil
}

func (t refusalTx) LockRefusal(ctx context.Context, id string) (adjust.Refusal, bool, error) {
	return getRefusal(ctx, id, t.q.LockVoucherRefusal)
}

func (t refusalTx) DecideRefusal(ctx context.Context, r adjust.Refusal) (adjust.Refusal, error) {
	var id pgtype.UUID
	if err := id.Scan(r.ID); err != nil {
		return adjust.Refusal{}, err
	}
	p := adjustdb.DecideVoucherRefusalParams{ID: id, Status: r.Status, DecidedBy: text(r.DecidedBy), DecisionReason: text(r.DecisionReason)}
	if r.DecidedAt != nil {
		p.DecidedAt = ts(*r.DecidedAt)
	}
	if r.RefundEntryID != nil {
		p.RefundEntryID = pgtype.Int8{Int64: *r.RefundEntryID, Valid: true}
	}
	row, err := t.q.DecideVoucherRefusal(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return adjust.Refusal{}, errors.New("refund request was not pending")
	}
	if err != nil {
		return adjust.Refusal{}, err
	}
	return toRefusal(row), nil
}

func (t refusalTx) ExpireRefusals(ctx context.Context, now time.Time, ttl time.Duration, reason string) ([]adjust.Refusal, error) {
	rows, err := t.q.ExpireVoucherRefusals(ctx, adjustdb.ExpireVoucherRefusalsParams{
		Ttl: pgtype.Interval{Microseconds: ttl.Microseconds(), Valid: true}, Reason: reason, Cutoff: ts(now.Add(-ttl)),
	})
	if err != nil {
		return nil, err
	}
	out := make([]adjust.Refusal, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRefusal(row))
	}
	return out, nil
}

// getRefusal reads one request; an id that is not a UUID is simply not found.
func getRefusal(ctx context.Context, id string, q func(context.Context, pgtype.UUID) (adjustdb.VoucherRefusalRequest, error)) (adjust.Refusal, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return adjust.Refusal{}, false, nil
	}
	row, err := q(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return adjust.Refusal{}, false, nil
	}
	if err != nil {
		return adjust.Refusal{}, false, err
	}
	return toRefusal(row), true, nil
}

func toRefusal(r adjustdb.VoucherRefusalRequest) adjust.Refusal {
	out := adjust.Refusal{
		ID: r.ID.String(), VoucherID: r.VoucherID, UserID: r.UserID, VendorID: r.VendorID, CostPoints: int(r.CostPoints),
		Reason: r.Reason, RequestedBy: r.RequestedBy, RequestedAt: r.RequestedAt.Time.UTC(), Status: r.Status,
		DecidedBy: r.DecidedBy.String, DecisionReason: r.DecisionReason.String,
	}
	if r.DecidedAt.Valid {
		t := r.DecidedAt.Time.UTC()
		out.DecidedAt = &t
	}
	if r.RefundEntryID.Valid {
		id := r.RefundEntryID.Int64
		out.RefundEntryID = &id
	}
	return out
}
