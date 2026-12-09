package pgrepo

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Month close (intent 0031); cmd/close runs it as points_report.

var _ ledger.CloseStore = (*Repo)(nil)

func (r *Repo) InCloseSnapshot(ctx context.Context, fn func(ledger.CloseSource) error) error {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgutil.Busy(ctx, pgx.BeginTxFunc(ctx, r.pool, opts, func(t pgx.Tx) error {
		return fn(closeQ{q: r.q.WithTx(t)})
	}))
}

// InCloseTx takes the close lock first, so the rows fn reads stay the last ones until it commits.
func (r *Repo) InCloseTx(ctx context.Context, fn func(ledger.CloseTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		q := r.q.WithTx(t)
		if err := q.LockPeriodCloses(ctx); err != nil {
			return err
		}
		return fn(closeQ{q: q})
	}))
}

type closeQ struct{ q *ledgerdb.Queries }

func (c closeQ) EntryTotals(ctx context.Context, end time.Time) (map[string]int64, error) {
	rows, err := c.q.CloseEntryTotals(ctx, ts(end))
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		out[r.Type] = r.Total
	}
	return out, nil
}

func (c closeQ) UsersAfter(ctx context.Context, after string, limit int) ([]string, error) {
	n, err := int4(limit)
	if err != nil {
		return nil, err
	}
	return c.q.CloseUsersAfter(ctx, ledgerdb.CloseUsersAfterParams{After: after, RowLimit: n})
}

func (c closeQ) TrailEntries(ctx context.Context, users []string, end time.Time) (map[string][]ledger.TrailEntry, error) {
	rows, err := c.q.CloseTrailEntries(ctx, ledgerdb.CloseTrailEntriesParams{UserIds: users, MonthEnd: ts(end)})
	if err != nil {
		return nil, err
	}
	out := make(map[string][]ledger.TrailEntry, len(users))
	for _, r := range rows {
		out[r.UserID] = append(out[r.UserID], ledger.TrailEntry{
			ID: r.ID, Type: r.Type, Amount: int(r.Amount), FundedBy: r.FundedBy, LaoDay: r.ActionDay.Time,
			SpendableAfter: optTime(r.SpendableAfter), At: r.CreatedAt.Time.UTC(), ReversesDay: r.ReversesDay.Time,
		})
	}
	return out, nil
}

func (c closeQ) CloseRows(ctx context.Context) ([]ledger.CloseRow, error) {
	rows, err := c.q.PeriodCloses(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.CloseRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, ledger.CloseRow{Month: r.Month.Time, CloseLine: ledger.CloseLine{Account: r.Account, Closing: r.Closing},
			SHA256: r.Sha256, ClosedAt: r.ClosedAt.Time.UTC()})
	}
	return out, nil
}

func (c closeQ) InsertCloseRows(ctx context.Context, rows []ledger.CloseRow) error {
	for _, r := range rows {
		if err := c.q.InsertPeriodClose(ctx, ledgerdb.InsertPeriodCloseParams{Month: date(r.Month), Account: r.Account,
			Closing: r.Closing, Sha256: r.SHA256, ClosedAt: ts(r.ClosedAt)}); err != nil {
			return err
		}
	}
	return nil
}
