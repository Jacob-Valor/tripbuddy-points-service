package ledger

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Month close (intent 0031, design §6 "Month close"): the closing balance of every account at the
// end of a Lao month, stored once in period_closes with a sha256 chained over every row before it.
// Every line is recomputed from point_entries written before the month end, so a stored close can
// be verified at any time; ops/close.md documents the hash so an auditor can recompute it.

// Close accounts (the period_closes.account CHECK).
const (
	CloseWalletsTotal  = "wallets:total" // every wallet at the month end: the ledger's sum
	CloseEntriesPrefix = "entries:"      // + entry type: A's total of that type since the start
	CloseUsersPrefix   = "users:"        // + funder: every user's funder accounts of that funder
)

// CloseGrace is how long after the month end a close waits: an entry's created_at is taken before
// its transaction commits, so one still committing could otherwise land inside a closed month.
const CloseGrace = 15 * time.Minute

// GenesisHash chains the first row ever closed.
var GenesisHash = strings.Repeat("0", 64)

// closeUserPage is how many users the close replays per read.
const closeUserPage = 500

var (
	ErrMonthOpen     = errors.New("the month has not ended in Lao time (plus the close grace)")
	ErrCloseOrder    = errors.New("months close in order with no gap")
	ErrNotClosed     = errors.New("the month is not closed")
	ErrCloseMismatch = errors.New("period close does not match")
)

// CloseLine is one account's closing balance.
type CloseLine struct {
	Account string
	Closing int64
}

// CloseRow is a stored period_closes row.
type CloseRow struct {
	Month time.Time // first day of the Lao month, as a UTC date
	CloseLine
	SHA256   string // lower-case hex: ChainHash of the row before and this row
	ClosedAt time.Time
}

// CloseSource reads the ledger as it was at a month end (created_at before end), in one snapshot.
type CloseSource interface {
	// EntryTotals is the sum of amount per entry type.
	EntryTotals(ctx context.Context, end time.Time) (map[string]int64, error)
	// UsersAfter lists up to limit users with a wallet and an id after after, by id.
	UsersAfter(ctx context.Context, after string, limit int) ([]string, error)
	// TrailEntries lists the entries of users, by user, each user's in write order.
	TrailEntries(ctx context.Context, users []string, end time.Time) (map[string][]TrailEntry, error)
}

// CloseTx is period_closes inside one transaction that holds the close lock (one close at a time).
type CloseTx interface {
	CloseRows(ctx context.Context) ([]CloseRow, error)
	InsertCloseRows(ctx context.Context, rows []CloseRow) error
}

type CloseStore interface {
	InCloseSnapshot(ctx context.Context, fn func(CloseSource) error) error
	InCloseTx(ctx context.Context, fn func(CloseTx) error) error
}

type Closer struct {
	store CloseStore
	now   func() time.Time
}

func NewCloser(st CloseStore, now func() time.Time) *Closer {
	if now == nil {
		now = time.Now
	}
	return &Closer{store: st, now: now}
}

// CloseResult is a month's stored rows; AlreadyClosed when they were stored by an earlier run.
type CloseResult struct {
	Month         time.Time
	Rows          []CloseRow
	AlreadyClosed bool
}

// Close stores month's closing lines, chained after the last stored row. A month already closed is
// verified instead and never rewritten. Months close in order with no gap, after the stored chain
// is checked (a rewritten earlier month stops the job); an unfinished month is refused.
func (c *Closer) Close(ctx context.Context, month time.Time) (CloseResult, error) {
	lines, err := c.Lines(ctx, month)
	if err != nil {
		return CloseResult{}, err
	}
	res := CloseResult{Month: month}
	err = c.store.InCloseTx(ctx, func(tx CloseTx) error {
		stored, err := tx.CloseRows(ctx)
		if err != nil {
			return err
		}
		sortCloseRows(stored)
		if mine := monthRows(stored, month); len(mine) > 0 {
			res.Rows, res.AlreadyClosed = mine, true
			return checkClose(stored, month, lines)
		}
		if problems := chainProblems(stored); len(problems) > 0 {
			return fmt.Errorf("close %s: %w: %s", month.Format("2006-01"), ErrCloseMismatch, strings.Join(problems, "; "))
		}
		prev := GenesisHash
		if n := len(stored); n > 0 {
			last := stored[n-1]
			if next := last.Month.AddDate(0, 1, 0); !next.Equal(month) {
				return fmt.Errorf("close %s: %w: %s is the last closed month, the next to close is %s", month.Format("2006-01"),
					ErrCloseOrder, last.Month.Format("2006-01"), next.Format("2006-01"))
			}
			prev = last.SHA256
		}
		at := c.now().UTC()
		for _, l := range lines {
			prev = ChainHash(prev, month, l)
			res.Rows = append(res.Rows, CloseRow{Month: month, CloseLine: l, SHA256: prev, ClosedAt: at})
		}
		return tx.InsertCloseRows(ctx, res.Rows)
	})
	if err != nil {
		return CloseResult{}, err
	}
	return res, nil
}

// Verify recomputes month's lines from the ledger and the hash of every stored row; any difference
// is ErrCloseMismatch.
func (c *Closer) Verify(ctx context.Context, month time.Time) (CloseResult, error) {
	lines, err := c.Lines(ctx, month)
	if err != nil {
		return CloseResult{}, err
	}
	res := CloseResult{Month: month, AlreadyClosed: true}
	err = c.store.InCloseTx(ctx, func(tx CloseTx) error {
		stored, err := tx.CloseRows(ctx)
		if err != nil {
			return err
		}
		sortCloseRows(stored)
		if res.Rows = monthRows(stored, month); len(res.Rows) == 0 {
			return fmt.Errorf("verify %s: %w", month.Format("2006-01"), ErrNotClosed)
		}
		return checkClose(stored, month, lines)
	})
	if err != nil {
		return CloseResult{}, err
	}
	return res, nil
}

// Lines computes month's closing lines from the entries written before its end, sorted by
// account: A's total per entry type, their sum (every wallet) and, replayed with the shadow's spend
// rule, what every user's funder accounts hold per funder. The funder accounts must add up to the
// wallets (M4, M5 as of the month end).
func (c *Closer) Lines(ctx context.Context, month time.Time) ([]CloseLine, error) {
	_, end := earn.LaoMonthBounds(month)
	if c.now().Before(end.Add(CloseGrace)) {
		return nil, fmt.Errorf("close %s: %w", month.Format("2006-01"), ErrMonthOpen)
	}
	var lines []CloseLine
	err := c.store.InCloseSnapshot(ctx, func(src CloseSource) error {
		totals, err := src.EntryTotals(ctx, end)
		if err != nil {
			return err
		}
		var wallets int64
		for typ, sum := range totals {
			lines = append(lines, CloseLine{Account: CloseEntriesPrefix + typ, Closing: sum})
			wallets += sum
		}
		lines = append(lines, CloseLine{Account: CloseWalletsTotal, Closing: wallets})
		held, err := heldByFunder(ctx, src, end)
		if err != nil {
			return err
		}
		var users int64
		for funder, n := range held {
			lines = append(lines, CloseLine{Account: CloseUsersPrefix + funder, Closing: n})
			users += n
		}
		if users != wallets {
			return fmt.Errorf("close %s: funder accounts hold %d, wallets %d: %w", month.Format("2006-01"), users, wallets, ErrCloseMismatch)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(lines, func(a, b CloseLine) int { return strings.Compare(a.Account, b.Account) })
	return lines, nil
}

// heldByFunder replays every user's entries, a page of users at a time, and sums what each funder's
// credits still hold.
func heldByFunder(ctx context.Context, src CloseSource, end time.Time) (map[string]int64, error) {
	held := map[string]int64{}
	after := ""
	for {
		users, err := src.UsersAfter(ctx, after, closeUserPage)
		if err != nil || len(users) == 0 {
			return held, err
		}
		entries, err := src.TrailEntries(ctx, users, end)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			t, err := ShadowRule.EarnTrail(entries[u])
			if err != nil {
				return nil, fmt.Errorf("user %s: %w", u, err)
			}
			for _, l := range t.Held {
				held[l.Funder] += int64(l.Balance)
			}
		}
		after = users[len(users)-1]
	}
}

// ChainHash is a row's hash: lower-case hex sha256 of "<prev> <YYYY-MM> <account> <closing>\n",
// prev being the hash of the row before (GenesisHash for the first row ever).
func ChainHash(prev string, month time.Time, l CloseLine) string {
	h := sha256.Sum256([]byte(prev + " " + month.Format("2006-01") + " " + l.Account + " " + strconv.FormatInt(l.Closing, 10) + "\n"))
	return hex.EncodeToString(h[:])
}

// sortCloseRows is the chain order: month, then account by bytes.
func sortCloseRows(rows []CloseRow) {
	slices.SortFunc(rows, func(a, b CloseRow) int {
		return cmp.Or(a.Month.Compare(b.Month), strings.Compare(a.Account, b.Account))
	})
}

func monthRows(sorted []CloseRow, month time.Time) []CloseRow {
	var out []CloseRow
	for _, r := range sorted {
		if r.Month.Equal(month) {
			out = append(out, r)
		}
	}
	return out
}

// checkClose re-chains every stored row (sorted) and compares month's rows with lines.
func checkClose(sorted []CloseRow, month time.Time, lines []CloseLine) error {
	problems := chainProblems(sorted)
	want := map[string]int64{}
	for _, l := range lines {
		want[l.Account] = l.Closing
	}
	got := map[string]int64{}
	for _, r := range monthRows(sorted, month) {
		got[r.Account] = r.Closing
	}
	for _, acct := range slices.Sorted(maps.Keys(mergeKeys(want, got))) {
		w, inWant := want[acct]
		g, inGot := got[acct]
		if inWant != inGot || w != g {
			problems = append(problems, fmt.Sprintf("%s %s: stored %s, ledger %s", month.Format("2006-01"), acct, present(g, inGot), present(w, inWant)))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrCloseMismatch, strings.Join(problems, "; "))
	}
	return nil
}

func mergeKeys(a, b map[string]int64) map[string]int64 {
	out := maps.Clone(a)
	maps.Copy(out, b)
	return out
}

func present(n int64, ok bool) string {
	if !ok {
		return "none"
	}
	return strconv.FormatInt(n, 10)
}

// chainProblems re-chains every stored row (sorted) and names each row whose hash differs.
func chainProblems(sorted []CloseRow) []string {
	var problems []string
	prev := GenesisHash
	for _, r := range sorted {
		if prev = ChainHash(prev, r.Month, r.CloseLine); prev != r.SHA256 {
			problems = append(problems, fmt.Sprintf("%s %s: stored hash differs from the chain", r.Month.Format("2006-01"), r.Account))
			prev = r.SHA256 // report each broken row once, not every row after it
		}
	}
	return problems
}
