// Package pgrepo implements adjust.Repo with pgx and sqlc (adjustdb, from db/queries/adjust.sql).
package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust/pgrepo/adjustdb"
	auditpg "github.com/paperplanehq/tripbuddy-points-service/internal/audit/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Repo reads requests from the pool and runs the one write transaction: request rows, audit rows
// and the ledger entry (posted by led through ledgerpg.WithTx) share it.
type Repo struct {
	pool *pgxpool.Pool
	q    *adjustdb.Queries
	led  *ledger.Service
}

var _ adjust.Repo = (*Repo)(nil)

func New(pool *pgxpool.Pool, led *ledger.Service) *Repo {
	return &Repo{pool: pool, q: adjustdb.New(pool), led: led}
}

func (r *Repo) Get(ctx context.Context, id string) (adjust.Request, bool, error) {
	req, ok, err := get(ctx, id, r.q.GetAdjustment)
	return req, ok, pgutil.Busy(ctx, err)
}

func (r *Repo) List(ctx context.Context, f adjust.Filter) ([]adjust.Request, error) {
	rows, err := r.q.ListAdjustments(ctx, adjustdb.ListAdjustmentsParams{
		Status: text(f.Status), UserID: text(f.UserID), RowLimit: int32(f.Limit), //nolint:gosec // adjust.Service caps it at 200
	})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]adjust.Request, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRequest(row))
	}
	return out, nil
}

func (r *Repo) InTx(ctx context.Context, fn func(adjust.Tx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(tx{q: adjustdb.New(t), Writer: auditpg.NewWriter(t), led: r.led, ledgerTx: ledgerpg.WithTx(t)})
	}))
}

type tx struct {
	q *adjustdb.Queries
	auditpg.Writer
	led      *ledger.Service
	ledgerTx ledger.AdjustmentTx
}

func (t tx) Post(ctx context.Context, a ledger.Adjustment) (ledger.Entry, error) {
	return t.led.ApplyAdjustment(ctx, t.ledgerTx, a)
}

func (t tx) Insert(ctx context.Context, r adjust.Request) (adjust.Request, error) {
	row, err := t.q.InsertAdjustment(ctx, adjustdb.InsertAdjustmentParams{
		UserID: r.UserID, Amount: int32(r.Amount), Reason: r.Reason, RequestedBy: r.RequestedBy, //nolint:gosec // adjust.Service caps |amount| at MaxAmount (1,000,000)
		RequestedAt: ts(r.RequestedAt), NeedsApproval: r.NeedsApproval,
	})
	return toRequest(row), err
}

func (t tx) Lock(ctx context.Context, id string) (adjust.Request, bool, error) {
	return get(ctx, id, t.q.LockAdjustment)
}

// Decide stores the decision and returns the row as stored (so callers report what the database keeps).
func (t tx) Decide(ctx context.Context, r adjust.Request) (adjust.Request, error) {
	var id pgtype.UUID
	if err := id.Scan(r.ID); err != nil {
		return adjust.Request{}, err
	}
	p := adjustdb.DecideAdjustmentParams{ID: id, Status: r.Status, DecidedBy: text(r.DecidedBy), DecisionReason: text(r.DecisionReason)}
	if r.DecidedAt != nil {
		p.DecidedAt = ts(*r.DecidedAt)
	}
	if r.EntryID != nil {
		p.EntryID = pgtype.Int8{Int64: *r.EntryID, Valid: true}
	}
	row, err := t.q.DecideAdjustment(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return adjust.Request{}, errors.New("adjustment was not pending")
	}
	if err != nil {
		return adjust.Request{}, err
	}
	return toRequest(row), nil
}

func (t tx) Expire(ctx context.Context, now time.Time, ttl time.Duration, reason string) ([]adjust.Request, error) {
	rows, err := t.q.ExpireAdjustments(ctx, adjustdb.ExpireAdjustmentsParams{
		Ttl: pgtype.Interval{Microseconds: ttl.Microseconds(), Valid: true}, Reason: reason, Cutoff: ts(now.Add(-ttl)),
	})
	if err != nil {
		return nil, err
	}
	out := make([]adjust.Request, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRequest(row))
	}
	return out, nil
}

func (t tx) Totals(ctx context.Context, userID, requester string, userSince, requesterSince time.Time) (int, int, error) {
	for _, key := range []string{"adjust:user:" + userID, "adjust:requester:" + requester} {
		if err := t.q.LockAdjustKey(ctx, key); err != nil {
			return 0, 0, err
		}
	}
	row, err := t.q.AdjustTotals(ctx, adjustdb.AdjustTotalsParams{
		UserID: userID, UserSince: ts(userSince), Requester: requester, RequesterSince: ts(requesterSince),
	})
	return int(row.UserTotal), int(row.RequesterTotal), err
}

// get reads one request; an id that is not a UUID is simply not found.
func get(ctx context.Context, id string, q func(context.Context, pgtype.UUID) (adjustdb.AdjustmentRequest, error)) (adjust.Request, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return adjust.Request{}, false, nil
	}
	row, err := q(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return adjust.Request{}, false, nil
	}
	if err != nil {
		return adjust.Request{}, false, err
	}
	return toRequest(row), true, nil
}

func toRequest(r adjustdb.AdjustmentRequest) adjust.Request {
	out := adjust.Request{
		ID: r.ID.String(), UserID: r.UserID, Amount: int(r.Amount), Reason: r.Reason, RequestedBy: r.RequestedBy,
		RequestedAt: r.RequestedAt.Time.UTC(), NeedsApproval: r.NeedsApproval, Status: r.Status,
		DecidedBy: r.DecidedBy.String, DecisionReason: r.DecisionReason.String,
	}
	if r.DecidedAt.Valid {
		t := r.DecidedAt.Time.UTC()
		out.DecidedAt = &t
	}
	if r.EntryID.Valid {
		id := r.EntryID.Int64
		out.EntryID = &id
	}
	return out
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

// ts is how every instant reaches Postgres, which keeps microseconds.
func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.Truncate(time.Microsecond), Valid: true}
}
