package pgrepo

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

var _ ledger.ExpiryRepo = (*Repo)(nil)

// ExpiryCandidates is one statement on the pool; each candidate is re-read under its wallet lock.
func (r *Repo) ExpiryCandidates(ctx context.Context, before time.Time, afterUser string, limit int) ([]ledger.ExpiryCandidate, error) {
	n, err := int4(limit)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ExpiryCandidates(ctx, ledgerdb.ExpiryCandidatesParams{Before: ts(before), AfterUser: afterUser, RowLimit: n})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.ExpiryCandidate, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.ExpiryCandidate{UserID: row.UserID, Balance: int(row.Balance), LastActivityAt: row.LastActivityAt.Time})
	}
	return out, nil
}

func (r *Repo) InExpiryTx(ctx context.Context, fn func(ledger.ExpiryTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(txRepo{q: ledgerdb.New(t), tx: t})
	}))
}

// LockedPoints reuses GET /wallet's statement inside the transaction that holds the wallet lock.
func (t txRepo) LockedPoints(ctx context.Context, userID string, now time.Time) (int, error) {
	row, err := t.q.WalletWithLocked(ctx, ledgerdb.WalletWithLockedParams{UserID: userID, Now: ts(now)})
	return int(row.Locked), err
}

func (t txRepo) ExpiryCount(ctx context.Context, userID string) (int, error) {
	n, err := t.q.CountUserExpiries(ctx, userID)
	return int(n), err
}
