// Package pgrepo implements issue.Repo with pgx and sqlc (issuedb, from db/queries/issue.sql).
package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/paperplanehq/tripbuddy-points-service/internal/audit/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue/pgrepo/issuedb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// Repo reads requests and accounts from the pool and runs the one write transaction: request row,
// audit row and account balances share it.
type Repo struct {
	pool *pgxpool.Pool
	q    *issuedb.Queries
}

var _ issue.Repo = (*Repo)(nil)

func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool, q: issuedb.New(pool)} }

func (r *Repo) Get(ctx context.Context, id string) (issue.Request, bool, error) {
	req, ok, err := get(ctx, id, r.q.GetIssue)
	return req, ok, pgutil.Busy(ctx, err)
}

func (r *Repo) List(ctx context.Context, f issue.Filter) ([]issue.Request, error) {
	rows, err := r.q.ListIssues(ctx, issuedb.ListIssuesParams{
		Status: text(f.Status), AccountID: text(f.AccountID), RowLimit: int32(f.Limit), //nolint:gosec // issue.Service caps it at 200
	})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	return toRequests(rows), nil
}

func (r *Repo) Accounts(ctx context.Context) ([]issue.Account, error) {
	rows, err := r.q.ListAccounts(ctx)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]issue.Account, 0, len(rows))
	for _, row := range rows {
		out = append(out, issue.Account{ID: row.ID, Kind: row.Kind, Balance: row.Balance})
	}
	return out, nil
}

func (r *Repo) InTx(ctx context.Context, fn func(issue.Tx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(tx{q: issuedb.New(t), Writer: auditpg.NewWriter(t)})
	}))
}

type tx struct {
	q *issuedb.Queries
	auditpg.Writer
}

func (t tx) EnsureSponsorAccount(ctx context.Context, id string) error {
	return t.q.EnsureSponsorAccount(ctx, id)
}

func (t tx) Insert(ctx context.Context, r issue.Request) (issue.Request, error) {
	row, err := t.q.InsertIssue(ctx, issuedb.InsertIssueParams{
		Kind: r.Kind, AccountID: r.AccountID, FromAccount: text(r.FromAccount), Amount: int32(r.Amount), //nolint:gosec // issue.Prepare caps |amount| at MaxAmount
		LakPaid: r.LAKPaid, Reason: r.Reason, RequestedBy: r.RequestedBy, CreatedAt: ts(r.CreatedAt),
	})
	if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23503" { // foreign_key_violation: no such account
		return issue.Request{}, issue.ErrUnknownAccount
	}
	return toRequest(row), err
}

func (t tx) Lock(ctx context.Context, id string) (issue.Request, bool, error) {
	return get(ctx, id, t.q.LockIssue)
}

// Decide stores the decision and returns the row as stored.
func (t tx) Decide(ctx context.Context, r issue.Request) (issue.Request, error) {
	var id pgtype.UUID
	if err := id.Scan(r.ID); err != nil {
		return issue.Request{}, err
	}
	p := issuedb.DecideIssueParams{ID: id, Status: r.Status, DecidedBy: text(r.DecidedBy), DecisionReason: text(r.DecisionReason)}
	if r.DecidedAt != nil {
		p.DecidedAt = ts(*r.DecidedAt)
	}
	row, err := t.q.DecideIssue(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return issue.Request{}, errors.New("issue request was not pending")
	}
	if err != nil {
		return issue.Request{}, err
	}
	return toRequest(row), nil
}

func (t tx) Expire(ctx context.Context, now time.Time, ttl time.Duration, reason string) ([]issue.Request, error) {
	rows, err := t.q.ExpireIssues(ctx, issuedb.ExpireIssuesParams{
		Ttl: pgtype.Interval{Microseconds: ttl.Microseconds(), Valid: true}, Reason: reason, Cutoff: ts(now.Add(-ttl)),
	})
	if err != nil {
		return nil, err
	}
	return toRequests(rows), nil
}

func (t tx) Credit(ctx context.Context, account string, amount int) error {
	return t.q.CreditAccount(ctx, issuedb.CreditAccountParams{AccountID: account, Amount: int64(amount)})
}

func (t tx) Debit(ctx context.Context, account string, amount int) (bool, error) {
	n, err := t.q.DebitAccount(ctx, issuedb.DebitAccountParams{AccountID: account, Amount: int64(amount)})
	return n == 1, err
}

// get reads one request; an id that is not a UUID is simply not found.
func get(ctx context.Context, id string, q func(context.Context, pgtype.UUID) (issuedb.IssueLog, error)) (issue.Request, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return issue.Request{}, false, nil
	}
	row, err := q(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return issue.Request{}, false, nil
	}
	if err != nil {
		return issue.Request{}, false, err
	}
	return toRequest(row), true, nil
}

func toRequests(rows []issuedb.IssueLog) []issue.Request {
	out := make([]issue.Request, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRequest(row))
	}
	return out
}

func toRequest(r issuedb.IssueLog) issue.Request {
	out := issue.Request{
		ID: r.ID.String(), Kind: r.Kind, AccountID: r.AccountID, FromAccount: r.FromAccount.String, Amount: int(r.Amount),
		LAKPaid: r.LakPaid, Reason: r.Reason, RequestedBy: r.RequestedBy, CreatedAt: r.CreatedAt.Time.UTC(), Status: r.Status,
		DecidedBy: r.DecidedBy.String, DecisionReason: r.DecisionReason.String,
	}
	if r.DecidedAt.Valid {
		t := r.DecidedAt.Time.UTC()
		out.DecidedAt = &t
	}
	return out
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

// ts is how every instant reaches Postgres, which keeps microseconds.
func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.Truncate(time.Microsecond), Valid: true}
}
