package pgrepo

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo/creatorcashdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// The Founding Creator guarantee (intent 0044 Part 2): cmd/guarantee's lines.

var (
	_ creatorcash.GuaranteeTx    = Tx{}
	_ creatorcash.GuaranteeStore = (*Store)(nil)
)

// Founding applies 0041's rule to every snapshot effective by the month's last day.
func (t Tx) Founding(ctx context.Context, userID string, month time.Time) (creatorcash.Founding, error) {
	last := month.AddDate(0, 1, -1)
	snaps, err := t.creator.Snapshots(ctx, userID, last)
	if err != nil {
		return creatorcash.Founding{}, err
	}
	f := creatorcash.Founding{EveryDay: creator.FoundingEveryDay(snaps, month, last)}
	if s := creator.InForce(snaps, last); s != nil {
		f.From, f.Until = s.FoundingFrom, s.FoundingUntil
	}
	return f, nil
}

// EligiblePosts counts posts whose posted_at falls on a Lao day of month.
func (t Tx) EligiblePosts(ctx context.Context, userID string, month time.Time) (int64, error) {
	from := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, earn.Lao)
	return t.q.GuaranteePosts(ctx, creatorcashdb.GuaranteePostsParams{UserID: userID, FromAt: ts(from), ToAt: ts(from.AddDate(0, 1, 0))})
}

func (t Tx) Earned(ctx context.Context, userID string, month time.Time) (int64, error) {
	return t.q.GuaranteeEarned(ctx, creatorcashdb.GuaranteeEarnedParams{PeriodMonth: date(month), UserID: userID})
}

func (t Tx) InsertGuaranteeLine(ctx context.Context, l creatorcash.GuaranteeLine) (bool, error) {
	var topup pgtype.Int8
	if l.TopupLAK > 0 {
		topup = pgtype.Int8{Int64: l.TopupLAK, Valid: true}
	}
	n, err := t.q.InsertGuaranteeLine(ctx, creatorcashdb.InsertGuaranteeLineParams{UserID: l.UserID, PeriodMonth: date(l.Month),
		Posts: int32(l.Posts), EarnedLak: l.EarnedLAK, GuaranteeLak: l.GuaranteeLAK, TopupLak: topup, Outcome: l.Outcome, //nolint:gosec // a creator's posts of one month
		CreatedAt: ts(l.CreatedAt)})
	return n == 1, err
}

func (s *Store) MonthClosed(ctx context.Context, month time.Time) (bool, error) {
	closed, err := creatorcashdb.New(s.pool).MonthClosed(ctx, date(month))
	return closed, pgutil.Busy(ctx, err)
}

func (s *Store) FoundingCandidates(ctx context.Context, upTo time.Time) ([]string, error) {
	users, err := creatorcashdb.New(s.pool).FoundingCandidates(ctx, date(upTo))
	return users, pgutil.Busy(ctx, err)
}

// InGuaranteeTx runs one creator's line in its own transaction.
func (s *Store) InGuaranteeTx(ctx context.Context, fn func(creatorcash.GuaranteeTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, s.pool, func(t pgx.Tx) error { return fn(WithTx(t)) }))
}
