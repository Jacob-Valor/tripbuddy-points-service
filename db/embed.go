// Package db embeds the goose migrations and the role script so cmd/migrate and tests run the same files.
package db

import (
	"context"
	"database/sql"
	"embed"
	"io/fs"

	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var Migrations embed.FS

// Roles is db/roles.sql: the runtime role points_app and its grants (idempotent; not a migration).
//
//go:embed roles.sql
var Roles string

// NewMigrator returns a goose provider over the embedded migrations for a Postgres connection.
func NewMigrator(conn *sql.DB) (*goose.Provider, error) {
	dir, err := fs.Sub(Migrations, "migrations")
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectPostgres, conn, dir)
}

// ApplyRoles runs db/roles.sql as one multi-statement exec; conn must be the schema owner.
func ApplyRoles(ctx context.Context, conn *sql.DB) error {
	_, err := conn.ExecContext(ctx, Roles)
	return err
}
