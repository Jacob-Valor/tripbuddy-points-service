package config

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// Dashboard is the cmd/dashboard configuration. Everything here reaches the browser through
// /config.json, so it must never hold a secret.
type Dashboard struct {
	BackendURL      string        `env:"BACKEND_URL,required,notEmpty"`
	AdminAPIBase    string        `env:"ADMIN_API_BASE" envDefault:"/api/v1/admin"`
	Environment     string        `env:"ENVIRONMENT" envDefault:"dev"`
	Port            int           `env:"PORT" envDefault:"8082"`
	LogLevel        slog.Level    `env:"LOG_LEVEL" envDefault:"info"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"10s"`
}

func LoadDashboard() (Dashboard, error) {
	c, err := env.ParseAs[Dashboard]()
	if err != nil {
		return Dashboard{}, fmt.Errorf("config: %w", err)
	}
	errs := []error{checkURL("BACKEND_URL", c.BackendURL)}
	if !slices.Contains([]string{"dev", "uat", "prod"}, c.Environment) {
		errs = append(errs, errors.New("ENVIRONMENT must be dev, uat or prod"))
	}
	// Same origin only: the staff API is reached through the dashboard's own host (no CORS).
	if !strings.HasPrefix(c.AdminAPIBase, "/") {
		errs = append(errs, errors.New("ADMIN_API_BASE must be a path on this origin"))
	}
	if err := errors.Join(errs...); err != nil {
		return Dashboard{}, fmt.Errorf("config: %w", err)
	}
	return c, nil
}
