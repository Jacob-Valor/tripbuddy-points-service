package config

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/caarlos0/env/v11"
)

// Dashboard is the cmd/dashboard configuration. It holds no secret: BackendURL, Environment and
// RunbookURL and IdentityInviteURL reach the browser through /config.json; IdentityURL is where the staff session calls
// are forwarded.
type Dashboard struct {
	BackendURL  string `env:"BACKEND_URL,required,notEmpty"`
	IdentityURL string `env:"IDENTITY_URL,required,notEmpty"`
	Environment string `env:"ENVIRONMENT" envDefault:"dev"`
	RunbookURL  string `env:"RUNBOOK_URL" envDefault:"https://github.com/paperplanehq/tripbuddy-points-service/blob/main/ops/monitor.md"`
	// IdentityInviteURL is identity's Founding Creator invite page (intent 0044); empty until identity
	// ships it, and the dashboard then shows Invite disabled.
	IdentityInviteURL string        `env:"IDENTITY_INVITE_URL"`
	Port              int           `env:"PORT" envDefault:"8082"`
	LogLevel          slog.Level    `env:"LOG_LEVEL" envDefault:"info"`
	ShutdownTimeout   time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"10s"`
}

func LoadDashboard() (Dashboard, error) {
	c, err := env.ParseAs[Dashboard]()
	if err != nil {
		return Dashboard{}, fmt.Errorf("config: %w", err)
	}
	errs := []error{checkURL("BACKEND_URL", c.BackendURL), checkURL("IDENTITY_URL", c.IdentityURL)}
	if c.IdentityInviteURL != "" {
		errs = append(errs, checkURL("IDENTITY_INVITE_URL", c.IdentityInviteURL))
	}
	if !slices.Contains([]string{"dev", "uat", "prod"}, c.Environment) {
		errs = append(errs, errors.New("ENVIRONMENT must be dev, uat or prod"))
	}
	if err := errors.Join(errs...); err != nil {
		return Dashboard{}, fmt.Errorf("config: %w", err)
	}
	return c, nil
}
