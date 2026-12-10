package config

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
)

// Admin is the cmd/admin (staff API) configuration. It runs as points_admin and only accepts
// EdDSA staff tokens, so JWKS_URL and JWT_ISSUER are required and there is no HS256 secret.
type Admin struct {
	DatabaseURL       string `env:"ADMIN_DATABASE_URL,required,notEmpty"`
	DBMaxConns        int32  `env:"DB_MAX_CONNS" envDefault:"5"`
	JWKSURL           string `env:"JWKS_URL,required,notEmpty"`
	JWKS              JWKS
	ApprovalThreshold int `env:"ADJUST_APPROVAL_THRESHOLD" envDefault:"1000"`
	// StaffRequireTOTP refuses staff tokens whose amr lacks totp (T36, ID13): off through 0a, on before 1a.
	StaffRequireTOTP bool `env:"STAFF_REQUIRE_TOTP" envDefault:"false"`
	// StepUpMaxAge is the oldest auth_time accepted for approve / reject and turning a switch back on (ID13).
	StepUpMaxAge    time.Duration `env:"STEP_UP_MAX_AGE" envDefault:"5m"`
	Port            int           `env:"PORT" envDefault:"8081"`
	LogLevel        slog.Level    `env:"LOG_LEVEL" envDefault:"info"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"10s"`

	// Per staff user, per pod (staff.Limits): writes refill at the rate with a burst, reads
	// may all come at once.
	StaffWritesPerMinute int `env:"STAFF_WRITES_PER_MINUTE" envDefault:"10"`
	StaffWriteBurst      int `env:"STAFF_WRITE_BURST" envDefault:"5"`
	StaffReadsPerMinute  int `env:"STAFF_READS_PER_MINUTE" envDefault:"120"`

	// DeletionGraceDays is cmd/deletion's grace, read here only to show staff the forfeit due date
	// (intent 0057); set it to the job's value.
	DeletionGraceDays int `env:"DELETION_GRACE_DAYS" envDefault:"30"`
	// CreatorRates: the cap caps a creator's estimate before the month closes (intent 0042 req. 12).
	CreatorRates CreatorRates
}

func LoadAdmin() (Admin, error) {
	c, err := env.ParseAs[Admin]()
	if err != nil {
		return Admin{}, fmt.Errorf("config: %w", err)
	}
	var errs []error
	if c.DBMaxConns < 1 {
		errs = append(errs, errors.New("DB_MAX_CONNS must be at least 1"))
	}
	if c.ApprovalThreshold < 1 {
		errs = append(errs, errors.New("ADJUST_APPROVAL_THRESHOLD must be at least 1"))
	}
	for _, n := range []struct {
		name string
		v    int
	}{{"STAFF_WRITES_PER_MINUTE", c.StaffWritesPerMinute}, {"STAFF_WRITE_BURST", c.StaffWriteBurst}, {"STAFF_READS_PER_MINUTE", c.StaffReadsPerMinute}} {
		if n.v < 1 {
			errs = append(errs, fmt.Errorf("%s must be at least 1", n.name))
		}
	}
	errs = append(errs, checkGraceDays(c.DeletionGraceDays))
	if c.StepUpMaxAge <= 0 {
		errs = append(errs, errors.New("STEP_UP_MAX_AGE must be positive"))
	}
	errs = append(errs, c.JWKS.check(c.JWKSURL))
	if err := errors.Join(errs...); err != nil {
		return Admin{}, fmt.Errorf("config: %w", err)
	}
	return c, nil
}
