// Command dashboard serves the points dashboard: the React app built into web/dist and embedded
// at compile time (web/embed.go), and forwards its staff session calls to identity. It talks to no
// database and holds no secrets.
package main

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"

	"github.com/paperplanehq/tripbuddy-points-service/internal/dashboard"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
	"github.com/paperplanehq/tripbuddy-points-service/web"
)

func main() {
	cfg, err := config.LoadDashboard()
	if err != nil {
		slog.Error("dashboard did not start", slog.Any("error", err))
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, stop := serve.Context()
	err = run(ctx, cfg, log)
	stop()
	if err != nil {
		log.Error("dashboard stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func dist() (fs.FS, error) { return fs.Sub(web.Dist, "dist") }

func newServer(cfg config.Dashboard, files fs.FS) (*http.Server, error) {
	rc := dashboard.RuntimeConfig{BackendURL: cfg.BackendURL, Environment: cfg.Environment, RunbookURL: cfg.RunbookURL, IdentityInviteURL: cfg.IdentityInviteURL}
	h, err := dashboard.NewHandler(files, rc, cfg.IdentityURL)
	if err != nil {
		return nil, err
	}
	return serve.Server(cfg.Port, httpx.RecoverPanics(slog.Default())(h)), nil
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
	return serve.Run(ctx, log.With(slog.String("environment", cfg.Environment)), srv, cfg.ShutdownTimeout)
}
