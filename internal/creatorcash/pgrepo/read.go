package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo/creatorcashdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Repo is the read side (creatorcash.Reader), as points_app (cmd/api) or points_admin (cmd/admin).
type Repo struct{ q *creatorcashdb.Queries }

var _ creatorcash.Reader = (*Repo)(nil)

func New(pool *pgxpool.Pool) *Repo { return &Repo{q: creatorcashdb.New(pool)} }

func (r *Repo) Days(ctx context.Context, userID string, month time.Time) ([]creatorcash.DayView, error) {
	rows, err := r.q.CreatorDays(ctx, creatorcashdb.CreatorDaysParams{UserID: userID, FirstDay: date(month), NextFirstDay: date(month.AddDate(0, 1, 0))})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]creatorcash.DayView, 0, len(rows))
	for _, d := range rows {
		out = append(out, creatorcash.DayView{PostID: d.PostID, EarnDay: d.EarnDay.Time, Metric: d.Metric, Quantity: int64(d.Quantity),
			Revision: int64(d.Revision), Outcome: d.Outcome, AmountLAK: d.AmountLak})
	}
	return out, nil
}

func (r *Repo) Run(ctx context.Context, month time.Time) (creatorcash.Run, bool, error) {
	row, err := r.q.GetMonthClose(ctx, date(month))
	if errors.Is(err, pgx.ErrNoRows) {
		return creatorcash.Run{}, false, nil
	}
	if err != nil {
		return creatorcash.Run{}, false, pgutil.Busy(ctx, err)
	}
	run, err := runOf(creatorcashdb.ListMonthClosesRow(row))
	return run, err == nil, err
}

func (r *Repo) Runs(ctx context.Context) ([]creatorcash.Run, error) {
	rows, err := r.q.ListMonthCloses(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]creatorcash.Run, 0, len(rows))
	for _, row := range rows {
		run, err := runOf(row)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, nil
}

func runOf(row creatorcashdb.ListMonthClosesRow) (creatorcash.Run, error) {
	run := creatorcash.Run{Month: row.PeriodMonth.Time, Budget: row.BudgetLak, Cap: row.CapLak, FloorNum: row.FloorRatioNum,
		FloorDen: row.FloorRatioDen, FactorNum: row.FactorNum, FactorDen: row.FactorDen, Full: row.FullLak, Capped: row.CappedLak,
		Cut: row.CutLak, Held: row.HeldLak, Final: row.FinalLak, StartedAt: row.StartedAt.Time, FinishedAt: row.FinishedAt.Time}
	var errs []error
	for _, f := range []struct {
		dst *creatorcash.Rate
		raw string
	}{{&run.Reel, row.ReelRateLak}, {&run.ReelFloor, row.ReelFloorLak}, {&run.Photo, row.PhotoRateLak}, {&run.PhotoFloor, row.PhotoFloorLak}} {
		v, err := creatorcash.ParseRate(f.raw)
		*f.dst = v
		errs = append(errs, err)
	}
	return run, errors.Join(errs...)
}

func (r *Repo) Lines(ctx context.Context, month time.Time) ([]creatorcash.Line, error) {
	rows, err := r.q.MonthLines(ctx, date(month))
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]creatorcash.Line, 0, len(rows))
	for _, l := range rows {
		out = append(out, lineOf(creatorcashdb.GetMonthLineRow(l)))
	}
	return out, nil
}

func (r *Repo) Line(ctx context.Context, userID string, month time.Time) (creatorcash.Line, bool, error) {
	l, err := r.q.GetMonthLine(ctx, creatorcashdb.GetMonthLineParams{PeriodMonth: date(month), UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return creatorcash.Line{}, false, nil
	}
	if err != nil {
		return creatorcash.Line{}, false, pgutil.Busy(ctx, err)
	}
	return lineOf(l), true, nil
}

func lineOf(l creatorcashdb.GetMonthLineRow) creatorcash.Line {
	return creatorcash.Line{UserID: l.UserID, Full: l.FullLak, Capped: l.CappedLak, Cut: l.CutLak, Held: l.HeldLak, Final: l.FinalLak,
		Estimate: l.EstimateLak, EntryID: l.MonthCloseEntryID}
}

func (r *Repo) Holds(ctx context.Context, userID string, staleBefore time.Time) ([]creatorcash.Hold, error) {
	var user pgtype.Text
	if userID != "" {
		user = pgtype.Text{String: userID, Valid: true}
	}
	rows, err := r.q.ListHolds(ctx, creatorcashdb.ListHoldsParams{StaleBefore: ts(staleBefore), UserID: user})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]creatorcash.Hold, 0, len(rows))
	for _, h := range rows {
		hold := creatorcash.Hold{ID: h.ID, Month: h.PeriodMonth.Time, UserID: h.UserID, AmountLAK: h.AmountLak, CreatedAt: h.CreatedAt.Time,
			RequestStatus: h.RequestStatus, RequestKind: h.RequestKind}
		if h.RequestID.Valid {
			hold.RequestID = h.RequestID.String()
		}
		out = append(out, hold)
	}
	return out, nil
}

// Unapproved lists v_creator_cash_unapproved: manual creator cash rows with no approved two-person
// request behind them (cmd/reconcile exits 1 on any).
func (r *Repo) Unapproved(ctx context.Context) ([]creatorcash.Unapproved, error) {
	rows, err := r.q.UnapprovedCreatorCash(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]creatorcash.Unapproved, 0, len(rows))
	for _, u := range rows {
		out = append(out, creatorcash.Unapproved{EntryID: u.EntryID, UserID: u.UserID, Kind: u.Kind, AmountLAK: u.AmountLak})
	}
	return out, nil
}
