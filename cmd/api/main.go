// Command api serves the Buddy Point HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/api"
	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	killswitchpg "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("api did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)

	ctx, stop := shutdownContext()
	err = run(ctx, cfg, log)
	stop()
	if err != nil {
		log.Error("api stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

// shutdownContext ends on SIGINT or SIGTERM (what the orchestrator sends before killing the pod).
func shutdownContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// newServer connects to Postgres (pool bounded by pgutil.PoolConfig) and wires the router.
// The caller closes the returned pool after the server stops.
func newServer(ctx context.Context, cfg config.Config, log *slog.Logger) (*http.Server, *pgxpool.Pool, error) {
	poolCfg, err := pgutil.PoolConfig(cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return nil, nil, fmt.Errorf("database url: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, nil, fmt.Errorf("database: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = pool.Ping(pingCtx)
	cancel()
	if err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("database ping: %w", err)
	}

	switches := killswitch.NewService(killswitchpg.New(pool), nil)
	svc := ledger.NewService(ledgerpg.New(pool), switches, earn.Default, nil)
	srv := &http.Server{
		Addr: net.JoinHostPort("", strconv.Itoa(cfg.Port)),
		Handler: api.NewRouter(api.Deps{
			Ledger: svc, KillSwitches: switches, Log: log,
			Tokens: tokenVerifier(cfg), EventsSecret: cfg.EventsSecret, AdminSecret: cfg.AdminSecret,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return srv, pool, nil
}

// tokenVerifier picks EdDSA via the backend's JWKS when JWKS_URL is set, else the HS256 secret
// (TechStack T4 transition: once JWKS_URL is set, HS256 tokens are refused).
func tokenVerifier(cfg config.Config) api.TokenVerifier {
	if cfg.JWKSURL != "" {
		return authn.NewKeySet(cfg.JWKSURL, &http.Client{Timeout: 5 * time.Second}, time.Now)
	}
	return authn.HS256(cfg.JWTSecret)
}

// run serves until ctx ends, then drains in-flight requests for up to cfg.ShutdownTimeout.
func run(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	srv, pool, err := newServer(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer pool.Close()

	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", slog.String("addr", ln.Addr().String()))
		errc <- srv.Serve(ln)
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down", slog.Duration("timeout", cfg.ShutdownTimeout))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Info("stopped")
	return nil
}
