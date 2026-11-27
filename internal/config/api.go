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

// minSecretLen is the shortest JWT_SECRET / EVENTS_SECRET accepted (256-bit HMAC keys).
const minSecretLen = 32

// Config is the cmd/api configuration.
type Config struct {
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
	DBMaxConns  int32  `env:"DB_MAX_CONNS" envDefault:"10"`
	// JWTSecret verifies the backend's HS256 tokens until JWKS_URL is set (TechStack T4); then it is
	// neither used nor checked (UsesJWKS).
	JWTSecret       string        `env:"JWT_SECRET"`
	JWKSURL         string        `env:"JWKS_URL"`
	EventsSecret    string        `env:"EVENTS_SECRET,required,notEmpty"`
	AdminSecret     string        `env:"ADMIN_SECRET,required,notEmpty"`
	Port            int           `env:"PORT" envDefault:"8080"`
	LogLevel        slog.Level    `env:"LOG_LEVEL" envDefault:"info"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"10s"`

	// Creator Points (intent 0016): the rates and limits the server owns and the app only echoes.
	// The defaults are the draft 16 proposals (1 point = 10 LAK, minimum 5,000, 1-3 working days).
	CreatorLAKPerPoint       int64 `env:"CREATOR_LAK_PER_POINT" envDefault:"10"`
	CreatorMinCashOutPoints  int64 `env:"CREATOR_MIN_CASH_OUT_POINTS" envDefault:"5000"`
	CreatorPayoutDaysMin     int   `env:"CREATOR_PAYOUT_DAYS_MIN" envDefault:"1"`
	CreatorPayoutDaysMax     int   `env:"CREATOR_PAYOUT_DAYS_MAX" envDefault:"3"`
	CreatorViewPointsPer1000 int64 `env:"CREATOR_VIEW_POINTS_PER_1000" envDefault:"100"`
	CreatorClickPoints       int64 `env:"CREATOR_CLICK_POINTS" envDefault:"2"`
	// Spec draft 16: 40 s for a Reel, 10 s for a photo; posts are reported as photos until the
	// platform sends the post kind.
	CreatorMinWatchSeconds int `env:"CREATOR_MIN_WATCH_SECONDS" envDefault:"10"`
}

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

// UsesJWKS is the one place that picks the user-token verifier: EdDSA against the backend's JWKS
// when JWKS_URL is set, else HS256 with JWT_SECRET (TechStack T4 transition; once JWKS_URL is set,
// HS256 tokens are refused).
func (c Config) UsesJWKS() bool { return c.JWKSURL != "" }

func (c Config) validate() error {
	var errs []error
	if c.DBMaxConns < 1 {
		errs = append(errs, errors.New("DB_MAX_CONNS must be at least 1"))
	}
	for name, v := range map[string]int64{
		"CREATOR_LAK_PER_POINT": c.CreatorLAKPerPoint, "CREATOR_MIN_CASH_OUT_POINTS": c.CreatorMinCashOutPoints,
		"CREATOR_PAYOUT_DAYS_MIN": int64(c.CreatorPayoutDaysMin), "CREATOR_VIEW_POINTS_PER_1000": c.CreatorViewPointsPer1000,
		"CREATOR_CLICK_POINTS": c.CreatorClickPoints, "CREATOR_MIN_WATCH_SECONDS": int64(c.CreatorMinWatchSeconds),
	} {
		if v < 1 {
			errs = append(errs, fmt.Errorf("%s must be at least 1", name))
		}
	}
	if c.CreatorPayoutDaysMax < c.CreatorPayoutDaysMin {
		errs = append(errs, errors.New("CREATOR_PAYOUT_DAYS_MAX must be at least CREATOR_PAYOUT_DAYS_MIN"))
	}
	errs = append(errs,
		checkSecret("EVENTS_SECRET", c.EventsSecret),
		checkSecret("ADMIN_SECRET", c.AdminSecret))
	if c.UsesJWKS() {
		errs = append(errs, checkURL("JWKS_URL", c.JWKSURL))
	} else {
		errs = append(errs, checkSecret("JWT_SECRET", c.JWTSecret))
		if c.JWTSecret == c.EventsSecret {
			errs = append(errs, errors.New("JWT_SECRET and EVENTS_SECRET must differ"))
		}
	}
	if c.AdminSecret == c.EventsSecret || (!c.UsesJWKS() && c.AdminSecret == c.JWTSecret) {
		errs = append(errs, errors.New("ADMIN_SECRET must differ from JWT_SECRET and EVENTS_SECRET"))
	}
	return errors.Join(errs...)
}

func checkURL(name, v string) error {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("%s must be an absolute http(s) URL", name)
	}
	return nil
}

func checkSecret(name, v string) error {
	switch {
	case len(v) < minSecretLen:
		return fmt.Errorf("%s must be at least %d characters", name, minSecretLen)
	case strings.Contains(strings.ToLower(v), "change-me"):
		return fmt.Errorf("%s is still the change-me placeholder", name)
	}
	return nil
}
