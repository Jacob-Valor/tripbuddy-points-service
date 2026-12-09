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
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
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

// Account reads the account and its slices in one read-only snapshot, so a draw committing between
// the two reads cannot show slices that do not add up to the balance.
func (r *Repo) Account(ctx context.Context, id string) (issue.AccountDetail, bool, error) {
	var (
		out issue.AccountDetail
		ok  bool
	)
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, r.pool, opts, func(t pgx.Tx) error {
		q := r.q.WithTx(t)
		row, err := q.GetAccount(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		slices, err := q.AccountSlices(ctx, id)
		if err != nil {
			return err
		}
		ok = true
		out = issue.AccountDetail{Account: issue.Account{ID: row.ID, Kind: row.Kind, Balance: row.Balance}, Slices: make([]int64, ledger.Slices)}
		for _, s := range slices {
			out.Slices[s.Slice] = s.Balance
		}
		return nil
	})
	if err != nil {
		return issue.AccountDetail{}, false, pgutil.Busy(ctx, err)
	}
	return out, ok, nil
}

// Campaign reads the campaign, its decisions per outcome, its refund requests and its sponsor
// balance in one read-only snapshot, so the numbers on the page agree with each other.
func (r *Repo) Campaign(ctx context.Context, id string) (issue.CampaignDetail, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return issue.CampaignDetail{}, false, nil
	}
	var (
		out issue.CampaignDetail
		ok  bool
	)
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, r.pool, opts, func(t pgx.Tx) error {
		q := r.q.WithTx(t)
		row, err := q.CampaignByID(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		ok = true
		out.Campaign = toCampaign(issuedb.Campaign{ID: row.ID, SponsorAccount: row.SponsorAccount, Activity: row.Activity,
			QuotaPerUserDay: row.QuotaPerUserDay, PointsPerAction: row.PointsPerAction, StartsAt: row.StartsAt, EndsAt: row.EndsAt,
			Status: row.Status, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, EndedBy: row.EndedBy, EndedAt: row.EndedAt,
			EndReason: row.EndReason})
		for _, rid := range row.RefundIds {
			out.RefundIDs = append(out.RefundIDs, rid.String())
		}
		rows, err := q.CampaignSummary(ctx, uid)
		if err != nil {
			return err
		}
		out.Summary.Refused = map[string]int{}
		for _, s := range rows {
			if s.Outcome == "awarded" {
				out.Summary.PaidPoints, out.Summary.PaidUsers = int(s.Points), int(s.Users)
				continue
			}
			out.Summary.Refused[s.Outcome] = int(s.Actions)
		}
		refunds, err := q.CampaignRefunds(ctx, uid)
		if err != nil {
			return err
		}
		out.Refunds = toRequests(refunds)
		acc, err := q.GetAccount(ctx, out.SponsorAccount)
		out.SponsorBalance = acc.Balance
		return err
	})
	if err != nil {
		return issue.CampaignDetail{}, false, pgutil.Busy(ctx, err)
	}
	return out, ok, nil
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

// Credit spreads amount over the account's 16 slices (ledger.Spread).
func (t tx) Credit(ctx context.Context, account string, amount int) error {
	return t.q.CreditSlices(ctx, issuedb.CreditSlicesParams{AccountID: account, Amounts: amounts(ledger.Spread(amount))})
}

// Debit locks the account's slices and takes amount from the fullest first (ledger.TakeSlices);
// false, nothing changed, when they hold less.
func (t tx) Debit(ctx context.Context, account string, amount int) (bool, error) {
	rows, err := t.q.LockSlices(ctx, account)
	if err != nil {
		return false, err
	}
	var balances [ledger.Slices]int
	for _, r := range rows {
		balances[r.Slice] = int(r.Balance)
	}
	take, err := ledger.TakeSlices(balances, amount)
	if errors.Is(err, ledger.ErrSlicesShort) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, t.q.DebitSlices(ctx, issuedb.DebitSlicesParams{AccountID: account, Amounts: amounts(take)})
}

func amounts(s [ledger.Slices]int) []int64 {
	out := make([]int64, len(s))
	for i, v := range s {
		out[i] = int64(v)
	}
	return out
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

func (r *Repo) Campaigns(ctx context.Context, status string, limit int) ([]issue.Campaign, error) {
	rows, err := r.q.ListCampaigns(ctx, issuedb.ListCampaignsParams{Status: text(status), RowLimit: int32(limit)}) //nolint:gosec // issue.MaxListLimit
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]issue.Campaign, 0, len(rows))
	for _, row := range rows {
		c := toCampaign(issuedb.Campaign{ID: row.ID, SponsorAccount: row.SponsorAccount, Activity: row.Activity,
			QuotaPerUserDay: row.QuotaPerUserDay, PointsPerAction: row.PointsPerAction, StartsAt: row.StartsAt, EndsAt: row.EndsAt, Status: row.Status,
			CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, EndedBy: row.EndedBy, EndedAt: row.EndedAt, EndReason: row.EndReason})
		for _, id := range row.RefundIds {
			c.RefundIDs = append(c.RefundIDs, id.String())
		}
		out = append(out, c)
	}
	return out, nil
}

var errNoSponsorAccount = apperr.Validation("sponsor_account does not exist: record the sponsor's first purchase (issue) before its campaign")

func (t tx) InsertCampaign(ctx context.Context, c issue.Campaign) (issue.Campaign, error) {
	row, err := t.q.InsertCampaign(ctx, issuedb.InsertCampaignParams{
		SponsorAccount: c.SponsorAccount, Activity: c.Activity, QuotaPerUserDay: int32(c.QuotaPerUserDay), //nolint:gosec // issue caps it at MaxQuotaPerUserDay
		PointsPerAction: pgtype.Int4{Int32: int32(c.PointsPerAction), Valid: c.PointsPerAction > 0}, //nolint:gosec // at most the quota
		StartsAt:        ts(c.StartsAt), EndsAt: ts(c.EndsAt), CreatedBy: c.CreatedBy, CreatedAt: ts(c.CreatedAt),
	})
	var pe *pgconn.PgError
	switch {
	case errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "campaigns_one_active":
		return issue.Campaign{}, issue.ErrCampaignRunning
	case errors.As(err, &pe) && pe.Code == "23503":
		return issue.Campaign{}, errNoSponsorAccount
	case err != nil:
		return issue.Campaign{}, err
	}
	return toCampaign(row), nil
}

func (t tx) LockCampaign(ctx context.Context, id string) (issue.Campaign, bool, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return issue.Campaign{}, false, nil
	}
	row, err := t.q.LockCampaign(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return issue.Campaign{}, false, nil
	}
	if err != nil {
		return issue.Campaign{}, false, err
	}
	return toCampaign(row), true, nil
}

func (t tx) AddCampaignRefund(ctx context.Context, campaignID, issueID string) error {
	var c, i pgtype.UUID
	if err := c.Scan(campaignID); err != nil {
		return err
	}
	if err := i.Scan(issueID); err != nil {
		return err
	}
	return t.q.InsertCampaignRefund(ctx, issuedb.InsertCampaignRefundParams{IssueID: i, CampaignID: c})
}

func (t tx) PendingRefund(ctx context.Context, account string) (bool, error) {
	return t.q.HasPendingRefund(ctx, account)
}

func (t tx) EndCampaign(ctx context.Context, c issue.Campaign) (issue.Campaign, error) {
	var id pgtype.UUID
	if err := id.Scan(c.ID); err != nil {
		return issue.Campaign{}, err
	}
	p := issuedb.EndCampaignParams{ID: id, EndedBy: text(c.EndedBy), EndReason: text(c.EndReason)}
	if c.EndedAt != nil {
		p.EndedAt = ts(*c.EndedAt)
	}
	row, err := t.q.EndCampaign(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return issue.Campaign{}, errors.New("campaign was not active")
	}
	if err != nil {
		return issue.Campaign{}, err
	}
	return toCampaign(row), nil
}

func (t tx) Balance(ctx context.Context, account string) (int, error) {
	rows, err := t.q.LockSlices(ctx, account)
	n := 0
	for _, r := range rows {
		n += int(r.Balance)
	}
	return n, err
}

func toCampaign(r issuedb.Campaign) issue.Campaign {
	out := issue.Campaign{
		ID: r.ID.String(), SponsorAccount: r.SponsorAccount, Activity: r.Activity, QuotaPerUserDay: int(r.QuotaPerUserDay),
		PointsPerAction: int(r.PointsPerAction.Int32),
		StartsAt:        r.StartsAt.Time.UTC(), EndsAt: r.EndsAt.Time.UTC(), Status: r.Status, CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt.Time.UTC(), EndedBy: r.EndedBy.String, EndReason: r.EndReason.String,
	}
	if r.EndedAt.Valid {
		t := r.EndedAt.Time.UTC()
		out.EndedAt = &t
	}
	return out
}
