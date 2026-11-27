// Command api serves the Buddy Point HTTP API.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/api"
	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorpoints"
	creatorpointspg "github.com/paperplanehq/tripbuddy-points-service/internal/creatorpoints/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	killswitchpg "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn/pgnonces"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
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
	pool, err := pgutil.Connect(ctx, cfg.DatabaseURL, pgutil.API(cfg.DBMaxConns))
	if err != nil {
		return nil, nil, err
	}

	repo := killswitchpg.New(pool)
	switches := killswitch.NewService(repo, nil)
	svc := ledger.NewService(ledgerpg.New(pool), repo, earn.Default, nil)
	creator := creatorpoints.NewService(creatorpointspg.New(pool), repo, creatorSettings(cfg), nil, uuid.NewString)
	handler := api.NewRouter(api.Deps{
		Ledger: svc, KillSwitches: switches, Creator: creator, Ping: pool.Ping, Log: log,
		Tokens: tokenVerifier(cfg, log), EventsSecret: cfg.EventsSecret, AdminSecret: cfg.AdminSecret,
		Nonces: pgnonces.New(pool),
	})
	return serve.Server(cfg.Port, handler), pool, nil
}

func creatorSettings(cfg config.Config) creatorpoints.Settings {
	return creatorpoints.Settings{
		LAKPerPoint: cfg.CreatorLAKPerPoint, MinCashOutPoints: cfg.CreatorMinCashOutPoints,
		PayoutDaysMin: cfg.CreatorPayoutDaysMin, PayoutDaysMax: cfg.CreatorPayoutDaysMax,
		ViewPointsPer1000: cfg.CreatorViewPointsPer1000, ClickPoints: cfg.CreatorClickPoints,
		MinWatchSeconds: cfg.CreatorMinWatchSeconds,
	}
}

// tokenVerifier follows config.Config.UsesJWKS: EdDSA via the backend's JWKS, else the HS256 secret
// (TechStack T4 transition: once JWKS_URL is set, HS256 tokens are refused).
func tokenVerifier(cfg config.Config, log *slog.Logger) api.TokenVerifier {
	if cfg.UsesJWKS() {
		return authn.NewKeySet(cfg.JWKSURL, log)
	}
	return authn.HS256(cfg.JWTSecret)
}

func run(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	srv, pool, err := newServer(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer pool.Close()
	return serve.Run(ctx, log, srv, cfg.ShutdownTimeout)
}
