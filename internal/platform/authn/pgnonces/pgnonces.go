// Package pgnonces implements authn.Nonces on request_nonces with pgx and sqlc (noncedb, from
// db/queries/nonces.sql), shared by every API replica. cmd/retention deletes expired rows.
package pgnonces

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn/pgnonces/noncedb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

type Store struct{ q *noncedb.Queries }

var _ authn.Nonces = (*Store)(nil)

func New(pool *pgxpool.Pool) *Store { return &Store{q: noncedb.New(pool)} }

func (s *Store) Use(ctx context.Context, caller, nonce string, expires time.Time) (bool, error) {
	n, err := s.q.UseNonce(ctx, noncedb.UseNonceParams{
		Caller: caller, Nonce: nonce, ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
	})
	return n == 1, pgutil.Busy(ctx, err)
}

// DeleteExpired removes nonces whose expiry is at or before now and reports how many.
func (s *Store) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	n, err := s.q.DeleteExpiredNonces(ctx, pgtype.Timestamptz{Time: now, Valid: true})
	return n, pgutil.Busy(ctx, err)
}
