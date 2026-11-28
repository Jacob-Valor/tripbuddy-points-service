// Package pgrepo implements killswitch.Repo with pgx and sqlc (killswitchdb, from
// db/queries/kill_switches.sql). It is also the ledger's Switches port.
package pgrepo

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo/killswitchdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

type Repo struct {
	pool *pgxpool.Pool
	q    *killswitchdb.Queries
}

var _ killswitch.Repo = (*Repo)(nil)

func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool, q: killswitchdb.New(pool)} }

func (r *Repo) List(ctx context.Context) ([]killswitch.Switch, error) {
	rows, err := r.q.ListKillSwitches(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]killswitch.Switch, 0, len(rows))
	for _, k := range rows {
		out = append(out, toSwitch(k))
	}
	return out, nil
}

func (r *Repo) Off(ctx context.Context, keys ...string) ([]string, error) {
	off, err := r.q.OffKillSwitches(ctx, keys)
	return off, pgutil.Busy(ctx, err)
}

func (r *Repo) Save(ctx context.Context, s killswitch.Switch) (killswitch.Switch, error) {
	var saved killswitch.Switch
	err := pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		q := r.q.WithTx(t)
		row, err := q.UpsertKillSwitch(ctx, killswitchdb.UpsertKillSwitchParams{
			Key: s.Key, Off: s.Off, Reason: s.Reason, ChangedBy: s.ChangedBy, ChangedAt: ts(s.ChangedAt),
		})
		if err != nil {
			return err
		}
		saved = toSwitch(row)
		return q.InsertKillSwitchChange(ctx, killswitchdb.InsertKillSwitchChangeParams{
			Key: s.Key, Off: s.Off, Reason: s.Reason, ActorID: s.ChangedBy, ChangedAt: ts(s.ChangedAt),
		})
	})
	return saved, pgutil.Busy(ctx, err)
}

func toSwitch(k killswitchdb.KillSwitch) killswitch.Switch {
	return killswitch.Switch{Key: k.Key, Off: k.Off, Reason: k.Reason, ChangedBy: k.ChangedBy, ChangedAt: k.ChangedAt.Time.UTC()}
}

// ts is how every instant reaches Postgres, which keeps microseconds.
func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.Truncate(time.Microsecond), Valid: true}
}
