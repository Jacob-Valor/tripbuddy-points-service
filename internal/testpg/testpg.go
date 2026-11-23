// Package testpg runs one throwaway Postgres (testcontainers, postgres:19-alpine) per test binary.
// Tests skip under -short, or when Docker is missing and CI is unset; with CI set a missing
// container fails the run, so CI can never go green without the database tests.
package testpg

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

const (
	user     = "points"
	password = "points"
	dbName   = "points"
)

var (
	ctr        *postgres.PostgresContainer
	dsn        string
	skipReason string
)

// Main is the body of TestMain: it starts the container, runs setup (e.g. migrations) with the
// owner URL, runs the tests and removes the container.
func Main(m *testing.M, setup func(dsn string) error) int {
	flag.Parse()
	if testing.Short() {
		skipReason = "database test skipped under -short"
		return m.Run()
	}
	ctx := context.Background()
	// Test binaries of one `go test ./...` share a testcontainers session and race to create its
	// reaper container; a short retry absorbs that "name already in use" conflict.
	var c *postgres.PostgresContainer
	var err error
	for attempt := range 3 {
		c, err = postgres.Run(ctx, "postgres:19-alpine",
			postgres.WithDatabase(dbName), postgres.WithUsername(user), postgres.WithPassword(password),
			postgres.BasicWaitStrategies())
		if err == nil || !strings.Contains(err.Error(), "already in use") {
			break
		}
		time.Sleep(time.Duration(attempt+1) * time.Second)
	}
	if err != nil {
		if os.Getenv("CI") != "" {
			fmt.Fprintln(os.Stderr, "CI is set and the Postgres container did not start:", err)
			return 1
		}
		skipReason = "database test needs Docker: " + err.Error()
		return m.Run()
	}
	defer func() { _ = testcontainers.TerminateContainer(c) }()
	ctr = c
	if dsn, err = c.ConnectionString(ctx, "sslmode=disable"); err != nil {
		fmt.Fprintln(os.Stderr, "connection string:", err)
		return 1
	}
	if setup != nil {
		if err := setup(dsn); err != nil {
			fmt.Fprintln(os.Stderr, "test database setup:", err)
			return 1
		}
	}
	return m.Run()
}

// DSN returns the superuser (schema owner) URL of the shared database, or skips the test.
func DSN(t testing.TB) string {
	t.Helper()
	if skipReason != "" {
		t.Skip(skipReason)
	}
	return dsn
}

// ScratchDB creates (or recreates) database name on the same server and returns its owner URL.
func ScratchDB(t testing.TB, name string) string {
	t.Helper()
	base := DSN(t)
	for _, stmt := range []string{"DROP DATABASE IF EXISTS " + name + " WITH (FORCE)", "CREATE DATABASE " + name} {
		code, out, err := ctr.Exec(context.Background(), []string{"psql", "-U", user, "-d", dbName, "-v", "ON_ERROR_STOP=1", "-c", stmt}, tcexec.Multiplexed())
		if err != nil || code != 0 {
			b, _ := io.ReadAll(out)
			t.Fatalf("%s: exit %d %v %s", stmt, code, err, b)
		}
	}
	return strings.Replace(base, "/"+dbName+"?", "/"+name+"?", 1)
}

// WithUser returns url with its credentials replaced.
func WithUser(url, user, password string) string {
	return strings.Replace(url, "points:points@", user+":"+password+"@", 1)
}
