// Package pgrepo implements ledger.Repo with pgx and sqlc (ledgerdb, from db/queries/ledger.sql).
package pgrepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

type Repo struct {
	pool     *pgxpool.Pool
	q        *ledgerdb.Queries
	creators CreatorsIn
	cash     CreatorCashIn
	bans     BanHoldsIn
	locks    CreatorLockIn
}

// CreatorsIn binds the creator module's event port to the event transaction (cmd/api wires
// internal/creator/pgrepo; intent 0041).
type CreatorsIn func(pgx.Tx) ledger.CreatorEvents

// WithCreators returns r handling creator events through f.
func (r *Repo) WithCreators(f CreatorsIn) *Repo {
	c := *r
	c.creators = f
	return &c
}

// CreatorCashIn binds the creator cash module's event port to the event transaction (cmd/api
// wires internal/creatorcash/pgrepo; intent 0042).
type CreatorCashIn func(pgx.Tx) ledger.CreatorCashEvents

// WithCreatorCash returns r handling creator.views_qualified through f.
func (r *Repo) WithCreatorCash(f CreatorCashIn) *Repo {
	c := *r
	c.cash = f
	return &c
}

// BanHoldsIn binds the creator payout module's ban port to the event transaction (cmd/api wires
// internal/payout/pgrepo; intent 0043).
type BanHoldsIn func(pgx.Tx) ledger.BanHolds

// WithBanHolds returns r keeping ban holds through f on user.banned and user.unbanned.
func (r *Repo) WithBanHolds(f BanHoldsIn) *Repo {
	c := *r
	c.bans = f
	return &c
}

var _ ledger.Repo = (*Repo)(nil)

func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool, q: ledgerdb.New(pool)} }

var _ ledger.PayloadPruner = (*Repo)(nil)

// PruneInboundPayloads runs one batch as its own statement (autocommit), so locks last one batch.
func (r *Repo) PruneInboundPayloads(ctx context.Context, before time.Time, limit int) (int64, error) {
	n, err := int4(limit)
	if err != nil {
		return 0, err
	}
	return r.q.PruneInboundPayloads(ctx, ledgerdb.PruneInboundPayloadsParams{Before: ts(before), RowLimit: n})
}

func (r *Repo) InTx(ctx context.Context, fn func(ledger.Tx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(txRepo{q: ledgerdb.New(t), tx: t, creators: r.creators, cash: r.cash, bans: r.bans})
	}))
}

// WithTx is the ledger's write operations inside a transaction the caller owns, so another
// adapter (adjustments) can post an entry in the same transaction as its own rows.
func WithTx(t pgx.Tx) ledger.Tx { return txRepo{q: ledgerdb.New(t), tx: t} }

func (r *Repo) InSnapshot(ctx context.Context, fn func(ledger.Reader) error) error {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgutil.Busy(ctx, pgx.BeginTxFunc(ctx, r.pool, opts, func(t pgx.Tx) error {
		return fn(reader{q: r.q.WithTx(t)})
	}))
}

type reader struct{ q *ledgerdb.Queries }

// Wallet is one statement on the pool (no transaction): its snapshot covers balance and locked.
func (r *Repo) Wallet(ctx context.Context, userID string, now time.Time) (ledger.Wallet, int, bool, error) {
	row, err := r.q.WalletWithLocked(ctx, ledgerdb.WalletWithLockedParams{UserID: userID, Now: ts(now)})
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Wallet{}, 0, false, nil
	}
	if err != nil {
		return ledger.Wallet{}, 0, false, pgutil.Busy(ctx, err)
	}
	w := ledger.Wallet{UserID: userID, Balance: int(row.Balance), LastActivityAt: optTime(row.LastActivityAt)}
	return w, int(row.Locked), true, nil
}

func (r reader) WalletMismatches(ctx context.Context) ([]ledger.WalletMismatch, error) {
	rows, err := r.q.WalletMismatches(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.WalletMismatch, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.WalletMismatch{
			UserID:               row.UserID,
			WalletBalance:        int(row.WalletBalance),
			LedgerBalance:        int(row.LedgerBalance),
			WalletLastActivityAt: optTime(row.WalletLastActivityAt),
			LedgerLastActivityAt: optTime(row.LedgerLastActivityAt),
		})
	}
	return out, nil
}

type txRepo struct {
	q        *ledgerdb.Queries
	tx       pgx.Tx
	creators CreatorsIn
	cash     CreatorCashIn
	bans     BanHoldsIn
	locks    CreatorLockIn
}

// errNoCreators: a creator event reached a repo that cmd/* did not wire for it.
var errNoCreators = errors.New("ledger pgrepo: creator events are not wired (Repo.WithCreators, Repo.WithCreatorCash)")

func (t txRepo) Creators() ledger.CreatorEvents {
	if t.creators == nil {
		return noCreators{}
	}
	return t.creators(t.tx)
}

func (t txRepo) CreatorCash() ledger.CreatorCashEvents {
	if t.cash == nil {
		return noCreators{}
	}
	return t.cash(t.tx)
}

func (t txRepo) BanHolds() ledger.BanHolds {
	if t.bans == nil {
		return noBanHolds{}
	}
	return t.bans(t.tx)
}

// errNoBanHolds: a user.banned or user.unbanned reached a repo that cmd/* did not wire for it, so
// the event fails instead of leaving a banned creator's cash unheld.
var errNoBanHolds = errors.New("ledger pgrepo: ban holds are not wired (Repo.WithBanHolds)")

type noBanHolds struct{}

func (noBanHolds) Banned(context.Context, string, string, string, *time.Time, time.Time, time.Time) error {
	return errNoBanHolds
}

func (noBanHolds) Unbanned(context.Context, string, string, time.Time) error { return errNoBanHolds }

type noCreators struct{}

func (noCreators) ApplyEligibility(context.Context, string, time.Time, time.Time, []byte) (bool, error) {
	return false, errNoCreators
}

func (noCreators) ApplyViews(context.Context, string, time.Time, bool, []byte) (string, int64, error) {
	return "", 0, errNoCreators
}

func (t txRepo) InsertInboundEvent(ctx context.Context, e ledger.InboundEvent) (bool, error) {
	n, err := t.q.InsertInboundEvent(ctx, ledgerdb.InsertInboundEventParams{
		EventID: e.EventID, Type: e.Type, Payload: e.Payload, PayloadSha256: e.PayloadSHA256,
	})
	return n == 1, err
}

func (t txRepo) StoredInboundEvent(ctx context.Context, eventID string) (ledger.StoredEvent, error) {
	row, err := t.q.GetInboundEvent(ctx, eventID)
	if err != nil {
		return ledger.StoredEvent{}, err
	}
	if row.Result == nil {
		return ledger.StoredEvent{}, fmt.Errorf("inbound event %s has no stored result", eventID)
	}
	return ledger.StoredEvent{Result: row.Result, PayloadSHA256: row.PayloadSha256}, nil
}

func (t txRepo) CompleteInboundEvent(ctx context.Context, c ledger.InboundCompletion) error {
	return t.q.CompleteInboundEvent(ctx, ledgerdb.CompleteInboundEventParams{EventID: c.EventID, Result: c.Result})
}

func (t txRepo) LockWallet(ctx context.Context, userID string) (ledger.Wallet, error) {
	if err := t.q.EnsureWallet(ctx, userID); err != nil {
		return ledger.Wallet{}, err
	}
	w, err := t.q.LockWallet(ctx, userID)
	return toWallet(w), err
}

func (t txRepo) UserBanned(ctx context.Context, userID string) (bool, error) {
	return t.q.UserBanned(ctx, userID)
}

func (t txRepo) ApplyUserStatus(ctx context.Context, s ledger.UserStatus) (bool, error) {
	n, err := t.q.UpsertUserStatus(ctx, ledgerdb.UpsertUserStatusParams{
		UserID: s.UserID, Banned: s.Banned, Version: s.Version, EventID: s.EventID,
	})
	return n == 1, err
}

func (t txRepo) UserCanEarn(ctx context.Context, userID string) (bool, error) {
	return t.q.UserCanEarn(ctx, userID)
}

func (t txRepo) ApplyEarnEligibility(ctx context.Context, e ledger.EarnEligibility) (bool, error) {
	n, err := t.q.UpsertEarnEligibility(ctx, ledgerdb.UpsertEarnEligibilityParams{
		UserID: e.UserID, CanEarn: e.CanEarn, Reason: e.Reason, Version: e.Version, EventID: e.EventID,
	})
	return n == 1, err
}

func (t txRepo) PostDecidedBefore(ctx context.Context, userID, postID string) (bool, error) {
	return t.q.PostDecidedBefore(ctx, ledgerdb.PostDecidedBeforeParams{UserID: userID, PostID: postID})
}

func (t txRepo) CountQualifiedPostsOnDay(ctx context.Context, userID string, day time.Time) (int, error) {
	n, err := t.q.CountQualifiedPostsOnDay(ctx, ledgerdb.CountQualifiedPostsOnDayParams{UserID: userID, ActionDay: date(day)})
	return int(n), err
}

func (t txRepo) RecordPostDecision(ctx context.Context, d ledger.PostDecision) error {
	return t.q.InsertPostDecision(ctx, ledgerdb.InsertPostDecisionParams{
		UserID: d.UserID, PostID: d.PostID, ActionDay: date(d.ActionDay),
		Qualified: d.Qualified, Outcome: d.Outcome, EventID: d.EventID,
	})
}

func (t txRepo) SumCountingEarnOnDay(ctx context.Context, userID string, day time.Time, categories []string) (int, error) {
	n, err := t.q.SumCountingEarnOnDay(ctx, ledgerdb.SumCountingEarnOnDayParams{
		UserID: userID, ActionDay: date(day), Categories: categories,
	})
	return int(n), err
}

func (t txRepo) InsertEntry(ctx context.Context, e ledger.NewEntry) (ledger.Entry, bool, error) {
	amount, err := int4(e.Amount)
	if err != nil {
		return ledger.Entry{}, false, err
	}
	p := ledgerdb.InsertEntryParams{
		UserID: e.UserID, Type: e.Type, Category: pgtype.Text{String: e.Category, Valid: e.Category != ""},
		Amount: amount, RuleKey: e.RuleKey, ActionDay: date(e.ActionDay), FundedBy: e.FundedBy,
		Reason: e.Reason, SourceType: e.SourceType, SourceID: e.SourceID, CreatedAt: ts(e.CreatedAt),
		ApprovalID:      pgtype.Text{String: e.ApprovalID, Valid: e.ApprovalID != ""},
		PhoneID:         pgtype.Text{String: e.PhoneID, Valid: e.PhoneID != ""},
		DeviceID:        pgtype.Text{String: e.DeviceID, Valid: e.DeviceID != ""},
		ReversesEntryID: pgtype.Int8{Int64: e.ReversesEntryID, Valid: e.ReversesEntryID != 0},
	}
	if e.SpendableAfter != nil {
		p.SpendableAfter = ts(*e.SpendableAfter)
	}
	id, err := t.q.InsertEntry(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) { // ON CONFLICT (rule_key) DO NOTHING: already applied
		return ledger.Entry{}, false, nil
	}
	if err != nil {
		return ledger.Entry{}, false, err
	}
	return ledger.Entry{ID: id}, true, nil
}

func (t txRepo) ApplyToWallet(ctx context.Context, userID string, amount int, activityAt *time.Time) error {
	a, err := int4(amount)
	if err != nil {
		return err
	}
	p := ledgerdb.ApplyToWalletParams{UserID: userID, Amount: a}
	if activityAt != nil {
		p.ActivityAt = ts(*activityAt)
	}
	return t.q.ApplyToWallet(ctx, p)
}

func toWallet(w ledgerdb.Wallet) ledger.Wallet {
	return ledger.Wallet{UserID: w.UserID, Balance: int(w.Balance), LastActivityAt: optTime(w.LastActivityAt)}
}

// ts is how every instant reaches Postgres, which keeps microseconds.
func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.Truncate(time.Microsecond), Valid: true}
}

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

func optTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	u := t.Time.UTC()
	return &u
}

// int4 refuses values the integer column cannot hold instead of wrapping them.
func int4(v int) (int32, error) {
	if v < -1<<31 || v > 1<<31-1 {
		return 0, fmt.Errorf("amount %d out of int4 range", v)
	}
	return int32(v), nil
}

func (r reader) EntriesAfter(ctx context.Context, after int64, limit int) ([]ledger.FeedEntry, error) {
	n, err := int4(limit)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.EntriesAfter(ctx, ledgerdb.EntriesAfterParams{After: after, RowLimit: n})
	if err != nil {
		return nil, err
	}
	out := make([]ledger.FeedEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.FeedEntry{
			ID: row.ID, UserID: row.UserID, Type: row.Type, Amount: int(row.Amount), RuleKey: row.RuleKey,
			SourceType: row.SourceType, SourceID: row.SourceID, CreatedAt: row.CreatedAt.Time,
		})
	}
	return out, nil
}

func (r reader) UserEntries(ctx context.Context, userID string, before int64, limit int) ([]ledger.FeedEntry, error) {
	n, err := int4(limit)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.UserEntries(ctx, ledgerdb.UserEntriesParams{UserID: userID, Before: before, RowLimit: n})
	if err != nil {
		return nil, err
	}
	out := make([]ledger.FeedEntry, 0, len(rows))
	for _, row := range rows {
		e := ledger.FeedEntry{
			ID: row.ID, UserID: row.UserID, Type: row.Type, Category: row.Category, Amount: int(row.Amount),
			RuleKey: row.RuleKey, Reason: row.Reason, SourceType: row.SourceType, SourceID: row.SourceID,
			CreatedAt: row.CreatedAt.Time.UTC(),
		}
		if row.SpendableAfter.Valid {
			at := row.SpendableAfter.Time.UTC()
			e.SpendableAfter = &at
		}
		out = append(out, e)
	}
	return out, nil
}

func (t txRepo) LockFunderAccounts(ctx context.Context, userID string) ([]ledger.FunderBalance, error) {
	rows, err := t.q.LockFunderAccounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.FunderBalance, 0, len(rows))
	for _, r := range rows {
		out = append(out, ledger.FunderBalance{Funder: r.Funder, LaoDay: r.LaoDay.Time, Balance: int(r.Balance), SpendableAfter: optTime(r.SpendableAfter)})
	}
	return out, nil
}

func (t txRepo) CreditFunder(ctx context.Context, userID string, b ledger.FunderBalance) error {
	amount, err := int4(b.Balance)
	if err != nil {
		return err
	}
	p := ledgerdb.CreditFunderAccountParams{UserID: userID, Funder: b.Funder, LaoDay: date(b.LaoDay), Amount: amount}
	if b.SpendableAfter != nil {
		p.SpendableAfter = ts(*b.SpendableAfter)
	}
	return t.q.CreditFunderAccount(ctx, p)
}

func (t txRepo) DebitFunder(ctx context.Context, userID string, d ledger.Draw) error {
	amount, err := int4(d.Amount)
	if err != nil {
		return err
	}
	n, err := t.q.DebitFunderAccount(ctx, ledgerdb.DebitFunderAccountParams{UserID: userID, Funder: d.Funder, LaoDay: date(d.LaoDay), Amount: amount})
	if err == nil && n != 1 {
		err = fmt.Errorf("funder account %s/%s/%s not found", userID, d.Funder, d.LaoDay.Format(time.DateOnly))
	}
	return err
}

func (t txRepo) InsertShadowGap(ctx context.Context, g ledger.ShadowGap) error {
	missing, err := int4(g.Missing)
	if err != nil {
		return err
	}
	return t.q.InsertFunderShadowGap(ctx, ledgerdb.InsertFunderShadowGapParams{EntryID: g.EntryID, UserID: g.UserID, Reason: g.Reason, Missing: missing})
}

func (t txRepo) InsertEntryMoves(ctx context.Context, entryID int64, at time.Time, moves []ledger.EntryMove) error {
	for i, m := range moves {
		amount, err := int4(m.Amount)
		if err != nil {
			return err
		}
		p := ledgerdb.InsertEntryMoveParams{EntryID: entryID, Seq: int16(i + 1), FromAccount: m.From.String(), ToAccount: m.To.String(),
			Funder: m.Funder, Amount: amount, CreatedAt: ts(at)}
		if v := m.RuleVersion; v != 0 {
			if !v.Valid() {
				return fmt.Errorf("%w: %d", ledger.ErrRuleVersion, v)
			}
			p.RuleVersion = pgtype.Int2{Int16: int16(v), Valid: true} //nolint:gosec // Valid: 1 or 2
		}
		if err := t.q.InsertEntryMove(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func (r reader) FunderMismatches(ctx context.Context) ([]ledger.FunderMismatch, error) {
	rows, err := r.q.FunderMismatches(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.FunderMismatch, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.FunderMismatch{
			UserID: row.UserID, WalletBalance: int(row.WalletBalance), FunderBalance: int(row.FunderBalance), NegativeAccounts: int(row.NegativeAccounts),
		})
	}
	return out, nil
}

func (r reader) MoveMismatches(ctx context.Context) ([]ledger.MoveMismatch, error) {
	rows, err := r.q.MoveMismatches(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.MoveMismatch, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.MoveMismatch{UserID: row.UserID, Funder: row.Funder, AccountBalance: int(row.AccountBalance), MovesNet: int(row.MovesNet)})
	}
	return out, nil
}

func (r reader) ShadowGaps(ctx context.Context, since time.Time) ([]ledger.ShadowGap, error) {
	rows, err := r.q.FunderShadowGaps(ctx, ts(since))
	if err != nil {
		return nil, err
	}
	out := make([]ledger.ShadowGap, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.ShadowGap{EntryID: row.EntryID, UserID: row.UserID, Reason: row.Reason, Missing: int(row.Missing)})
	}
	return out, nil
}

func (t txRepo) ShadowOn(ctx context.Context) (bool, error) {
	return t.q.ShadowSwitchOn(ctx, ledger.ShadowSwitchKey)
}

func (r reader) ShadowOn(ctx context.Context) (bool, error) {
	return r.q.ShadowSwitchOn(ctx, ledger.ShadowSwitchKey)
}

func (t txRepo) PriorPosting(ctx context.Context, userID, ruleKey string) (ledger.Posted, bool, error) {
	var p ledger.Posted
	found := false
	e, err := t.q.EntryByRuleKey(ctx, ruleKey)
	switch {
	case err == nil:
		p.Entry, p.Amount, found = ledger.Entry{ID: e.ID}, int(e.Amount), true
	case !errors.Is(err, pgx.ErrNoRows):
		return ledger.Posted{}, false, err
	}
	w, err := t.q.WriteOffBySource(ctx, ledgerdb.WriteOffBySourceParams{UserID: userID, Source: ruleKey})
	if err != nil {
		return ledger.Posted{}, false, err
	}
	p.WrittenOff = int(w.Amount)
	return p, found || w.N > 0, nil
}

func (t txRepo) InsertWriteOff(ctx context.Context, w ledger.WriteOff) error {
	amount, err := int4(w.Amount)
	if err != nil {
		return err
	}
	return t.q.InsertWriteOff(ctx, ledgerdb.InsertWriteOffParams{UserID: w.UserID, Source: w.Source, Amount: amount, Reason: w.Reason})
}

func (t txRepo) BudgetSlices(ctx context.Context, account string) ([ledger.Slices]int, error) {
	var out [ledger.Slices]int
	rows, err := t.q.BudgetSlices(ctx, account)
	for _, r := range rows {
		out[r.Slice] = int(r.Balance)
	}
	return out, err
}

// DrawSlice runs its conditional UPDATE in a savepoint. Under READ COMMITTED a re-check that fails
// after waiting keeps the row locked; rolling back to the savepoint drops that lock, so a draw that
// took nothing holds no slice while the earn tries another or locks them all in order.
func (t txRepo) DrawSlice(ctx context.Context, account string, slice, amount int) (bool, error) {
	sp, err := t.tx.Begin(ctx)
	if err != nil {
		return false, err
	}
	n, err := t.q.WithTx(sp).DrawBudgetSlice(ctx, ledgerdb.DrawBudgetSliceParams{AccountID: account, Slice: int16(slice), Amount: int64(amount)}) //nolint:gosec // slice is 0-15 (PickSlice)
	if err != nil || n == 0 {
		return false, errors.Join(err, sp.Rollback(ctx))
	}
	return true, sp.Commit(ctx)
}

func (t txRepo) InsertBudgetDraw(ctx context.Context, d ledger.BudgetDraw) error {
	amount, err := int4(d.Amount)
	if err != nil {
		return err
	}
	p := ledgerdb.InsertBudgetDrawParams{EntryID: d.EntryID, AccountID: d.Account, Amount: amount}
	if d.Slice != nil {
		p.Slice = pgtype.Int2{Int16: int16(*d.Slice), Valid: true} //nolint:gosec // slice is 0-15 (PickSlice)
	}
	return t.q.InsertBudgetDraw(ctx, p)
}

func (r reader) AccountMismatches(ctx context.Context) ([]ledger.AccountMismatch, error) {
	rows, err := r.q.AccountMismatches(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.AccountMismatch, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.AccountMismatch{Account: row.AccountID, Expected: row.Expected, Held: row.Held})
	}
	return out, nil
}

func (r reader) BudgetGaps(ctx context.Context, since time.Time) ([]ledger.BudgetDraw, error) {
	rows, err := r.q.BudgetGaps(ctx, ts(since))
	if err != nil {
		return nil, err
	}
	out := make([]ledger.BudgetDraw, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.BudgetDraw{EntryID: row.EntryID, Account: row.AccountID, Amount: int(row.Amount)})
	}
	return out, nil
}

func (t txRepo) CreditEndSlice(ctx context.Context, account string, slice, amount int) error {
	return t.q.CreditEndSlice(ctx, ledgerdb.CreditEndSliceParams{AccountID: account, Slice: int16(slice), Amount: int64(amount)}) //nolint:gosec // slice is 0-15 (HomeSlice)
}

func (t txRepo) LockEndSlices(ctx context.Context, account string) ([ledger.Slices]int, error) {
	var out [ledger.Slices]int
	rows, err := t.q.LockEndSlices(ctx, account)
	for _, r := range rows {
		out[r.Slice] = int(r.Balance)
	}
	return out, err
}

func (t txRepo) DebitEndSlice(ctx context.Context, account string, slice, amount int) error {
	return t.q.DebitEndSlice(ctx, ledgerdb.DebitEndSliceParams{AccountID: account, Slice: int16(slice), Amount: int64(amount)}) //nolint:gosec // slice is 0-15 (TakeEnd)
}

func (t txRepo) InsertEndSliceGap(ctx context.Context, g ledger.EndSliceGap) error {
	missing, err := int4(g.Missing)
	if err != nil {
		return err
	}
	return t.q.InsertEndSliceGap(ctx, ledgerdb.InsertEndSliceGapParams{EntryID: g.EntryID, AccountID: g.Account, Missing: missing})
}

func (r reader) EndAccountMismatches(ctx context.Context) ([]ledger.EndMismatch, error) {
	rows, err := r.q.EndAccountMismatches(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.EndMismatch, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.EndMismatch{Account: row.AccountID, Slices: row.Slices, MovesNet: row.MovesNet, Gaps: row.Gaps})
	}
	return out, nil
}

func (r reader) EndSliceGaps(ctx context.Context, since time.Time) ([]ledger.EndSliceGap, error) {
	rows, err := r.q.EndSliceGaps(ctx, ts(since))
	if err != nil {
		return nil, err
	}
	out := make([]ledger.EndSliceGap, 0, len(rows))
	for _, row := range rows {
		out = append(out, ledger.EndSliceGap{EntryID: row.EntryID, Account: row.AccountID, Missing: int(row.Missing)})
	}
	return out, nil
}

func (t txRepo) EarnToTakeBack(ctx context.Context, earnKey, takeBackKey string) (ledger.Earned, bool, error) {
	e, err := t.q.EarnToTakeBack(ctx, ledgerdb.EarnToTakeBackParams{EarnKey: earnKey, TakeBackKey: takeBackKey})
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Earned{}, false, nil
	}
	if err != nil {
		return ledger.Earned{}, false, err
	}
	return ledger.Earned{ID: e.ID, Amount: int(e.Amount), ActionDay: e.ActionDay.Time, FundedBy: e.FundedBy,
		SpendableAfter: optTime(e.SpendableAfter), TakenBack: e.TakenBack}, true, nil
}
