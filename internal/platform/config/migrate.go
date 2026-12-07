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
