// Package config loads settings from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// MinSecretLen is the shortest JWT_SECRET / EVENTS_SECRET accepted (256-bit HMAC keys).
const MinSecretLen = 32

// Config is the cmd/api configuration.
type Config struct {
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
	DBMaxConns  int32  `env:"DB_MAX_CONNS" envDefault:"10"`
	// JWTSecret verifies the backend's HS256 tokens until JWKS_URL is set (TechStack T4); then unused.
	JWTSecret       string        `env:"JWT_SECRET"`
	JWKSURL         string        `env:"JWKS_URL"`
	EventsSecret    string        `env:"EVENTS_SECRET,required,notEmpty"`
	AdminSecret     string        `env:"ADMIN_SECRET,required,notEmpty"`
	Port            int           `env:"PORT" envDefault:"8080"`
	LogLevel        slog.Level    `env:"LOG_LEVEL" envDefault:"info"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"10s"`
}

// Load reads and validates Config from the environment.
func Load() (Config, error) {
	c, err := env.ParseAs[Config]()
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return c, nil
}

func (c Config) validate() error {
	var errs []error
	if c.DBMaxConns < 1 {
		errs = append(errs, errors.New("DB_MAX_CONNS must be at least 1"))
	}
	errs = append(errs,
		checkSecret("EVENTS_SECRET", c.EventsSecret),
		checkSecret("ADMIN_SECRET", c.AdminSecret))
	if c.JWKSURL != "" {
		errs = append(errs, checkURL("JWKS_URL", c.JWKSURL))
	}
	if c.JWKSURL == "" || c.JWTSecret != "" {
		errs = append(errs, checkSecret("JWT_SECRET", c.JWTSecret))
		if c.JWTSecret == c.EventsSecret {
			errs = append(errs, errors.New("JWT_SECRET and EVENTS_SECRET must differ"))
		}
	}
	if c.AdminSecret == c.EventsSecret || (c.JWTSecret != "" && c.AdminSecret == c.JWTSecret) {
		errs = append(errs, errors.New("ADMIN_SECRET must differ from JWT_SECRET and EVENTS_SECRET"))
	}
	return errors.Join(errs...)
}

// checkURL accepts only absolute http(s) URLs with a host.
func checkURL(name, v string) error {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("%s must be an absolute http(s) URL", name)
	}
	return nil
}

func checkSecret(name, v string) error {
	switch {
	case len(v) < MinSecretLen:
		return fmt.Errorf("%s must be at least %d characters", name, MinSecretLen)
	case strings.Contains(strings.ToLower(v), "change-me"):
		return fmt.Errorf("%s is still the change-me placeholder", name)
	}
	return nil
}
