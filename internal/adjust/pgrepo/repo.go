// Package pgrepo implements adjust's ports with pgx and sqlc (adjustdb, from db/queries/adjust.sql).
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
)

// Reader reads requests from the pool.
type Reader struct{ q *adjustdb.Queries }

var _ adjust.Reader = Reader{}

func New(pool *pgxpool.Pool) Reader { return Reader{q: adjustdb.New(pool)} }

func (r Reader) Get(ctx context.Context, id string) (adjust.Request, bool, error) {
	return get(ctx, id, r.q.GetAdjustment)
}

func (r Reader) List(ctx context.Context, f adjust.Filter) ([]adjust.Request, error) {
	rows, err := r.q.ListAdjustments(ctx, adjustdb.ListAdjustmentsParams{
		Status: text(f.Status), UserID: text(f.UserID), RowLimit: int32(min(f.Limit, 1000)), //nolint:gosec // bounded above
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

// store writes requests and audit rows in the ledger's transaction.
type store struct {
	q *adjustdb.Queries
	auditpg.Writer
}

// Bind is adjust.Bind for a ledger.Tx from ledger/pgrepo: same database transaction.
func Bind(tx ledger.Tx) adjust.TxStore {
	t := ledgerpg.TxHandle(tx)
	return store{q: adjustdb.New(t), Writer: auditpg.NewWriter(t)}
}

func (s store) Insert(ctx context.Context, r adjust.Request) (adjust.Request, error) {
	row, err := s.q.InsertAdjustment(ctx, adjustdb.InsertAdjustmentParams{
		UserID: r.UserID, Amount: int32(r.Amount), Reason: r.Reason, RequestedBy: r.RequestedBy, //nolint:gosec // adjust.Service caps |amount| at MaxAmount (1,000,000)
		RequestedAt: ts(r.RequestedAt), NeedsApproval: r.NeedsApproval,
	})
	return toRequest(row), err
}

func (s store) Lock(ctx context.Context, id string) (adjust.Request, bool, error) {
	return get(ctx, id, s.q.LockAdjustment)
}

func (s store) Decide(ctx context.Context, r adjust.Request) error {
	var id pgtype.UUID
	if err := id.Scan(r.ID); err != nil {
		return err
	}
	p := adjustdb.DecideAdjustmentParams{ID: id, Status: r.Status, DecidedBy: text(r.DecidedBy), DecisionReason: text(r.DecisionReason)}
	if r.DecidedAt != nil {
		p.DecidedAt = ts(*r.DecidedAt)
	}
	if r.EntryID != nil {
		p.EntryID = pgtype.Int8{Int64: *r.EntryID, Valid: true}
	}
	n, err := s.q.DecideAdjustment(ctx, p)
	if err == nil && n != 1 {
		err = errors.New("adjustment was not pending")
	}
	return err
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

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func (s store) Totals(ctx context.Context, userID, requester string, userSince, requesterSince time.Time) (int, int, error) {
	for _, key := range []string{"adjust:user:" + userID, "adjust:requester:" + requester} {
		if err := s.q.LockAdjustKey(ctx, key); err != nil {
			return 0, 0, err
		}
	}
	row, err := s.q.AdjustTotals(ctx, adjustdb.AdjustTotalsParams{
		UserID: userID, UserSince: ts(userSince), Requester: requester, RequesterSince: ts(requesterSince),
	})
	return int(row.UserTotal), int(row.RequesterTotal), err
}
