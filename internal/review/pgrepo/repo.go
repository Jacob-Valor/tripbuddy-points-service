// Package pgrepo opens the staff review decision's transaction: the ledger's review row and entry
// (ledger/pgrepo.WithTx + ledger.Service.DecideReview) and the audit row (audit/pgrepo) commit
// together.
package pgrepo

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/paperplanehq/tripbuddy-points-service/internal/audit/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/review"
)

type Repo struct {
	pool *pgxpool.Pool
	led  *ledger.Service
}

var _ review.Repo = (*Repo)(nil)

func New(pool *pgxpool.Pool, led *ledger.Service) *Repo { return &Repo{pool: pool, led: led} }

func (r *Repo) InTx(ctx context.Context, fn func(review.Tx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(tx{Writer: auditpg.NewWriter(t), led: r.led, ledgerTx: ledgerpg.WithTx(t)})
	}))
}

type tx struct {
	auditpg.Writer
	led      *ledger.Service
	ledgerTx ledger.Tx
}

func (t tx) Decide(ctx context.Context, d ledger.ReviewDecision) (ledger.ReviewDecided, error) {
	return t.led.DecideReview(ctx, t.ledgerTx, d)
}
