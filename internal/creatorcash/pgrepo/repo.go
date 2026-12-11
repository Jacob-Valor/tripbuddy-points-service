// Package pgrepo is internal/creatorcash's Postgres adapter (creatorcashdb, from
// db/queries/creator_cash.sql): the creator.views_qualified write inside the ledger's event
// transaction, the month close transaction, the guarantee lines (cmd/guarantee) and the read side.
// It inserts only the creator_earnings kinds its module owns.
package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
	creatorpg "github.com/paperplanehq/tripbuddy-points-service/internal/creator/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo/creatorcashdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// monthLockClass is the first key of the month advisory lock (req. 17); the second is YYYYMM.
const monthLockClass = 420042

func monthKey(month time.Time) int32 { return int32(month.Year()*100 + int(month.Month())) } //nolint:gosec // YYYYMM fits int32

// Tx is the creatorcash tables inside a transaction another adapter owns (0045's approval uses it).
type Tx struct {
	q       *creatorcashdb.Queries
	creator creatorpg.Tx
}

func WithTx(t pgx.Tx) Tx { return Tx{q: creatorcashdb.New(t), creator: creatorpg.WithTx(t)} }

var (
	_ creatorcash.ViewsTx = Tx{}
	_ creatorcash.CloseTx = Tx{}
)

func (t Tx) LockMonthShared(ctx context.Context, month time.Time) error {
	return t.q.LockMonthShared(ctx, creatorcashdb.LockMonthSharedParams{LockClass: monthLockClass, MonthKey: monthKey(month)})
}

func (t Tx) LockMonthExclusive(ctx context.Context, month time.Time) error {
	return t.q.LockMonthExclusive(ctx, creatorcashdb.LockMonthExclusiveParams{LockClass: monthLockClass, MonthKey: monthKey(month)})
}

// LockCreator takes the creator's creators row FOR UPDATE (0041's lock); 0042 never inserts one.
func (t Tx) LockCreator(ctx context.Context, userID string) (bool, error) {
	_, ok, err := t.creator.LockCreator(ctx, userID)
	return ok, err
}

func (t Tx) MonthClosed(ctx context.Context, month time.Time) (bool, error) {
	return t.q.MonthClosed(ctx, date(month))
}

func (t Tx) Post(ctx context.Context, postID string) (creatorcash.Post, bool, error) {
	p, err := t.q.GetPost(ctx, postID)
	if errors.Is(err, pgx.ErrNoRows) {
		return creatorcash.Post{}, false, nil
	}
	if err != nil {
		return creatorcash.Post{}, false, err
	}
	return creatorcash.Post{PostID: p.PostID, UserID: p.UserID, Metric: p.Metric, PostedAt: p.PostedAt.Time.UTC(),
		Eligible: p.Eligible, EligibilityBasis: p.EligibilityBasis, EligibilityVersion: p.EligibilityVersion.Int64}, true, nil
}

func (t Tx) Count(ctx context.Context, postID string, day time.Time, revision int64) (int64, bool, error) {
	q, err := t.q.GetViewCount(ctx, creatorcashdb.GetViewCountParams{PostID: postID, EarnDay: date(day), Revision: int32(revision)}) //nolint:gosec // Validate caps it at MaxInt32
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return int64(q), err == nil, err
}

func (t Tx) DayDecided(ctx context.Context, postID string, day time.Time) (bool, error) {
	return t.q.DayDecided(ctx, creatorcashdb.DayDecidedParams{PostID: postID, EarnDay: date(day)})
}

func (t Tx) MaxRevision(ctx context.Context, postID string, day time.Time) (int64, error) {
	r, err := t.q.MaxRevision(ctx, creatorcashdb.MaxRevisionParams{PostID: postID, EarnDay: date(day)})
	return int64(r), err
}

// EligibleOn is 0041's rule over the snapshot 0041's adapter finds in force on day.
func (t Tx) EligibleOn(ctx context.Context, userID string, day time.Time) (creatorcash.Eligibility, error) {
	s, err := t.creator.InForce(ctx, userID, day)
	if err != nil {
		return creatorcash.Eligibility{}, err
	}
	e := creator.EligibleOn(s, day)
	return creatorcash.Eligibility{Eligible: e.Eligible, Basis: e.Basis, Version: e.Version}, nil
}

func (t Tx) UserBanned(ctx context.Context, userID string) (bool, error) {
	return t.q.UserBanned(ctx, userID)
}

func (t Tx) InsertPost(ctx context.Context, p creatorcash.Post, eventID string, at time.Time) error {
	var version pgtype.Int8
	if p.EligibilityVersion > 0 {
		version = pgtype.Int8{Int64: p.EligibilityVersion, Valid: true}
	}
	return t.q.InsertPost(ctx, creatorcashdb.InsertPostParams{PostID: p.PostID, UserID: p.UserID, Metric: p.Metric, PostedAt: ts(p.PostedAt),
		Eligible: p.Eligible, EligibilityBasis: p.EligibilityBasis, EligibilityVersion: version, EventID: eventID, CreatedAt: ts(at)})
}

func (t Tx) InsertCount(ctx context.Context, postID string, day time.Time, revision, quantity int64, eventID string, at time.Time) error {
	return t.q.InsertViewCount(ctx, creatorcashdb.InsertViewCountParams{PostID: postID, EarnDay: date(day),
		Revision: int32(revision), Quantity: int32(quantity), EventID: eventID, CreatedAt: ts(at)}) //nolint:gosec // Validate bounds both
}

func (t Tx) InsertDay(ctx context.Context, d creatorcash.Day) error {
	var entry pgtype.Int8
	if d.AmountLAK > 0 {
		id, err := t.q.InsertPostDayEarning(ctx, creatorcashdb.InsertPostDayEarningParams{
			UserID: d.UserID, AmountLak: d.AmountLAK, IdempotencyKey: creatorcash.PostDayKey(d.PostID, d.EarnDay), PostID: pgtype.Text{String: d.PostID, Valid: true},
			EarnDay: date(d.EarnDay), Metric: pgtype.Text{String: d.Metric, Valid: true}, Quantity: pgtype.Int4{Int32: int32(d.Quantity), Valid: true}, //nolint:gosec // Validate bounds it
			RateLak: d.Rate.String(), CreatedAt: ts(d.CreatedAt),
		})
		if err != nil {
			return err
		}
		entry = pgtype.Int8{Int64: id, Valid: true}
	}
	return t.q.InsertPostDay(ctx, creatorcashdb.InsertPostDayParams{PostID: d.PostID, EarnDay: date(d.EarnDay), UserID: d.UserID,
		Outcome: d.Outcome, RateLak: d.Rate.String(), EntryID: entry, EventID: d.EventID, CreatedAt: ts(d.CreatedAt)})
}

// Creators groups the month's counted days per creator (rows come in user_id byte order) and adds
// each creator's post_day estimate.
func (t Tx) Creators(ctx context.Context, month time.Time) ([]creatorcash.Creator, error) {
	first, next := date(month), date(month.AddDate(0, 1, 0))
	rows, err := t.q.CountedDays(ctx, creatorcashdb.CountedDaysParams{FirstDay: first, NextFirstDay: next})
	if err != nil {
		return nil, err
	}
	var out []creatorcash.Creator
	for _, r := range rows {
		rate, err := creatorcash.ParseRate(r.RateLak)
		if err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].UserID != r.UserID {
			out = append(out, creatorcash.Creator{UserID: r.UserID})
		}
		c := &out[len(out)-1]
		c.Days = append(c.Days, creatorcash.DayCount{Quantity: int64(r.Quantity), Rate: rate})
	}
	for i := range out {
		if out[i].Estimate, err = t.q.Estimate(ctx, creatorcashdb.EstimateParams{UserID: out[i].UserID, FirstDay: first, NextFirstDay: next}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t Tx) WriteLine(ctx context.Context, month time.Time, l creatorcash.Line, at time.Time) error {
	id, err := t.q.InsertMonthCloseEarning(ctx, creatorcashdb.InsertMonthCloseEarningParams{UserID: l.UserID, AmountLak: l.MonthClose(),
		IdempotencyKey: creatorcash.MonthCloseKey(l.UserID, month), PeriodMonth: date(month), CreatedAt: ts(at)})
	if err != nil {
		return err
	}
	err = t.q.InsertMonthLine(ctx, creatorcashdb.InsertMonthLineParams{PeriodMonth: date(month), UserID: l.UserID, FullLak: l.Full,
		CappedLak: l.Capped, CutLak: l.Cut, HeldLak: l.Held, FinalLak: l.Final, EstimateLak: l.Estimate, MonthCloseEntryID: id, CreatedAt: ts(at)})
	if err != nil || l.Held == 0 {
		return err
	}
	return t.q.InsertHold(ctx, creatorcashdb.InsertHoldParams{PeriodMonth: date(month), UserID: l.UserID, AmountLak: l.Held, CreatedAt: ts(at)})
}

func (t Tx) WriteRun(ctx context.Context, r creatorcash.Run) error {
	return t.q.InsertMonthClose(ctx, creatorcashdb.InsertMonthCloseParams{PeriodMonth: date(r.Month), BudgetLak: r.Budget, CapLak: r.Cap,
		ReelRateLak: r.Reel.String(), ReelFloorLak: r.ReelFloor.String(), PhotoRateLak: r.Photo.String(), PhotoFloorLak: r.PhotoFloor.String(),
		FloorRatioNum: r.FloorNum, FloorRatioDen: r.FloorDen, FullLak: r.Full, CappedLak: r.Capped, CutLak: r.Cut, HeldLak: r.Held,
		FinalLak: r.Final, FactorNum: r.FactorNum, FactorDen: r.FactorDen, StartedAt: ts(r.StartedAt), FinishedAt: ts(r.FinishedAt)})
}

// Events is the ledger's CreatorCashEvents port bound to one event transaction.
type Events struct {
	tx    Tx
	views *creatorcash.Views
}

// EventsIn binds the port to t; views carries the rates cmd/api started with.
func EventsIn(t pgx.Tx, views *creatorcash.Views) Events { return Events{tx: WithTx(t), views: views} }

// ApplyViews runs one creator.views_qualified (an invalid payload is an apperr.Invalid).
func (e Events) ApplyViews(ctx context.Context, eventID string, receivedAt time.Time, paused bool, data []byte) (string, int64, error) {
	r, err := e.views.Apply(ctx, e.tx, eventID, receivedAt, paused, data)
	return r.Outcome, r.AmountLAK, err
}

// Store runs the month close in one transaction on the pool (cmd/creatorclose).
type Store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) InTx(ctx context.Context, fn func(creatorcash.CloseTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, s.pool, func(t pgx.Tx) error { return fn(WithTx(t)) }))
}

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

var _ creatorcash.CorrectionTx = Tx{}

// GuaranteeTopup reads the month's guarantee_topup row and whether its guarantee line is pending
// (intent 0044 req. 13). The caller holds the creators lock cmd/guarantee takes before it writes a line.
func (t Tx) GuaranteeTopup(ctx context.Context, userID string, month time.Time) (int64, bool, error) {
	r, err := t.q.GuaranteeTopup(ctx, creatorcashdb.GuaranteeTopupParams{UserID: userID, PeriodMonth: date(month)})
	return r.TopupLak, r.Pending, err
}

// InsertCorrection appends an approved creator cash request's row (intent 0045), created_by the approver.
func (t Tx) InsertCorrection(ctx context.Context, c creatorcash.Correction, amount int64, key string) (int64, error) {
	id, err := t.q.InsertCorrectionEarning(ctx, creatorcashdb.InsertCorrectionEarningParams{UserID: c.UserID, Kind: c.Kind, AmountLak: amount,
		IdempotencyKey: key, ApprovalID: pgtype.Text{String: c.RequestID, Valid: true}, Reason: pgtype.Text{String: c.Reason, Valid: true},
		CreatedBy: c.ApprovedBy, CreatedAt: ts(c.At)})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return 0, creatorcash.ErrKeyTaken
	}
	return id, err
}
