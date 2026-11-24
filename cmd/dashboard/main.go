// Command dashboard serves the points dashboard: the React app built into web/dist and embedded
// at compile time (web/embed.go). It talks to no database and holds no secrets.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/dashboard"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
	"github.com/paperplanehq/tripbuddy-points-service/web"
)

func main() {
	cfg, err := config.LoadDashboard()
	if err != nil {
		slog.Error("dashboard did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = run(ctx, cfg, log)
	stop()
	if err != nil {
		log.Error("dashboard stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func dist() (fs.FS, error) { return fs.Sub(web.Dist, "dist") }

func newServer(cfg config.Dashboard, files fs.FS) (*http.Server, error) {
	h, err := dashboard.NewHandler(files, dashboard.RuntimeConfig{BackendURL: cfg.BackendURL, AdminAPIBase: cfg.AdminAPIBase, Environment: cfg.Environment})
	if err != nil {
		return nil, err
	}
	return &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(cfg.Port)),
		Handler:           httpx.RecoverPanics(slog.Default())(h),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}, nil
}

func run(ctx context.Context, cfg config.Dashboard, log *slog.Logger) error {
	files, err := dist()
	if err != nil {
		return err
	}
	srv, err := newServer(cfg, files)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", slog.String("addr", ln.Addr().String()), slog.String("environment", cfg.Environment))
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
	return nil
}
