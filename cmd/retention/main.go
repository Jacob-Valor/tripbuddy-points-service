// Command retention nulls the raw payload of inbound events older than INBOUND_PAYLOAD_RETENTION
// (default 90 days), in batches, keeping event_id, type, payload_sha256, result and received_at for
// dedupe replay (intent 0014), then deletes expired request nonces (intent 0015). Runs as the
// runtime role (DATABASE_URL); no arguments.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn/pgnonces"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := serve.Context()
	err := run(ctx, log, os.Args[1:], time.Now)
	stop()
	if err != nil {
		log.Error("retention failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, args []string, now func() time.Time) error {
	if len(args) != 0 {
		return errors.New("usage: retention (no arguments; DATABASE_URL, INBOUND_PAYLOAD_RETENTION from the environment)")
	}
	cfg, err := config.LoadRetention()
	if err != nil {
		return err
	}
	pool, err := pgutil.Open(ctx, cfg.DatabaseURL, pgutil.Retention)
	if err != nil {
		return err
	}
	defer pool.Close()
	at := now()
	cutoff := at.Add(-cfg.PayloadRetention)
	n, err := ledger.PruneInboundPayloads(ctx, pgrepo.New(pool), cutoff, ledger.PruneBatch)
	log.Info("retention", slog.Time("cutoff", cutoff), slog.Int64("payloads_pruned", n))
	if err != nil {
		return fmt.Errorf("retention: %w", err)
	}
	d, err := pgnonces.New(pool).DeleteExpired(ctx, at)
	log.Info("nonce cleanup", slog.Int64("nonces_deleted", d))
	if err != nil {
		return fmt.Errorf("nonce cleanup: %w", err)
	}
	return nil
}
