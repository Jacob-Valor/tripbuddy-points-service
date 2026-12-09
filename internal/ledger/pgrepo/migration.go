package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

var _ ledger.MigrationRepo = (*Repo)(nil)

func (r *Repo) InMigrationTx(ctx context.Context, fn func(ledger.MigrationTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(txRepo{q: ledgerdb.New(t), tx: t})
	}))
}

// WalletMigrations is one statement, so every user is checked against the same snapshot.
func (r *Repo) WalletMigrations(ctx context.Context) ([]ledger.MigrationState, error) {
	rows, err := r.q.WalletMigrationStates(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.MigrationState, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.MigrationState{
			OldWallet: ledger.OldWallet{UserID: row.UserID, OldBalance: row.OldBalance, CreatorPoints: row.CreatorPoints, CreatorLAK: row.CreatorLak},
			Shortfall: row.Shortfall, LedgerPoints: row.LedgerPoints, CreatorRowsLAK: row.CreatorRowsLak,
		})
	}
	return out, nil
}

func (t txRepo) WalletMigrationInputs(ctx context.Context, userID string) (ledger.OldWallet, bool, error) {
	row, err := t.q.GetWalletMigrationInputs(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.OldWallet{}, false, nil
	}
	if err != nil {
		return ledger.OldWallet{}, false, err
	}
	return ledger.OldWallet{UserID: row.UserID, OldBalance: row.OldBalance, CreatorPoints: row.CreatorPoints, CreatorLAK: row.CreatorLak}, true, nil
}

func (t txRepo) InsertMigrationCreatorEarning(ctx context.Context, userID string, amountLAK int64, at time.Time) (int64, bool, error) {
	id, err := t.q.InsertMigrationCreatorEarning(ctx, ledgerdb.InsertMigrationCreatorEarningParams{
		UserID: userID, AmountLak: amountLAK, Reason: ledger.CreatorMigrationReason, CreatedBy: ledger.MigrationBy, CreatedAt: ts(at),
	})
	if errors.Is(err, pgx.ErrNoRows) { // ON CONFLICT (idempotency_key) DO NOTHING
		return 0, false, nil
	}
	return id, err == nil, err
}

func (t txRepo) InsertWalletMigration(ctx context.Context, r ledger.MigrationRecord) (bool, error) {
	newPoints, err := int4(int(r.NewPoints))
	if err != nil {
		return false, err
	}
	n, err := t.q.InsertWalletMigration(ctx, ledgerdb.InsertWalletMigrationParams{
		UserID: r.UserID, OldBalance: r.OldBalance, CreatorPoints: r.CreatorPoints, CreatorLak: r.CreatorLAK,
		NewPoints: newPoints, Shortfall: r.Shortfall, CreatorLakCarried: r.CreatorLAKCarried,
		EntryID:          pgtype.Int8{Int64: r.EntryID, Valid: r.EntryID != 0},
		CreatorEarningID: pgtype.Int8{Int64: r.CreatorEarningID, Valid: r.CreatorEarningID != 0},
		MigratedAt:       ts(r.MigratedAt),
	})
	return n == 1, err
}
