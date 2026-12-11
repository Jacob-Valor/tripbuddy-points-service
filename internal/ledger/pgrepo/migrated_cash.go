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

var _ ledger.ReturnRepo = (*Repo)(nil)

// CreatorLockIn binds the creators row lock to the return's transaction
// (cmd/return-migrated-cash wires internal/creator/pgrepo; intent 0046).
type CreatorLockIn func(pgx.Tx) ledger.CreatorLock

// WithCreatorLock returns r taking the creators row lock through f.
func (r *Repo) WithCreatorLock(f CreatorLockIn) *Repo {
	c := *r
	c.locks = f
	return &c
}

// errNoCreatorLock: a return reached a repo that cmd/* did not wire for it.
var errNoCreatorLock = errors.New("ledger pgrepo: the creators lock is not wired (Repo.WithCreatorLock)")

func (r *Repo) MigratedCash(ctx context.Context) ([]ledger.ReturnFacts, error) {
	rows, err := r.q.MigratedCashFacts(ctx, pgtype.Text{})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.ReturnFacts, 0, len(rows))
	for _, row := range rows {
		out = append(out, returnFacts(row))
	}
	return out, nil
}

func (r *Repo) InReturnTx(ctx context.Context, fn func(ledger.ReturnTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(txRepo{q: ledgerdb.New(t), tx: t, locks: r.locks})
	}))
}

func (r *Repo) CashReturnStates(ctx context.Context) ([]ledger.CashReturnState, error) {
	rows, err := r.q.CashReturnStates(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.CashReturnState, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.CashReturnState{
			UserID: row.UserID, Recorded: row.Recorded,
			Record:       ledger.CashReturn{MigrationLAK: row.RecordMigrationLak, ReturnedLAK: row.RecordReturnedLak, Points: row.RecordPoints},
			MigrationLAK: row.MigrationLak, ReturnedLAK: row.ReturnedLak, Points: row.Points,
		})
	}
	return out, nil
}

func (t txRepo) EnsureLocked(ctx context.Context, userID string, now time.Time) error {
	if t.locks == nil {
		return errNoCreatorLock
	}
	return t.locks(t.tx).EnsureLocked(ctx, userID, now)
}

func (t txRepo) MigratedCashOf(ctx context.Context, userID string) (ledger.ReturnFacts, error) {
	rows, err := t.q.MigratedCashFacts(ctx, pgtype.Text{String: userID, Valid: true})
	if err != nil || len(rows) == 0 {
		return ledger.ReturnFacts{UserID: userID}, err
	}
	return returnFacts(rows[0]), nil
}

func (t txRepo) InsertToPoints(ctx context.Context, userID string, returnedLAK int64, at time.Time) (int64, bool, error) {
	id, err := t.q.InsertToPoints(ctx, ledgerdb.InsertToPointsParams{UserID: userID, ReturnedLak: returnedLAK, Reason: ledger.ToPointsReason, CreatedAt: ts(at)})
	if errors.Is(err, pgx.ErrNoRows) { // ON CONFLICT (idempotency_key) DO NOTHING
		return 0, false, nil
	}
	return id, err == nil, err
}

func (t txRepo) InsertCashReturn(ctx context.Context, r ledger.CashReturnRecord) error {
	points, err := int4(int(r.Points))
	if err != nil {
		return err
	}
	return t.q.InsertCashReturn(ctx, ledgerdb.InsertCashReturnParams{
		UserID: r.UserID, MigrationLak: r.MigrationLAK, ReturnedLak: r.ReturnedLAK, Points: points,
		LaunchDay: date(r.LaunchDay), Deadline: ts(r.Deadline), CreatorEarningID: r.CreatorEarningID, EntryID: r.EntryID,
		ReturnedAt: ts(r.ReturnedAt),
	})
}

func returnFacts(row ledgerdb.MigratedCashFactsRow) ledger.ReturnFacts {
	return ledger.ReturnFacts{
		UserID: row.UserID, MigrationLAK: row.MigrationLak, BalanceLAK: row.BalanceLak, PayoutReadyFirstAt: optTime(row.PayoutReadyFirstAt),
		Returned: row.Returned, Banned: row.Banned, Deleting: row.Deleting, Held: row.Held, OpenLine: row.OpenLine,
	}
}
