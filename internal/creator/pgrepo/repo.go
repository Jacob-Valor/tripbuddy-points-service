// Package pgrepo is internal/creator's Postgres adapter (creatordb, from db/queries/creator.sql):
// the creator.eligibility_changed write inside the ledger's event transaction, the creators row
// lock every creator-cash writer takes first (EnsureCreator, LockCreator), and the staff reads.
package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creator/pgrepo/creatordb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Row is a locked creators row.
type Row struct {
	UserID             string
	Version            int64
	PayoutReady        bool
	PayoutReadyFirstAt *time.Time
	UpdatedAt          time.Time
}

// Tx is the creators row inside a transaction another adapter owns. Lock order: the creators row
// first (after inbound_events in the event transaction; after 0042's month advisory lock).
type Tx struct{ q *creatordb.Queries }

func WithTx(t pgx.Tx) Tx { return Tx{q: creatordb.New(t)} }

// EnsureCreator inserts (user_id, updated_at) when the user has no row: version 0, not
// payout-ready ("never a creator"). Callers lock the row next (LockCreator).
func (t Tx) EnsureCreator(ctx context.Context, userID string, now time.Time) error {
	return t.q.EnsureCreator(ctx, creatordb.EnsureCreatorParams{UserID: userID, UpdatedAt: ts(now)})
}

// LockCreator locks the user's row (SELECT … FOR UPDATE); ok is false when there is none.
func (t Tx) LockCreator(ctx context.Context, userID string) (Row, bool, error) {
	c, err := t.q.LockCreator(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Row{}, false, nil
	}
	if err != nil {
		return Row{}, false, err
	}
	return Row{UserID: c.UserID, Version: c.Version, PayoutReady: c.PayoutReady,
		PayoutReadyFirstAt: optTime(c.PayoutReadyFirstAt), UpdatedAt: c.UpdatedAt.Time}, true, nil
}

// EnsureLocked inserts the user's row when missing, then locks it: the lock of writers that must
// not skip a user with no row (intent 0045's approval, intent 0046's return).
func (t Tx) EnsureLocked(ctx context.Context, userID string, now time.Time) error {
	if err := t.EnsureCreator(ctx, userID, now); err != nil {
		return err
	}
	_, _, err := t.LockCreator(ctx, userID)
	return err
}

// InForce is the snapshot in force on day (the highest version with effective_on <= day), the one
// creator.EligibleOn decides on; nil when there is none (intent 0042 req. 7).
func (t Tx) InForce(ctx context.Context, userID string, day time.Time) (*creator.Snapshot, error) {
	e, err := t.q.SnapshotInForce(ctx, creatordb.SnapshotInForceParams{UserID: userID, Day: date(day)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := snapshot(e)
	return &s, nil
}

// Snapshots is every version effective by day, lowest first (creator.InForce picks per day).
func (t Tx) Snapshots(ctx context.Context, userID string, day time.Time) ([]creator.Snapshot, error) {
	rows, err := t.q.SnapshotsUpTo(ctx, creatordb.SnapshotsUpToParams{UserID: userID, Day: date(day)})
	if err != nil {
		return nil, err
	}
	out := make([]creator.Snapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, snapshot(row))
	}
	return out, nil
}

// Events is the ledger's CreatorEvents port bound to one event transaction.
type Events struct {
	tx        Tx
	launchDay time.Time
	loc       *time.Location
}

// EventsIn binds the port to t; launchDay is CREATOR_LAUNCH_DAY and loc the Lao zone.
func EventsIn(t pgx.Tx, launchDay time.Time, loc *time.Location) Events {
	return Events{tx: WithTx(t), launchDay: launchDay, loc: loc}
}

// ApplyEligibility validates and stores one creator.eligibility_changed (req. 3, 5, 6): ensure and
// lock the creators row, append the snapshot (an already stored version is stale), then move the
// row to a higher version, or let a lower one only move payout_ready_first_at earlier.
func (e Events) ApplyEligibility(ctx context.Context, eventID string, occurredAt, receivedAt time.Time, data []byte) (bool, error) {
	s, err := creator.Validate(data, occurredAt, e.launchDay, e.loc)
	var bad *creator.Invalid
	if errors.As(err, &bad) {
		return false, apperr.Validation(bad.Msg)
	}
	if err != nil {
		return false, err
	}
	if err := e.tx.EnsureCreator(ctx, s.UserID, receivedAt); err != nil {
		return false, err
	}
	row, _, err := e.tx.LockCreator(ctx, s.UserID)
	if err != nil {
		return false, err
	}
	n, err := e.tx.q.InsertSnapshot(ctx, insertParams(s, eventID, receivedAt))
	if err != nil || n == 0 {
		return false, err
	}
	var readyAt pgtype.Timestamptz
	if s.PayoutReady {
		readyAt = ts(s.OccurredAt)
	}
	if s.Version > row.Version {
		return true, e.tx.q.ApplyCreator(ctx, creatordb.ApplyCreatorParams{
			Version: s.Version, PayoutReady: s.PayoutReady, ReadyAt: readyAt, UpdatedAt: ts(receivedAt), UserID: s.UserID,
		})
	}
	if s.PayoutReady {
		_, err = e.tx.q.EarlierPayoutReady(ctx, creatordb.EarlierPayoutReadyParams{ReadyAt: readyAt, UpdatedAt: ts(receivedAt), UserID: s.UserID})
	}
	return false, err
}

func insertParams(s creator.Snapshot, eventID string, receivedAt time.Time) creatordb.InsertSnapshotParams {
	p := creatordb.InsertSnapshotParams{
		UserID: s.UserID, Version: s.Version, EffectiveOn: date(s.EffectiveOn), OccurredAt: ts(s.OccurredAt),
		PayoutReady: s.PayoutReady, FoundingFrom: optDate(s.FoundingFrom), FoundingUntil: optDate(s.FoundingUntil),
		EventID: eventID, ReceivedAt: ts(receivedAt),
	}
	if t := s.Target; t != nil {
		p.TargetMonth = date(t.Month)
		p.TargetMet = pgtype.Bool{Bool: t.Met, Valid: true}
		p.Followers = pgtype.Int4{Int32: int32(t.Followers), Valid: true}             //nolint:gosec // Validate caps it at MaxInt32
		p.FollowersTarget = pgtype.Int4{Int32: int32(t.FollowersTarget), Valid: true} //nolint:gosec // Validate caps it at MaxInt32
		p.Views30d = pgtype.Int8{Int64: t.Views30d, Valid: true}
		p.ViewsTarget = pgtype.Int8{Int64: t.ViewsTarget, Valid: true}
	}
	return p
}

// Repo is the staff read side (creator.Repo).
type Repo struct {
	q *creatordb.Queries
}

var _ creator.Repo = (*Repo)(nil)

func New(pool *pgxpool.Pool) *Repo { return &Repo{q: creatordb.New(pool)} }

func (r *Repo) List(ctx context.Context, f creator.Filter, day time.Time) ([]creator.Creator, error) {
	p := creatordb.ListCreatorsParams{Day: date(day), RowLimit: int32(f.Limit)} //nolint:gosec // clamped to MaxListLimit
	if f.Basis != "" {
		p.Basis = pgtype.Text{String: f.Basis, Valid: true}
	}
	if f.PayoutReady != nil {
		p.PayoutReady = pgtype.Bool{Bool: *f.PayoutReady, Valid: true}
	}
	rows, err := r.q.ListCreators(ctx, p)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]creator.Creator, 0, len(rows))
	for _, row := range rows {
		c := creator.Creator{
			UserID: row.UserID, Version: row.Version, PayoutReady: row.PayoutReady,
			PayoutReadyFirstAt: optTime(row.PayoutReadyFirstAt), UpdatedAt: row.UpdatedAt.Time,
			Latest: creator.Snapshot{
				UserID: row.UserID, Version: row.Version, FoundingFrom: optDateTime(row.FoundingFrom), FoundingUntil: optDateTime(row.FoundingUntil),
				Target: target(row.TargetMonth, row.TargetMet, row.Followers, row.FollowersTarget, row.Views30d, row.ViewsTarget),
			},
		}
		if row.DayVersion > 0 {
			c.InForce = &creator.Snapshot{UserID: row.UserID, Version: row.DayVersion,
				FoundingFrom: optDateTime(row.DayFoundingFrom), FoundingUntil: optDateTime(row.DayFoundingUntil)}
			if row.DayTargetMet.Valid {
				c.InForce.Target = &creator.Target{Met: row.DayTargetMet.Bool}
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func (r *Repo) Get(ctx context.Context, userID string, day time.Time) (creator.Creator, bool, error) {
	row, err := r.q.GetCreator(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return creator.Creator{}, false, nil
	}
	if err != nil {
		return creator.Creator{}, false, pgutil.Busy(ctx, err)
	}
	latest, err := r.q.LatestSnapshot(ctx, userID)
	if err != nil {
		return creator.Creator{}, false, pgutil.Busy(ctx, err)
	}
	c := creator.Creator{UserID: row.UserID, Version: row.Version, PayoutReady: row.PayoutReady,
		PayoutReadyFirstAt: optTime(row.PayoutReadyFirstAt), UpdatedAt: row.UpdatedAt.Time, Latest: snapshot(latest)}
	inForce, err := r.q.SnapshotInForce(ctx, creatordb.SnapshotInForceParams{UserID: userID, Day: date(day)})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return creator.Creator{}, false, pgutil.Busy(ctx, err)
	default:
		s := snapshot(inForce)
		c.InForce = &s
	}
	return c, true, nil
}

func (r *Repo) History(ctx context.Context, userID string) ([]creator.Snapshot, error) {
	rows, err := r.q.CreatorHistory(ctx, userID)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]creator.Snapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, snapshot(row))
	}
	return out, nil
}

// History rows carry their event and receipt for the staff page.
func snapshot(e creatordb.CreatorEligibility) creator.Snapshot {
	return creator.Snapshot{
		UserID: e.UserID, Version: e.Version, PayoutReady: e.PayoutReady,
		FoundingFrom: optDateTime(e.FoundingFrom), FoundingUntil: optDateTime(e.FoundingUntil),
		Target:     target(e.TargetMonth, e.TargetMet, e.Followers, e.FollowersTarget, e.Views30d, e.ViewsTarget),
		OccurredAt: e.OccurredAt.Time, EffectiveOn: e.EffectiveOn.Time, EventID: e.EventID, ReceivedAt: e.ReceivedAt.Time,
	}
}

func target(month pgtype.Date, met pgtype.Bool, followers, followersTarget pgtype.Int4, views, viewsTarget pgtype.Int8) *creator.Target {
	if !month.Valid {
		return nil
	}
	return &creator.Target{Month: month.Time, Met: met.Bool, Followers: int64(followers.Int32), FollowersTarget: int64(followersTarget.Int32),
		Views30d: views.Int64, ViewsTarget: viewsTarget.Int64}
}

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

func optDate(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{}
	}
	return date(*t)
}

func optTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func optDateTime(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	return &d.Time
}
