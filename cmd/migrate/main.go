// Command migrate manages the database as the schema owner (MIGRATE_DATABASE_URL):
//
//	migrate up|down|status   goose migrations embedded from db/migrations
//	migrate roles            apply db/roles.sql (runtime role points_app and its grants); run after every up
//
// Wallet-vs-ledger reconcile is its own binary: cmd/reconcile.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
)

const usage = "usage: migrate up|down|status|roles"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := serve.Context()
	err := run(ctx, log, os.Args[1:])
	stop()
	if err != nil {
		log.Error("migrate failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, args []string) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	dsn, fellBack, err := config.LoadMigrate()
	if err != nil {
		return err
	}
	if fellBack {
		log.Warn("MIGRATE_DATABASE_URL is unset; using DATABASE_URL. In deployed environments run migrations as the schema owner and the API as points_app (db/roles.sql)")
	}

	switch args[0] {
	case "up", "down", "status":
		return migrate(ctx, log, dsn, args[0])
	case "roles":
		return withSQL(dsn, func(conn *sql.DB) error {
			if err := db.ApplyRoles(ctx, conn); err != nil {
				return fmt.Errorf("roles: %w", err)
			}
			log.Info("roles applied", slog.String("role", "points_app"))
			return nil
		})
	default:
		return fmt.Errorf("unknown command %q: %s", args[0], usage)
	}
}

func withSQL(dsn string, fn func(*sql.DB) error) error {
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return fn(conn)
}

func migrate(ctx context.Context, log *slog.Logger, dsn, command string) error {
	return withSQL(dsn, func(conn *sql.DB) error {
		m, err := db.NewMigrator(conn)
		if err != nil {
			return err
		}
		switch command {
		case "up":
			results, err := m.Up(ctx)
			for _, r := range results {
				log.Info("applied", slog.String("migration", r.Source.Path), slog.Duration("duration", r.Duration))
			}
			if err == nil && len(results) == 0 {
				log.Info("no migrations to apply")
			}
			return err
		case "down":
			r, err := m.Down(ctx)
			if r != nil {
				log.Info("rolled back", slog.String("migration", r.Source.Path), slog.Duration("duration", r.Duration))
			}
			return err
		default:
			statuses, err := m.Status(ctx)
			for _, s := range statuses {
				log.Info("status", slog.String("migration", s.Source.Path), slog.String("state", string(s.State)))
			}
			return err
		}
	})
}
