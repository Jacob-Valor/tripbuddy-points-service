// Package config loads settings from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
)

// minSecretLen is the shortest JWT_SECRET / EVENTS_SECRET accepted (256-bit HMAC keys).
const minSecretLen = 32

// Config is the cmd/api configuration.
type Config struct {
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
	DBMaxConns  int32  `env:"DB_MAX_CONNS" envDefault:"10"`
	// JWTSecret verifies the backend's HS256 tokens until JWKS_URL is set (TechStack T4); then it is
	// neither used nor checked (UsesJWKS).
	JWTSecret       string `env:"JWT_SECRET"`
	JWKSURL         string `env:"JWKS_URL"`
	JWKS            JWKS
	EventsSecret    string        `env:"EVENTS_SECRET,required,notEmpty"`
	AdminSecret     string        `env:"ADMIN_SECRET,required,notEmpty"`
	Port            int           `env:"PORT" envDefault:"8080"`
	LogLevel        slog.Level    `env:"LOG_LEVEL" envDefault:"info"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"10s"`
	// CreatorLaunchDay is CREATOR_LAUNCH_DAY, the Phase 0b launch Lao date (intent 0041 req. 19):
	// no default; creator.eligibility_changed refuses a Founding window starting before it.
	CreatorLaunchDay time.Time `env:"-"`
	// AgeUnknown is what an earn of a user with no known birth date gets (intent 0052): allow, the
	// default until the backend has sent user.age_changed for every user, or refuse (outcome
	// age_unknown, Spec §3.3) after that switch-over (ops/age-check.md).
	AgeUnknown string `env:"EARN_AGE_UNKNOWN" envDefault:"allow"`
	// CreatorRates price creator.views_qualified (intent 0042 req. 11).
	CreatorRates CreatorRates
	// CreatorBanHoldDays is when a cheating or unknown ban's creator payout hold is due for review
	// (intent 0043 req. 13, Spec:194): the held list says "review due"; nothing moves by itself.
	CreatorBanHoldDays int `env:"CREATOR_BAN_HOLD_DAYS" envDefault:"90"`
}

// MaxBanHoldDays bounds CREATOR_BAN_HOLD_DAYS: a review date more than a year after the ban is a typo.
const MaxBanHoldDays = 365

// RefuseUnknownAge is EARN_AGE_UNKNOWN=refuse.
func (c Config) RefuseUnknownAge() bool { return c.AgeUnknown == "refuse" }

func Load() (Config, error) {
	c, err := env.ParseAs[Config]()
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	day, dayErr := LaunchDay()
	if err := errors.Join(c.validate(), dayErr); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	c.CreatorLaunchDay = day
	return c, nil
}

// LaunchDay reads CREATOR_LAUNCH_DAY (YYYY-MM-DD, required, no default) for every binary that
// handles creator data; a binary that needs it refuses to start without a valid date.
func LaunchDay() (time.Time, error) {
	v, ok := os.LookupEnv("CREATOR_LAUNCH_DAY")
	if !ok || v == "" {
		return time.Time{}, errors.New("CREATOR_LAUNCH_DAY is required (YYYY-MM-DD, the Phase 0b launch Lao date)")
	}
	d, err := time.Parse(time.DateOnly, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("CREATOR_LAUNCH_DAY %q must be a YYYY-MM-DD date", v)
	}
	return d, nil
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
	if c.CreatorBanHoldDays < 1 || c.CreatorBanHoldDays > MaxBanHoldDays {
		errs = append(errs, fmt.Errorf("CREATOR_BAN_HOLD_DAYS must be 1..%d, got %d", MaxBanHoldDays, c.CreatorBanHoldDays))
	}
	if c.AgeUnknown != "refuse" && c.AgeUnknown != "allow" {
		errs = append(errs, fmt.Errorf("EARN_AGE_UNKNOWN must be refuse or allow, got %q", c.AgeUnknown))
	}
	errs = append(errs,
		checkSecret("EVENTS_SECRET", c.EventsSecret),
		checkSecret("ADMIN_SECRET", c.AdminSecret))
	if c.UsesJWKS() {
		errs = append(errs, c.JWKS.check(c.JWKSURL))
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

// JWKS is how EdDSA tokens are trusted once JWKS_URL is set (TechStack §5.1, identity draft 3 §6.2).
type JWKS struct {
	// Issuer is the one iss accepted (ID7), identity's https://identity.<domain>.
	Issuer string `env:"JWT_ISSUER"`
	// StaleIfError is how long the last good keys stay trusted while JWKS fetches fail (ID6).
	StaleIfError time.Duration `env:"JWKS_STALE_IF_ERROR" envDefault:"24h"`
}

func (j JWKS) check(jwksURL string) error {
	errs := []error{checkURL("JWKS_URL", jwksURL)}
	if j.Issuer == "" {
		errs = append(errs, errors.New("JWT_ISSUER is required with JWKS_URL"))
	} else {
		errs = append(errs, checkURL("JWT_ISSUER", j.Issuer))
	}
	// Shorter than the refresh age would refuse good keys before a refresh is even tried.
	if j.StaleIfError < auth.KeySetMaxAge {
		errs = append(errs, fmt.Errorf("JWKS_STALE_IF_ERROR must be at least %s", auth.KeySetMaxAge))
	}
	return errors.Join(errs...)
}
