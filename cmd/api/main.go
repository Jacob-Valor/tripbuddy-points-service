// Command api serves the Buddy Point HTTP API.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/pgnonces"
	creatorpg "github.com/paperplanehq/tripbuddy-points-service/internal/creator/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	creatorcashpg "github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	killswitchpg "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	monitorpg "github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgrepo"
	payoutpg "github.com/paperplanehq/tripbuddy-points-service/internal/payout/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
	"github.com/paperplanehq/tripbuddy-points-service/internal/server/public"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("api did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)

	ctx, stop := serve.Context()
	err = run(ctx, cfg, log)
	stop()
	if err != nil {
		log.Error("api stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

// newServer connects to Postgres (pool bounded by pgutil.API) and wires the router.
// The caller closes the returned pool after the server stops.
func newServer(ctx context.Context, cfg config.Config, log *slog.Logger) (*http.Server, *pgxpool.Pool, error) {
	// The one rates check (intent 0042 req. 11): refused before anything starts.
	rates, err := creatorcash.NewRates(creatorcash.RateSettings(cfg.CreatorRates))
	if err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	pool, err := pgutil.Connect(ctx, cfg.DatabaseURL, pgutil.API(cfg.DBMaxConns))
	if err != nil {
		return nil, nil, err
	}

	repo := killswitchpg.New(pool)
	switches := killswitch.NewService(repo, nil)
	// creator.eligibility_changed reaches internal/creator through the ledger's port, inside the
	// event transaction (intent 0041).
	creators := func(t pgx.Tx) ledger.CreatorEvents { return creatorpg.EventsIn(t, cfg.CreatorLaunchDay, earn.Lao) }
	// creator.views_qualified reaches internal/creatorcash the same way (intent 0042).
	views := creatorcash.NewViews(rates)
	cash := func(t pgx.Tx) ledger.CreatorCashEvents { return creatorcashpg.EventsIn(t, views) }
	// user.banned and user.unbanned keep creator payout ban holds the same way (intent 0043).
	bans := func(t pgx.Tx) ledger.BanHolds { return payoutpg.BanHoldsIn(t, cfg.CreatorBanHoldDays) }
	ledgerRepo := ledgerpg.New(pool).WithCreators(creators).WithCreatorCash(cash).WithBanHolds(bans)
	settings := earn.Default
	settings.RefuseUnknownAge = cfg.RefuseUnknownAge()
	svc := ledger.NewService(ledgerRepo, repo, settings, nil)
	vouchers := ledger.NewVouchers(svc, ledgerRepo, repo, ledger.DefaultVoucherSettings, nil, nil)
	// Reported alerts land in monitor_alerts (points_app may write it); cmd/monitor delivers them.
	alerts := monitor.Ingest{Store: monitorpg.New(pool), Now: time.Now}
	handler := public.NewRouter(public.Deps{
		Ledger: svc, Vouchers: vouchers, KillSwitches: switches, Alerts: alerts, Ping: pool.Ping, Log: log,
		Tokens: tokenVerifier(cfg, log), EventsSecret: cfg.EventsSecret, AdminSecret: cfg.AdminSecret,
		Nonces: pgnonces.New(pool), CreatorCash: creatorcash.NewMonths(creatorcashpg.New(pool), rates),
	})
	return serve.Server(cfg.Port, handler), pool, nil
}

// tokenVerifier follows config.Config.UsesJWKS: EdDSA via the JWKS for one issuer, else the HS256
// secret (TechStack T4 transition: once JWKS_URL is set, HS256 tokens are refused).
func tokenVerifier(cfg config.Config, log *slog.Logger) auth.Tokens {
	if cfg.UsesJWKS() {
		return auth.NewKeySet(cfg.JWKSURL, cfg.JWKS.Issuer, cfg.JWKS.StaleIfError, log)
	}
	return auth.HS256(cfg.JWTSecret)
}

func run(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	srv, pool, err := newServer(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer pool.Close()
	return serve.Run(ctx, log, srv, cfg.ShutdownTimeout)
}
