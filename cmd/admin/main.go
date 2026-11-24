// Command admin serves the staff API behind the points dashboard, as points_admin.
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

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	adjustpg "github.com/paperplanehq/tripbuddy-points-service/internal/adjust/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/adminapi"
	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	killswitchpg "github.com/paperplanehq/tripbuddy-points-service/internal/killswitch/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	ledgerpg "github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	monitorpg "github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgstore"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
	reportpg "github.com/paperplanehq/tripbuddy-points-service/internal/report/pgstore"
)

func main() {
	cfg, err := config.LoadAdmin()
	if err != nil {
		slog.Error("admin did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = run(ctx, cfg, log)
	stop()
	if err != nil {
		log.Error("admin stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

// newServer connects as points_admin and wires the staff API; the caller closes the pool.
func newServer(ctx context.Context, cfg config.Admin, log *slog.Logger) (*http.Server, *pgxpool.Pool, error) {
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
	led := ledger.NewService(ledgerpg.New(pool), switches, earn.Default, nil)
	adj := adjust.NewService(adjustpg.New(pool), led, adjustpg.Bind, adjust.Settings{ApprovalThreshold: cfg.ApprovalThreshold}, nil)
	srv := &http.Server{
		Addr: net.JoinHostPort("", strconv.Itoa(cfg.Port)),
		Handler: adminapi.NewRouter(adminapi.Deps{
			Tokens:       authn.NewKeySet(cfg.JWKSURL, &http.Client{Timeout: 5 * time.Second}, time.Now),
			Adjustments:  adj,
			Wallets:      led,
			KillSwitches: switches,
			Alerts:       monitorpg.New(pool),
			Reports:      reportpg.New(pool),
			Ping:         pool.Ping,
			Log:          log,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return srv, pool, nil
}

// run serves until ctx ends, then drains in-flight requests for up to cfg.ShutdownTimeout.
func run(ctx context.Context, cfg config.Admin, log *slog.Logger) error {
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
