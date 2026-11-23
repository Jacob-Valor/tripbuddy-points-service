package main

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

var quiet = slog.New(slog.DiscardHandler)

func TestUsageErrors(t *testing.T) {
	t.Setenv("MIGRATE_DATABASE_URL", "postgres://owner@localhost:1/points")
	if err := run(context.Background(), quiet, nil); err == nil {
		t.Error("no command: want usage error")
	}
	for _, cmd := range []string{"sideways", "reconcile"} {
		if err := run(context.Background(), quiet, []string{cmd}); err == nil {
			t.Errorf("%s: want unknown command error", cmd)
		}
	}
	t.Setenv("MIGRATE_DATABASE_URL", "")
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background(), quiet, []string{"up"}); err == nil {
		t.Error("no database url: want error")
	}
}

func TestCommands(t *testing.T) {
	dsn := testpg.ScratchDB(t, "migrate_cmd")
	ctx := context.Background()
	t.Setenv("DATABASE_URL", "")
	t.Setenv("MIGRATE_DATABASE_URL", dsn)
	for _, cmd := range []string{"up", "status", "roles", "roles", "down", "up"} {
		if err := run(ctx, quiet, []string{cmd}); err != nil {
			t.Fatalf("migrate %s: %v", cmd, err)
		}
	}

	// Falls back to DATABASE_URL when MIGRATE_DATABASE_URL is unset.
	t.Setenv("MIGRATE_DATABASE_URL", "")
	t.Setenv("DATABASE_URL", dsn)
	if err := run(ctx, quiet, []string{"status"}); err != nil {
		t.Fatalf("status via DATABASE_URL: %v", err)
	}
}
