package config

import (
	"errors"
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
)

// Migrate is the cmd/migrate configuration. Migrations run as the schema owner
// (MIGRATE_DATABASE_URL); the API runs as the restricted points_app role (db/roles.sql).
type Migrate struct {
	MigrateDatabaseURL string `env:"MIGRATE_DATABASE_URL"`
	DatabaseURL        string `env:"DATABASE_URL"`
}

// LoadMigrate returns the migration database URL; fellBack reports that MIGRATE_DATABASE_URL was
// unset and DATABASE_URL is used instead.
func LoadMigrate() (url string, fellBack bool, err error) {
	c, err := env.ParseAs[Migrate]()
	if err != nil {
		return "", false, fmt.Errorf("config: %w", err)
	}
	switch {
	case c.MigrateDatabaseURL != "":
		return c.MigrateDatabaseURL, false, nil
	case c.DatabaseURL != "":
		return c.DatabaseURL, true, nil
	}
	return "", false, errors.New("config: MIGRATE_DATABASE_URL (or DATABASE_URL) is required")
}

// Reconcile is the cmd/reconcile configuration: read-only, so the runtime role (points_app) is enough.
type Reconcile struct {
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
}

func LoadReconcile() (Reconcile, error) {
	c, err := env.ParseAs[Reconcile]()
	if err != nil {
		return Reconcile{}, fmt.Errorf("config: %w", err)
	}
	return c, nil
}

// ImportWallets is the cmd/import-wallets configuration (Spec B.0, intent 0025). The runtime role
// (points_app) has every grant the import needs: entries, wallets, creator rows, wallet_migrations.
type ImportWallets struct {
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
}

func LoadImportWallets() (ImportWallets, error) {
	c, err := env.ParseAs[ImportWallets]()
	if err != nil {
		return ImportWallets{}, fmt.Errorf("config: %w", err)
	}
	return c, nil
}

// ReturnMigratedCash is the cmd/return-migrated-cash configuration (intent 0046), run as the
// runtime role (points_app). Dry run unless RETURN_APPLY=true; LaunchDay is CREATOR_LAUNCH_DAY.
type ReturnMigratedCash struct {
	DatabaseURL string    `env:"DATABASE_URL,required,notEmpty"`
	Apply       bool      `env:"RETURN_APPLY" envDefault:"false"`
	LaunchDay   time.Time `env:"-"`
}

func LoadReturnMigratedCash() (ReturnMigratedCash, error) {
	c, err := env.ParseAs[ReturnMigratedCash]()
	day, dayErr := LaunchDay()
	if err := errors.Join(err, dayErr); err != nil {
		return ReturnMigratedCash{}, fmt.Errorf("config: %w", err)
	}
	c.LaunchDay = day
	return c, nil
}

// Retention is the cmd/retention configuration, run as the runtime role (points_app): it has UPDATE
// on inbound_events and DELETE on request_nonces. Payloads received more than PayloadRetention ago are
// nulled; expired nonces are deleted.
type Retention struct {
	DatabaseURL      string        `env:"DATABASE_URL,required,notEmpty"`
	PayloadRetention time.Duration `env:"INBOUND_PAYLOAD_RETENTION" envDefault:"2160h"`
}

func LoadRetention() (Retention, error) {
	c, err := env.ParseAs[Retention]()
	if err != nil {
		return Retention{}, fmt.Errorf("config: %w", err)
	}
	if c.PayloadRetention <= 0 {
		return Retention{}, fmt.Errorf("config: INBOUND_PAYLOAD_RETENTION must be > 0, got %s", c.PayloadRetention)
	}
	return c, nil
}

// Expiry is the cmd/expire configuration (intent 0035), run as the runtime role (points_app): it
// writes entries and wallets as the API does. Dry run unless EXPIRY_APPLY=true.
type Expiry struct {
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
	Apply       bool   `env:"EXPIRY_APPLY" envDefault:"false"`
	Months      int    `env:"EXPIRY_INACTIVE_MONTHS" envDefault:"12"`
	MaxUsers    int    `env:"EXPIRY_MAX_USERS" envDefault:"5000"`
}

func LoadExpiry() (Expiry, error) {
	c, err := env.ParseAs[Expiry]()
	if err != nil {
		return Expiry{}, fmt.Errorf("config: %w", err)
	}
	if c.Months < 1 || c.Months > 120 {
		return Expiry{}, fmt.Errorf("config: EXPIRY_INACTIVE_MONTHS must be 1..120, got %d", c.Months)
	}
	if c.MaxUsers < 1 {
		return Expiry{}, fmt.Errorf("config: EXPIRY_MAX_USERS must be > 0, got %d", c.MaxUsers)
	}
	return c, nil
}

// VoucherExpiry is the cmd/expire-vouchers configuration (intent 0034), run as the runtime role
// (points_app): it closes issued vouchers past their validity and refunds them, as the API does.
type VoucherExpiry struct {
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
	MaxVouchers int    `env:"VOUCHER_EXPIRY_MAX" envDefault:"5000"`
}

func LoadVoucherExpiry() (VoucherExpiry, error) {
	c, err := env.ParseAs[VoucherExpiry]()
	if err != nil {
		return VoucherExpiry{}, fmt.Errorf("config: %w", err)
	}
	if c.MaxVouchers < 1 {
		return VoucherExpiry{}, fmt.Errorf("config: VOUCHER_EXPIRY_MAX must be > 0, got %d", c.MaxVouchers)
	}
	return c, nil
}

// Deletion is the cmd/deletion configuration (intent 0053), run as the runtime role (points_app).
// Dry run unless DELETION_APPLY=true.
type Deletion struct {
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
	Apply       bool   `env:"DELETION_APPLY" envDefault:"false"`
	GraceDays   int    `env:"DELETION_GRACE_DAYS" envDefault:"30"`
	MaxUsers    int    `env:"DELETION_MAX_USERS" envDefault:"5000"`
}

func LoadDeletion() (Deletion, error) {
	c, err := env.ParseAs[Deletion]()
	if err != nil {
		return Deletion{}, fmt.Errorf("config: %w", err)
	}
	if err := checkGraceDays(c.GraceDays); err != nil {
		return Deletion{}, fmt.Errorf("config: %w", err)
	}
	if c.MaxUsers < 1 {
		return Deletion{}, fmt.Errorf("config: DELETION_MAX_USERS must be > 0, got %d", c.MaxUsers)
	}
	return c, nil
}

// checkGraceDays is the DELETION_GRACE_DAYS range, shared by cmd/deletion and cmd/admin.
func checkGraceDays(days int) error {
	if days < 1 || days > 365 {
		return fmt.Errorf("DELETION_GRACE_DAYS must be 1..365, got %d", days)
	}
	return nil
}

// Payables is the cmd/payables configuration (intent 0026): the runtime role (points_app) reads
// redeemed vouchers, adds vendor accounts and appends owed lines.
type Payables struct {
	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
	// Batch is how many owed lines one transaction posts.
	Batch int `env:"PAYABLES_BATCH" envDefault:"1000"`
}

func LoadPayables() (Payables, error) {
	c, err := env.ParseAs[Payables]()
	if err != nil {
		return Payables{}, fmt.Errorf("config: %w", err)
	}
	if c.Batch < 1 || c.Batch > 10_000 {
		return Payables{}, fmt.Errorf("config: PAYABLES_BATCH must be 1..10000, got %d", c.Batch)
	}
	return c, nil
}
