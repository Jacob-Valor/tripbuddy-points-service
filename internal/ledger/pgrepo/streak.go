package pgrepo

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// StreakState is a pool read: the app's streak view.
func (r *Repo) StreakState(ctx context.Context, userID string) (ledger.StreakRecord, error) {
	rec, err := streakState(ctx, r.q, userID)
	return rec, pgutil.Busy(ctx, err)
}

func (t txRepo) StreakState(ctx context.Context, userID string) (ledger.StreakRecord, error) {
	return streakState(ctx, t.q, userID)
}

func streakState(ctx context.Context, q *ledgerdb.Queries, userID string) (ledger.StreakRecord, error) {
	row, err := q.StreakState(ctx, userID)
	if err != nil {
		return ledger.StreakRecord{}, err
	}
	return ledger.StreakRecord{
		StreakState: earn.StreakState{
			LastDay: optDate(row.LastDay), Days: int(row.StreakDay),
			LastFreeFreeze: optDate(row.LastFreeFreeze), BoughtFreezes: int(row.BoughtFreezes),
			FirstRefused: optDate(row.FirstRefused),
		},
		Version: int(row.Version), LastDecided: optDate(row.LastDecidedDay),
	}, nil
}

func (t txRepo) InsertStreakDay(ctx context.Context, d ledger.StreakDay) error {
	version, err := int4(d.Version)
	if err != nil {
		return err
	}
	points, err := int4(d.Points)
	if err != nil {
		return err
	}
	p := ledgerdb.InsertStreakDayParams{
		UserID: d.UserID, Version: version, LaoDay: date(d.LaoDay), Kind: d.Kind, Outcome: d.Outcome,
		BoughtFreezes: int16(min(max(d.BoughtFreezes, 0), 2)), //nolint:gosec // clamped to the column CHECK
		Day7:          d.Day7, Points: points, EventID: d.EventID,
	}
	if d.Days > 0 {
		days, err := int4(d.Days)
		if err != nil {
			return err
		}
		p.StreakDay = pgtype.Int4{Int32: days, Valid: true}
	}
	if d.Freeze != "" {
		p.FreezeUsed = pgtype.Text{String: d.Freeze, Valid: true}
	}
	if d.EntryID != nil {
		p.EntryID = pgtype.Int8{Int64: *d.EntryID, Valid: true}
	}
	if d.BonusEntryID != nil {
		p.BonusEntryID = pgtype.Int8{Int64: *d.BonusEntryID, Valid: true}
	}
	return t.q.InsertStreakDay(ctx, p)
}

func (r *Repo) StreakCandidates(ctx context.Context, day, since time.Time, after string, limit int) ([]ledger.StreakCandidate, error) {
	n, err := int4(limit)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.StreakReminderCandidates(ctx, ledgerdb.StreakReminderCandidatesParams{
		Since: date(since), Day: date(day), After: after, RowLimit: n,
	})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.StreakCandidate, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.StreakCandidate{UserID: row.UserID, State: earn.StreakState{
			LastDay: optDate(row.LaoDay), Days: int(row.StreakDay),
			LastFreeFreeze: optDate(row.LastFreeFreeze), BoughtFreezes: int(row.BoughtFreezes),
			FirstRefused: optDate(row.FirstRefused),
		}})
	}
	return out, nil
}

// optDate is a nullable date column as a Lao date (UTC midnight), zero for NULL.
func optDate(d pgtype.Date) time.Time {
	if !d.Valid {
		return time.Time{}
	}
	return time.Date(d.Time.Year(), d.Time.Month(), d.Time.Day(), 0, 0, 0, 0, time.UTC)
}
