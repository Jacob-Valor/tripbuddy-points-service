package pgrepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/paperplanehq/tripbuddy-points-service/internal/audit/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo/creatorcashdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// guaranteeLockClass is the guarantee's one advisory lock (intent 0044 req. 9.2): approvals pass
// the limits one at a time.
const guaranteeLockClass = 420044

// GuaranteeReview is the staff review of guarantee lines (cmd/admin, points_admin). It is the only
// writer of guarantee_topup rows.
type GuaranteeReview struct{ pool *pgxpool.Pool }

var _ creatorcash.GuaranteeReviewRepo = (*GuaranteeReview)(nil)

func NewGuaranteeReview(pool *pgxpool.Pool) *GuaranteeReview { return &GuaranteeReview{pool: pool} }

type reviewTx struct {
	Tx
	auditpg.Writer
}

func (r *GuaranteeReview) InReviewTx(ctx context.Context, fn func(creatorcash.GuaranteeReviewTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(reviewTx{Tx: WithTx(t), Writer: auditpg.NewWriter(t)})
	}))
}

func (r *GuaranteeReview) MonthLines(ctx context.Context, month time.Time) ([]creatorcash.GuaranteeLine, error) {
	rows, err := creatorcashdb.New(r.pool).GuaranteeMonthLines(ctx, date(month))
	return guaranteeLines(rows), pgutil.Busy(ctx, err)
}

func (r *GuaranteeReview) Lines(ctx context.Context) ([]creatorcash.GuaranteeLine, error) {
	rows, err := creatorcashdb.New(r.pool).GuaranteeLines(ctx)
	return guaranteeLines(rows), pgutil.Busy(ctx, err)
}

func (r *GuaranteeReview) Windows(ctx context.Context) ([]creatorcash.GuaranteeWindow, error) {
	rows, err := creatorcashdb.New(r.pool).GuaranteeWindows(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]creatorcash.GuaranteeWindow, 0, len(rows))
	for _, w := range rows {
		out = append(out, creatorcash.GuaranteeWindow{UserID: w.UserID, From: optDate(w.FoundingFrom), Until: optDate(w.FoundingUntil)})
	}
	return out, nil
}

func (t reviewTx) LockGuarantee(ctx context.Context) error {
	return t.q.LockMonthExclusive(ctx, creatorcashdb.LockMonthExclusiveParams{LockClass: guaranteeLockClass, MonthKey: 0})
}

func (t reviewTx) LockGuaranteeLine(ctx context.Context, userID string, month time.Time) (creatorcash.GuaranteeLine, bool, error) {
	row, err := t.q.LockGuaranteeLine(ctx, creatorcashdb.LockGuaranteeLineParams{UserID: userID, PeriodMonth: date(month)})
	if errors.Is(err, pgx.ErrNoRows) {
		return creatorcash.GuaranteeLine{}, false, nil
	}
	return guaranteeLine(row), err == nil, err
}

func (t reviewTx) ApprovedCounts(ctx context.Context, userID string, month time.Time) (creatorcash.GuaranteeCounts, error) {
	c, err := t.q.GuaranteeApprovedCounts(ctx, creatorcashdb.GuaranteeApprovedCountsParams{PeriodMonth: date(month), UserID: userID})
	return creatorcash.GuaranteeCounts{MonthLines: int(c.MonthLines), MonthLAK: c.MonthLak, CreatorLines: int(c.CreatorLines), Creators: int(c.Creators)}, err
}

func (t reviewTx) InsertGuaranteeTopup(ctx context.Context, l creatorcash.GuaranteeLine, by string, at time.Time) (int64, error) {
	id, err := t.q.InsertGuaranteeTopup(ctx, creatorcashdb.InsertGuaranteeTopupParams{UserID: l.UserID, AmountLak: l.TopupLAK,
		IdempotencyKey: creatorcash.GuaranteeTopupKey(l.UserID, l.Month), PeriodMonth: date(l.Month),
		Reason: pgtype.Text{String: creatorcash.GuaranteeReason, Valid: true}, CreatedBy: by, CreatedAt: ts(at)})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return 0, creatorcash.ErrKeyTaken
	}
	return id, err
}

func (t reviewTx) DecideGuaranteeLine(ctx context.Context, l creatorcash.GuaranteeLine) error {
	p := creatorcashdb.DecideGuaranteeLineParams{Outcome: l.Outcome, DecidedBy: pgtype.Text{String: l.DecidedBy, Valid: true},
		DecidedAt: ts(*l.DecidedAt), UserID: l.UserID, PeriodMonth: date(l.Month)}
	if l.EntryID != nil {
		p.EntryID = pgtype.Int8{Int64: *l.EntryID, Valid: true}
	}
	if l.Reason != "" {
		p.Reason = pgtype.Text{String: l.Reason, Valid: true}
	}
	n, err := t.q.DecideGuaranteeLine(ctx, p)
	if err == nil && n != 1 {
		return fmt.Errorf("guarantee line %s %s: %d rows decided under its lock", l.UserID, l.Month.Format("2006-01"), n)
	}
	return err
}

func guaranteeLines(rows []creatorcashdb.GuaranteeLine) []creatorcash.GuaranteeLine {
	out := make([]creatorcash.GuaranteeLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, guaranteeLine(r))
	}
	return out
}

func guaranteeLine(r creatorcashdb.GuaranteeLine) creatorcash.GuaranteeLine {
	l := creatorcash.GuaranteeLine{UserID: r.UserID, Month: r.PeriodMonth.Time, Posts: int64(r.Posts), EarnedLAK: r.EarnedLak,
		GuaranteeLAK: r.GuaranteeLak, TopupLAK: r.TopupLak.Int64, Outcome: r.Outcome, DecidedBy: r.DecidedBy.String,
		Reason: r.Reason.String, CreatedAt: r.CreatedAt.Time}
	if r.EntryID.Valid {
		l.EntryID = &r.EntryID.Int64
	}
	if r.DecidedAt.Valid {
		l.DecidedAt = &r.DecidedAt.Time
	}
	return l
}

func optDate(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	return &d.Time
}
