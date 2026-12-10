package pgrepo

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Account lifecycle (intents 0052-0054): ages, deletions, the test group.

func (t txRepo) UserAge(ctx context.Context, userID string) (earn.Age, error) {
	rows, err := t.q.UserAge(ctx, userID)
	if err != nil || len(rows) == 0 || !rows[0].Turns13On.Valid {
		return earn.Age{}, err
	}
	return earn.Age{Known: true, Turns13On: rows[0].Turns13On.Time, Turns18On: rows[0].Turns18On.Time}, nil
}

func (t txRepo) ApplyUserAge(ctx context.Context, a ledger.UserAge) (bool, error) {
	// Unknown age: both dates NULL.
	turns13, turns18 := date(a.Age.Turns13On), date(a.Age.Turns18On)
	turns13.Valid, turns18.Valid = a.Age.Known, a.Age.Known
	n, err := t.q.UpsertUserAge(ctx, ledgerdb.UpsertUserAgeParams{
		UserID: a.UserID, Turns13On: turns13, Turns18On: turns18,
		Version: a.Version, EventID: a.EventID,
	})
	return n == 1, err
}

func (t txRepo) AccountDeletion(ctx context.Context, userID string) (ledger.AccountDeletion, bool, error) {
	rows, err := t.q.AccountDeletion(ctx, userID)
	if err != nil || len(rows) == 0 {
		return ledger.AccountDeletion{}, false, err
	}
	r := rows[0]
	return ledger.AccountDeletion{UserID: userID, Pending: r.Pending, RequestedAt: r.RequestedAt.Time, Version: r.Version}, true, nil
}

func (t txRepo) ApplyAccountDeletion(ctx context.Context, d ledger.AccountDeletion) (bool, error) {
	n, err := t.q.UpsertAccountDeletion(ctx, ledgerdb.UpsertAccountDeletionParams{
		UserID: d.UserID, Pending: d.Pending, RequestedAt: pgtype.Timestamptz{Time: d.RequestedAt, Valid: d.Pending},
		Version: d.Version, EventID: d.EventID,
	})
	return n == 1, err
}

func (t txRepo) TestGroupRun(ctx context.Context) (ledger.TestGroupRun, bool, error) {
	return latestRun(ctx, t.q)
}

func latestRun(ctx context.Context, q *ledgerdb.Queries) (ledger.TestGroupRun, bool, error) {
	rows, err := q.TestGroupRun(ctx)
	if err != nil || len(rows) == 0 {
		return ledger.TestGroupRun{}, false, err
	}
	r := rows[0]
	return ledger.TestGroupRun{ID: r.ID, Running: r.Running, Split: r.Split.String, ChangedAt: r.ChangedAt.Time}, true, nil
}

func (t txRepo) TestGroupMember(ctx context.Context, userID string) (ledger.TestGroupMember, bool, error) {
	rows, err := t.q.TestGroupMember(ctx, userID)
	if err != nil || len(rows) == 0 {
		return ledger.TestGroupMember{}, false, err
	}
	r := rows[0]
	return ledger.TestGroupMember{UserID: userID, RunID: r.RunID, InTest: r.InTest, Bucket: int(r.Bucket), SplitBP: int(r.SplitBp),
		AssignedAt: r.AssignedAt.Time}, true, nil
}

func (t txRepo) TestGroupCounts(ctx context.Context, runID int64) (int, int, error) {
	c, err := t.q.TestGroupCounts(ctx, runID)
	return int(c.InTest), int(c.InControl), err
}

func (t txRepo) InsertTestGroupMember(ctx context.Context, m ledger.TestGroupMember) error {
	bucket, err := int4(m.Bucket)
	if err != nil {
		return err
	}
	split, err := int4(m.SplitBP)
	if err != nil {
		return err
	}
	return t.q.InsertTestGroupMember(ctx, ledgerdb.InsertTestGroupMemberParams{
		UserID: m.UserID, RunID: m.RunID, InTest: m.InTest, Bucket: bucket, SplitBp: split, AssignedAt: ts(m.AssignedAt),
	})
}

var _ ledger.TestGroupRepo = (*Repo)(nil)

// TestGroupState reads the latest change, the latest start and its counts in one snapshot.
func (r *Repo) TestGroupState(ctx context.Context) (ledger.TestGroupState, error) {
	var st ledger.TestGroupState
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, r.pool, opts, func(t pgx.Tx) error {
		q := r.q.WithTx(t)
		latest, ok, err := latestRun(ctx, q)
		if err != nil || !ok {
			return err
		}
		st.Latest = &latest
		starts, err := q.LastTestGroupStart(ctx)
		if err != nil || len(starts) == 0 {
			return err
		}
		s := starts[0]
		st.Start = &ledger.TestGroupRun{ID: s.ID, Running: true, Split: s.Split.String, ChangedAt: s.ChangedAt.Time}
		c, err := q.TestGroupCounts(ctx, s.ID)
		st.InTest, st.InControl = int(c.InTest), int(c.InControl)
		return err
	})
	return st, pgutil.Busy(ctx, err)
}

// ChangeTestGroup appends c under a transaction-scoped advisory lock, after check accepted the
// latest change, so two staff changes at once cannot both start a run.
func (r *Repo) ChangeTestGroup(ctx context.Context, c ledger.TestGroupChange, check func(latest ledger.TestGroupRun, ok bool) error) (ledger.TestGroupRun, error) {
	var out ledger.TestGroupRun
	err := pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		q := r.q.WithTx(t)
		if err := q.LockTestGroup(ctx); err != nil {
			return err
		}
		latest, ok, err := latestRun(ctx, q)
		if err != nil {
			return err
		}
		if err := check(latest, ok); err != nil {
			return err
		}
		row, err := q.InsertTestGroupChange(ctx, ledgerdb.InsertTestGroupChangeParams{
			Running: c.Running, Split: pgtype.Text{String: c.Split, Valid: c.Running}, Reason: c.Reason, ChangedBy: c.ActorID,
		})
		if err != nil {
			return err
		}
		out = ledger.TestGroupRun{ID: row.ID, Running: row.Running, Split: row.Split.String, ChangedAt: row.ChangedAt.Time}
		return nil
	})
	return out, pgutil.Busy(ctx, err)
}

var _ ledger.DeletionRepo = (*Repo)(nil)

// DeletionsDue is one statement on the pool; each candidate is re-read under its wallet lock.
func (r *Repo) DeletionsDue(ctx context.Context, before time.Time, afterUser string, limit int) ([]ledger.DeletionDue, error) {
	n, err := int4(limit)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.DeletionsDue(ctx, ledgerdb.DeletionsDueParams{Before: ts(before), AfterUser: afterUser, RowLimit: n})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.DeletionDue, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.DeletionDue{UserID: row.UserID, RequestedAt: row.RequestedAt.Time, Version: row.Version,
			Balance: int(row.Balance), OpenVoucherPoints: int(row.OpenVoucherPoints)})
	}
	return out, nil
}

func (r *Repo) InDeletionTx(ctx context.Context, fn func(ledger.DeletionTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(txRepo{q: ledgerdb.New(t), tx: t})
	}))
}

func (t txRepo) DeletionForfeits(ctx context.Context, userID string, version int64) (int, error) {
	n, err := t.q.CountDeletionForfeits(ctx, ledgerdb.CountDeletionForfeitsParams{UserID: userID, SourceID: strconv.FormatInt(version, 10)})
	return int(n), err
}
