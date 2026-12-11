// Package pgutil holds what the Postgres adapters and programs share: the named pool profiles
// (session limits per kind of program) and which errors are worth a retry. Only adapters (pgrepo,
// pgnonces) and cmd/* import it.
package pgutil

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// APIStatementTimeout is the statement_timeout of the API and admin sessions, and also their
// transaction_timeout (Postgres 17+): a whole write transaction ends within it, so a row commits
// before ledger.FeedHorizon passes and a feed reader cannot step over it.
const APIStatementTimeout = 10 * time.Second

// Every session bounds lock waits and idle transactions, so a stuck transaction or a hot wallet row
// fails fast (a retryable error, answered 503) instead of exhausting the pool.
const (
	lockTimeout              = 5 * time.Second
	idleInTransactionTimeout = 15 * time.Second
)

// reconcileStatementTimeout covers a full wallet-vs-ledger scan (the monitor and cmd/reconcile run it).
const reconcileStatementTimeout = 60 * time.Second

type Profile struct {
	// ApplicationName shows in pg_stat_activity; empty leaves the driver default.
	ApplicationName  string
	MaxConns         int32
	StatementTimeout time.Duration
	// TransactionTimeout bounds a whole transaction; 0 leaves the server default (none).
	TransactionTimeout time.Duration
}

// API is the profile of cmd/api and cmd/admin; maxConns comes from DB_MAX_CONNS.
func API(maxConns int32) Profile {
	return Profile{MaxConns: maxConns, StatementTimeout: APIStatementTimeout, TransactionTimeout: APIStatementTimeout}
}

var (
	// Report lets one statement run for minutes: Spec D.9 scans the whole ledger, which the API's
	// statement_timeout would cancel once the ledger is real.
	Report = Profile{MaxConns: 2, StatementTimeout: 300 * time.Second}
	// Monitor keeps a few connections (the single-instance lock holds one for the process life) and
	// a statement timeout roomy enough for the full reconcile.
	Monitor = Profile{ApplicationName: "points-monitor", MaxConns: 4, StatementTimeout: reconcileStatementTimeout}
	// Reconcile is the one-shot wallet-vs-ledger check.
	Reconcile = Profile{MaxConns: 2, StatementTimeout: reconcileStatementTimeout}
	// Retention is the daily inbound payload prune (cmd/retention): one connection, one batch per statement.
	Retention = Profile{ApplicationName: "points-retention", MaxConns: 1, StatementTimeout: reconcileStatementTimeout}
	// Expire is the daily points expiry (cmd/expire): one connection, one transaction per user.
	Expire = Profile{ApplicationName: "points-expire", MaxConns: 1, StatementTimeout: reconcileStatementTimeout}
	// ExpireVouchers is the hourly voucher expiry (cmd/expire-vouchers, intent 0034): one connection,
	// one transaction per voucher.
	ExpireVouchers = Profile{ApplicationName: "points-expire-vouchers", MaxConns: 1, StatementTimeout: reconcileStatementTimeout}
	// Deletion is the daily account deletion forfeit (cmd/deletion): one connection, one transaction per user.
	Deletion = Profile{ApplicationName: "points-deletion", MaxConns: 1, StatementTimeout: reconcileStatementTimeout}
	// Payables posts vendor owed lines (cmd/payables, intent 0026): one connection, one batch per transaction.
	Payables = Profile{ApplicationName: "points-payables", MaxConns: 1, StatementTimeout: reconcileStatementTimeout}
	// ImportWallets is the one-off old wallet migration (cmd/import-wallets): one transaction per user.
	ImportWallets = Profile{ApplicationName: "points-import-wallets", MaxConns: 1, StatementTimeout: reconcileStatementTimeout}
	// ReturnMigratedCash is the one-off return of migrated creator cash to points
	// (cmd/return-migrated-cash, intent 0046): one transaction per user.
	ReturnMigratedCash = Profile{ApplicationName: "points-return-migrated-cash", MaxConns: 1, StatementTimeout: reconcileStatementTimeout}
	// CreatorClose is the monthly creator cash close (cmd/creatorclose): one connection, one
	// transaction for the whole month.
	CreatorClose = Profile{ApplicationName: "points-creator-close", MaxConns: 1, StatementTimeout: reconcileStatementTimeout}
	// Guarantee is the monthly Founding Creator guarantee lines (cmd/guarantee): one connection, one
	// transaction per creator.
	Guarantee = Profile{ApplicationName: "points-guarantee", MaxConns: 1, StatementTimeout: reconcileStatementTimeout}
)

func (p Profile) Config(dsn string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = p.MaxConns
	rp := cfg.ConnConfig.RuntimeParams
	if p.ApplicationName != "" {
		rp["application_name"] = p.ApplicationName
	}
	// Postgres units: "5m" would be refused, so every timeout is given in seconds.
	rp["lock_timeout"] = seconds(lockTimeout)
	rp["statement_timeout"] = seconds(p.StatementTimeout)
	rp["idle_in_transaction_session_timeout"] = seconds(idleInTransactionTimeout)
	if p.TransactionTimeout > 0 {
		rp["transaction_timeout"] = seconds(p.TransactionTimeout)
	}
	return cfg, nil
}

func seconds(d time.Duration) string { return fmt.Sprintf("%ds", int(d/time.Second)) }

// Open returns a pool for dsn with the profile's limits. Connections are made lazily: the first
// query reports an unreachable database.
func Open(ctx context.Context, dsn string, p Profile) (*pgxpool.Pool, error) {
	cfg, err := p.Config(dsn)
	if err != nil {
		return nil, fmt.Errorf("database url: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	return pool, nil
}

const pingTimeout = 5 * time.Second

// Connect is Open followed by a ping, so a server that cannot reach its database refuses to start.
func Connect(ctx context.Context, dsn string, p Profile) (*pgxpool.Pool, error) {
	pool, err := Open(ctx, dsn, p)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database ping: %w", err)
	}
	return pool, nil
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
