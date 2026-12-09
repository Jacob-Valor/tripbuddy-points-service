package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

var _ ledger.UserStatusRepo = (*Repo)(nil)

// UserRecord reads the user's event states, test group assignment, the latest test group change
// and the wallet in one read-only snapshot (intent 0046), so the sections never disagree.
func (r *Repo) UserRecord(ctx context.Context, userID string, now time.Time) (ledger.UserRecord, error) {
	var rec ledger.UserRecord
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, r.pool, opts, func(t pgx.Tx) error {
		q := r.q.WithTx(t)
		s, err := q.StaffUserState(ctx, userID)
		if err != nil {
			return err
		}
		if s.BanVersion.Valid {
			rec.Ban = &ledger.BanRecord{Banned: s.Banned.Bool, Version: s.BanVersion.Int64, RecordedAt: s.BanRecordedAt.Time}
		}
		if s.EarnVersion.Valid {
			rec.Eligibility = &ledger.EligibilityRecord{CanEarn: s.CanEarn.Bool, Reason: s.EarnReason.String,
				Version: s.EarnVersion.Int64, RecordedAt: s.EarnRecordedAt.Time}
		}
		if s.DeletionVersion.Valid {
			rec.Deletion = &ledger.DeletionRecord{Pending: s.DeletionPending.Bool, RequestedAt: optTime(s.DeletionRequestedAt),
				Version: s.DeletionVersion.Int64, RecordedAt: s.DeletionRecordedAt.Time}
		}
		if s.AgeVersion.Valid {
			rec.Age = &ledger.AgeRecord{Version: s.AgeVersion.Int64, RecordedAt: s.AgeRecordedAt.Time,
				Age: earn.Age{Known: s.Turns13On.Valid, Turns13On: s.Turns13On.Time, Turns18On: s.Turns18On.Time}}
		}
		tx := txRepo{q: q, tx: t}
		if m, ok, err := tx.TestGroupMember(ctx, userID); err != nil {
			return err
		} else if ok {
			rec.Member = &m
		}
		if run, ok, err := latestRun(ctx, q); err != nil {
			return err
		} else if ok {
			rec.LatestRun = &run
		}
		w, err := q.WalletWithLocked(ctx, ledgerdb.WalletWithLockedParams{UserID: userID, Now: ts(now)})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		rec.Wallet = &ledger.Wallet{UserID: userID, Balance: int(w.Balance), LastActivityAt: optTime(w.LastActivityAt)}
		rec.Locked = int(w.Locked)
		return nil
	})
	return rec, pgutil.Busy(ctx, err)
}
