package config

import (
	"errors"
	"fmt"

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

// LoadReconcile reads Reconcile from the environment.
func LoadReconcile() (Reconcile, error) {
	c, err := env.ParseAs[Reconcile]()
	if err != nil {
		return Reconcile{}, fmt.Errorf("config: %w", err)
	}
	return c, nil
}
