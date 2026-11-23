// Package pgutil holds what every Postgres adapter shares: the API's pool limits and which errors
// are worth a retry. Only adapters (pgrepo, pgstore) and cmd/* import it.
package pgutil

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolConfig parses dsn and bounds how long the API waits on Postgres, so a stuck transaction or a
// hot wallet row fails fast (a retryable error, answered 503) instead of exhausting the pool.
func PoolConfig(dsn string, maxConns int32) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = maxConns
	rp := cfg.ConnConfig.RuntimeParams
	rp["lock_timeout"] = "5s"
	rp["statement_timeout"] = "10s"
	rp["idle_in_transaction_session_timeout"] = "15s"
	return cfg, nil
}

// Postgres errors after which nothing was written and a retry may succeed.
var retryable = map[string]bool{
	"55P03": true, // lock_not_available (lock_timeout)
	"57014": true, // query_canceled (statement_timeout)
	"40P01": true, // deadlock_detected
	"40001": true, // serialization_failure
}

// Retryable reports whether err is the database giving up (timeouts, deadlock, serialization), so the
// caller may retry. When ctx ended (client gone, deadline) the error is the caller's, not the
// database's: a cancel also surfaces as 57014.
func Retryable(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	var pe *pgconn.PgError
	return errors.As(err, &pe) && retryable[pe.Code]
}
