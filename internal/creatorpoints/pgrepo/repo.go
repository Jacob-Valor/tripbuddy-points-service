// Package pgrepo implements creatorpoints.Repo with pgx and sqlc (creatorpointsdb, from
// db/queries/creator_points.sql).
package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorpoints"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorpoints/pgrepo/creatorpointsdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Repo reads from the pool; Locked hands fn a store bound to one transaction.
type Repo struct {
	pool *pgxpool.Pool
	store
}

var _ creatorpoints.Repo = (*Repo)(nil)

func New(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool, store: store{q: creatorpointsdb.New(pool)}}
}

func (r *Repo) Locked(ctx context.Context, userID string, fn func(creatorpoints.Store) error) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.CreatorLockUser(ctx, userID); err != nil {
			return err
		}
		return fn(store{q: q})
	})
	return pgutil.Busy(ctx, err)
}

type store struct{ q *creatorpointsdb.Queries }

func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.Truncate(time.Microsecond), Valid: true}
}

func (s store) Balance(ctx context.Context, userID string, now time.Time) (creatorpoints.Balance, error) {
	b, err := s.q.CreatorBalance(ctx, creatorpointsdb.CreatorBalanceParams{UserID: userID, Now: ts(now)})
	return creatorpoints.Balance{Available: b.Available, Pending: b.Pending, Activity: b.Activity}, pgutil.Busy(ctx, err)
}

func (s store) Earned(ctx context.Context, userID string, from, to time.Time) (creatorpoints.Totals, error) {
	rows, err := s.q.CreatorEarnedBySource(ctx, creatorpointsdb.CreatorEarnedBySourceParams{UserID: userID, FromAt: ts(from), ToAt: ts(to)})
	var t creatorpoints.Totals
	for _, r := range rows {
		if r.Source == "views" {
			t.ViewPoints, t.ViewCount = r.Points, r.Count
		} else {
			t.ClickPoints, t.ClickCount = r.Points, r.Count
		}
	}
	return t, pgutil.Busy(ctx, err)
}

func (s store) EarnedByDay(ctx context.Context, userID, postID string, from, to time.Time) ([]creatorpoints.DayTotal, error) {
	rows, err := s.q.CreatorEarnedByDay(ctx, creatorpointsdb.CreatorEarnedByDayParams{
		UserID: userID, FromAt: ts(from), ToAt: ts(to), PostID: pgtype.Text{String: postID, Valid: postID != ""},
	})
	out := make([]creatorpoints.DayTotal, 0, len(rows))
	for _, r := range rows {
		out = append(out, creatorpoints.DayTotal{Day: r.Day, Source: r.Source, Points: r.Points, Count: r.Count})
	}
	return out, pgutil.Busy(ctx, err)
}

func (s store) Posts(ctx context.Context, userID string, from, to time.Time, sort string, limit int) ([]creatorpoints.PostTotal, int, error) {
	rows, err := s.q.CreatorPosts(ctx, creatorpointsdb.CreatorPostsParams{UserID: userID, FromAt: ts(from), ToAt: ts(to), Sort: sort, RowLimit: int32(limit)}) //nolint:gosec // limit is the package constant
	out := make([]creatorpoints.PostTotal, 0, len(rows))
	total := 0
	for _, r := range rows {
		out = append(out, creatorpoints.PostTotal{PostID: r.PostID, Views: r.Views, Clicks: r.Clicks, Points: r.Points})
		total = int(r.Total)
	}
	return out, total, pgutil.Busy(ctx, err)
}

func (s store) Post(ctx context.Context, userID, postID string, now time.Time) (*creatorpoints.PostDetail, error) {
	r, err := s.q.CreatorPostTotals(ctx, creatorpointsdb.CreatorPostTotalsParams{UserID: userID, PostID: postID, Now: ts(now)})
	if err != nil || r.Entries == 0 {
		return nil, pgutil.Busy(ctx, err)
	}
	return &creatorpoints.PostDetail{
		Totals:  creatorpoints.Totals{ViewPoints: r.ViewPoints, ViewCount: r.ViewCount, ClickPoints: r.ClickPoints, ClickCount: r.ClickCount},
		Pending: r.Pending, PostedAt: r.PostedAt.Time.UTC(),
	}, nil
}

func (s store) Account(ctx context.Context, userID string) (*creatorpoints.Account, error) {
	a, err := s.q.CreatorPayoutAccount(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	return &creatorpoints.Account{ID: a.ID, BankName: a.BankName, AccountName: a.AccountName, Last4: a.Last4}, nil
}

func (s store) CashOuts(ctx context.Context, userID string) ([]creatorpoints.CashOut, error) {
	rows, err := s.q.CreatorCashOuts(ctx, userID)
	out := make([]creatorpoints.CashOut, 0, len(rows))
	for _, r := range rows {
		out = append(out, cashOut(creatorpointsdb.CreatorCashOutRow(r)))
	}
	return out, pgutil.Busy(ctx, err)
}

func (s store) CashOut(ctx context.Context, userID, id string) (*creatorpoints.CashOut, error) {
	r, err := s.q.CreatorCashOut(ctx, creatorpointsdb.CreatorCashOutParams{UserID: userID, ID: id})
	return found(ctx, creatorpointsdb.CreatorCashOutRow(r), err)
}

func (s store) CashOutByKey(ctx context.Context, userID, key string) (*creatorpoints.CashOut, error) {
	r, err := s.q.CreatorCashOutByKey(ctx, creatorpointsdb.CreatorCashOutByKeyParams{UserID: userID, IdempotencyKey: key})
	return found(ctx, creatorpointsdb.CreatorCashOutRow(r), err)
}

func found(ctx context.Context, r creatorpointsdb.CreatorCashOutRow, err error) (*creatorpoints.CashOut, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	c := cashOut(r)
	return &c, nil
}

func cashOut(r creatorpointsdb.CreatorCashOutRow) creatorpoints.CashOut {
	return creatorpoints.CashOut{
		ID: r.ID, Points: int64(r.Points), LAK: r.Lak, Status: r.Status, RequestedAt: r.RequestedAt.Time.UTC(),
		CheckWithinDays: int(r.CheckWithinDays), RemainingPoints: int64(r.RemainingPoints),
		Account: creatorpoints.Account{ID: r.AccountID, BankName: r.BankName, AccountName: r.AccountName, Last4: r.Last4},
	}
}

func (s store) InsertCashOut(ctx context.Context, c creatorpoints.NewCashOut) error {
	entry, err := s.q.CreatorInsertDebit(ctx, creatorpointsdb.CreatorInsertDebitParams{
		UserID: c.UserID, Points: int32(c.Points), RuleKey: "cash_out:" + c.ID, At: ts(c.RequestedAt), //nolint:gosec // checked against the balance
	})
	if err != nil {
		return pgutil.Busy(ctx, err)
	}
	return pgutil.Busy(ctx, s.q.CreatorInsertCashOut(ctx, creatorpointsdb.CreatorInsertCashOutParams{
		ID: c.ID, UserID: c.UserID, Points: int32(c.Points), Lak: c.LAK, AccountID: c.Account.ID, IdempotencyKey: c.IdempotencyKey, //nolint:gosec // checked against the balance
		RequestedAt: ts(c.RequestedAt), CheckWithinDays: int32(c.CheckWithinDays), RemainingPoints: int32(c.RemainingPoints), EntryID: entry, //nolint:gosec // small config value, balance
	}))
}
