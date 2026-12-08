package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// memClose is an in-memory ledger.CloseStore: entries per user (At = created_at), the users with a
// wallet and the stored rows. failOn makes the named method fail.
type memClose struct {
	entries map[string][]ledger.TrailEntry
	wallets []string
	rows    []ledger.CloseRow
	inserts int
	failOn  string
}

func (m *memClose) fail(name string) error {
	if m.failOn == name {
		return fmt.Errorf("%s: %w", name, errFail)
	}
	return nil
}

func (m *memClose) InCloseSnapshot(ctx context.Context, fn func(ledger.CloseSource) error) error {
	if err := m.fail("InCloseSnapshot"); err != nil {
		return err
	}
	return fn(m)
}

func (m *memClose) InCloseTx(ctx context.Context, fn func(ledger.CloseTx) error) error {
	if err := m.fail("InCloseTx"); err != nil {
		return err
	}
	saved := slices.Clone(m.rows)
	if err := fn(m); err != nil {
		m.rows = saved
		return err
	}
	return nil
}

func (m *memClose) EntryTotals(ctx context.Context, end time.Time) (map[string]int64, error) {
	out := map[string]int64{}
	for _, es := range m.entries {
		for _, e := range es {
			if e.At.Before(end) {
				out[e.Type] += int64(e.Amount)
			}
		}
	}
	return out, m.fail("EntryTotals")
}

func (m *memClose) UsersAfter(ctx context.Context, after string, limit int) ([]string, error) {
	users := slices.Sorted(slices.Values(m.wallets))
	var out []string
	for _, u := range users {
		if u > after && len(out) < limit {
			out = append(out, u)
		}
	}
	return out, m.fail("UsersAfter")
}

func (m *memClose) TrailEntries(ctx context.Context, users []string, end time.Time) (map[string][]ledger.TrailEntry, error) {
	out := map[string][]ledger.TrailEntry{}
	for _, u := range users {
		for _, e := range m.entries[u] {
			if e.At.Before(end) {
				out[u] = append(out[u], e)
			}
		}
	}
	return out, m.fail("TrailEntries")
}

func (m *memClose) CloseRows(ctx context.Context) ([]ledger.CloseRow, error) {
	// Stored order is not the chain order: the close sorts.
	out := slices.Clone(m.rows)
	slices.Reverse(out)
	return out, m.fail("CloseRows")
}

func (m *memClose) InsertCloseRows(ctx context.Context, rows []ledger.CloseRow) error {
	if err := m.fail("InsertCloseRows"); err != nil {
		return err
	}
	m.inserts++
	for _, r := range rows {
		for _, s := range m.rows {
			if s.Month.Equal(r.Month) && s.Account == r.Account {
				return errors.New("primary key violation")
			}
		}
	}
	m.rows = append(m.rows, rows...)
	return nil
}

var (
	novMonth = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	octMonth = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	// November ends 1 Dec 00:00 in Vientiane = 30 Nov 17:00 UTC.
	novEnd = time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)
	dec2   = time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)
)

// closeBook: noy earns TripBuddy 100 and S_cola 20 and spends 10 (sponsor first); bee earns 50 and
// loses it to a take-back; noy's earn of 30 lands after the month end.
func closeBook() *memClose {
	late := credit(6, ledger.FundedTripbuddy, 30, 30)
	late.At = novEnd // the first instant of December in Lao time
	return &memClose{
		wallets: []string{"noy", "bee"},
		entries: map[string][]ledger.TrailEntry{
			"noy": {credit(1, ledger.FundedTripbuddy, 100, 3), credit(2, scola, 20, 4), trailDebit(3, ledger.TypeSpend, ledger.FundedTripbuddy, 10, 10), late},
			"bee": {credit(4, ledger.FundedTripbuddy, 50, 5), trailDebit(5, ledger.TypeTakeBack, ledger.FundedTripbuddy, 50, 6)},
		},
	}
}

func atNow(t time.Time) func() time.Time { return func() time.Time { return t } }

func lines(rows []ledger.CloseRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%s=%d", r.Account, r.Closing))
	}
	return out
}

func TestCloseStoresChainedLines(t *testing.T) {
	st := closeBook()
	res, err := ledger.NewCloser(st, atNow(dec2)).Close(context.Background(), novMonth)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"entries:earn=170", "entries:spend=-10", "entries:take_back=-50", "users:sponsor:s_cola=10", "users:tripbuddy=100", "wallets:total=110"}
	if got := lines(res.Rows); !slices.Equal(got, want) || res.AlreadyClosed {
		t.Fatalf("rows = %v (already closed %v), want %v", got, res.AlreadyClosed, want)
	}
	prev := ledger.GenesisHash
	for _, r := range res.Rows {
		if prev = ledger.ChainHash(prev, novMonth, r.CloseLine); r.SHA256 != prev || !r.ClosedAt.Equal(dec2) || !r.Month.Equal(novMonth) {
			t.Errorf("row %+v: want hash %s", r, prev)
		}
	}
	if len(st.rows) != len(want) {
		t.Errorf("stored %d rows", len(st.rows))
	}
}

func TestCloseTwiceVerifiesAndNeverRewrites(t *testing.T) {
	st := closeBook()
	ctx := context.Background()
	first, err := ledger.NewCloser(st, atNow(dec2)).Close(ctx, novMonth)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ledger.NewCloser(st, atNow(dec2.Add(48*time.Hour))).Close(ctx, novMonth)
	if err != nil {
		t.Fatal(err)
	}
	if !again.AlreadyClosed || st.inserts != 1 || !slices.Equal(again.Rows, first.Rows) {
		t.Errorf("second close: already %v, inserts %d, rows equal %v", again.AlreadyClosed, st.inserts, slices.Equal(again.Rows, first.Rows))
	}
}

func TestCloseChainsAfterThePreviousMonthAndInOrder(t *testing.T) {
	st := closeBook()
	ctx := context.Background()
	c := ledger.NewCloser(st, atNow(dec2))
	oct, err := c.Close(ctx, octMonth)
	if err != nil {
		t.Fatal(err)
	}
	if got := lines(oct.Rows); !slices.Equal(got, []string{"wallets:total=0"}) {
		t.Fatalf("october = %v", got)
	}
	nov, err := c.Close(ctx, novMonth)
	if err != nil {
		t.Fatal(err)
	}
	if want := ledger.ChainHash(oct.Rows[0].SHA256, novMonth, nov.Rows[0].CloseLine); nov.Rows[0].SHA256 != want {
		t.Errorf("november does not chain after october")
	}
	if _, err := c.Close(ctx, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)); !errors.Is(err, ledger.ErrCloseOrder) {
		t.Errorf("september after november: %v", err)
	}
	if _, err := c.Verify(ctx, novMonth); err != nil {
		t.Errorf("verify: %v", err)
	}
}

func TestCloseRefusesAGapThenClosesTheMissedMonth(t *testing.T) {
	st := closeBook()
	ctx := context.Background()
	c := ledger.NewCloser(st, atNow(time.Date(2027, 1, 2, 2, 0, 0, 0, time.UTC)))
	decMonth := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if _, err := c.Close(ctx, octMonth); err != nil {
		t.Fatal(err)
	}
	_, err := c.Close(ctx, decMonth)
	if !errors.Is(err, ledger.ErrCloseOrder) || !strings.Contains(err.Error(), "2026-10 is the last closed month, the next to close is 2026-11") {
		t.Fatalf("december after october: %v", err)
	}
	if st.inserts != 1 {
		t.Errorf("inserts = %d", st.inserts)
	}
	// Recovery: close the missed month, then the next.
	for _, m := range []time.Time{novMonth, decMonth} {
		if _, err := c.Close(ctx, m); err != nil {
			t.Fatalf("%s: %v", m.Format("2006-01"), err)
		}
	}
	if got := lines(monthOnly(st.rows, decMonth)); !slices.Contains(got, "users:tripbuddy=130") {
		t.Errorf("december = %v", got)
	}
}

func monthOnly(rows []ledger.CloseRow, m time.Time) []ledger.CloseRow {
	var out []ledger.CloseRow
	for _, r := range rows {
		if r.Month.Equal(m) {
			out = append(out, r)
		}
	}
	return out
}

func TestCloseChecksTheStoredChainBeforeAppending(t *testing.T) {
	st := closeBook()
	ctx := context.Background()
	c := ledger.NewCloser(st, atNow(dec2))
	if _, err := c.Close(ctx, octMonth); err != nil {
		t.Fatal(err)
	}
	st.rows[0].Closing = 5 // October rewritten, its hash kept
	_, err := c.Close(ctx, novMonth)
	if !errors.Is(err, ledger.ErrCloseMismatch) || !strings.Contains(err.Error(), "2026-10 wallets:total: stored hash differs from the chain") {
		t.Errorf("close after a rewritten month: %v", err)
	}
	if st.inserts != 1 || len(st.rows) != 1 {
		t.Errorf("inserts %d, rows %d", st.inserts, len(st.rows))
	}
}

func TestCloseRefusesAnUnfinishedMonth(t *testing.T) {
	for _, now := range []time.Time{novEnd.Add(-time.Hour), novEnd.Add(ledger.CloseGrace - time.Second)} {
		st := closeBook()
		if _, err := ledger.NewCloser(st, atNow(now)).Close(context.Background(), novMonth); !errors.Is(err, ledger.ErrMonthOpen) {
			t.Errorf("now %v: %v", now, err)
		}
		if len(st.rows) != 0 {
			t.Errorf("now %v: stored %d rows", now, len(st.rows))
		}
	}
	if _, err := ledger.NewCloser(closeBook(), atNow(novEnd.Add(ledger.CloseGrace))).Close(context.Background(), novMonth); err != nil {
		t.Errorf("at the end of the grace: %v", err)
	}
}

func TestVerifyDetectsTampering(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		tamper func(st *memClose)
		want   []string
	}{
		{"closing changed, hash kept", func(st *memClose) { st.rows[4].Closing++ },
			[]string{"users:tripbuddy: stored hash differs", "users:tripbuddy: stored 101, ledger 100"}},
		{"closing and the whole chain rewritten", func(st *memClose) {
			st.rows[4].Closing++
			prev := ledger.GenesisHash
			for i := range st.rows {
				prev = ledger.ChainHash(prev, st.rows[i].Month, st.rows[i].CloseLine)
				st.rows[i].SHA256 = prev
			}
		}, []string{"users:tripbuddy: stored 101, ledger 100"}},
		{"a row removed", func(st *memClose) { st.rows = st.rows[:5] }, []string{"wallets:total: stored none, ledger 110"}},
		{"an entry back-dated into the month", func(st *memClose) {
			st.entries["bee"] = append(st.entries["bee"], credit(7, ledger.FundedTripbuddy, 5, 20))
		}, []string{"entries:earn: stored 170, ledger 175", "wallets:total: stored 110, ledger 115"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := closeBook()
			cl := ledger.NewCloser(st, atNow(dec2))
			if _, err := cl.Close(ctx, novMonth); err != nil {
				t.Fatal(err)
			}
			c.tamper(st)
			_, err := cl.Verify(ctx, novMonth)
			if !errors.Is(err, ledger.ErrCloseMismatch) {
				t.Fatalf("verify: %v", err)
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
			if _, err := cl.Close(ctx, novMonth); !errors.Is(err, ledger.ErrCloseMismatch) || st.inserts != 1 {
				t.Errorf("close of the tampered month: %v, inserts %d", err, st.inserts)
			}
		})
	}
}

func TestChainHashIsTheDocumentedRecipe(t *testing.T) {
	// ops/close.md: printf '%s %s %s %s\n' "$prev" 2026-11 entries:earn 150 | sha256sum
	h1 := ledger.ChainHash(ledger.GenesisHash, novMonth, ledger.CloseLine{Account: "entries:earn", Closing: 150})
	h2 := ledger.ChainHash(h1, novMonth, ledger.CloseLine{Account: "entries:spend", Closing: -60})
	if h1 != "67f707515000e0830aa750ff0b6ca2754d505e6b06b85a62e963ec1cb04bc012" ||
		h2 != "6ac61b595b95b5ccb5b6ace5fc9be0966d4556825a04966e6732e85fe912027c" {
		t.Errorf("hashes changed: %s %s", h1, h2)
	}
}

func TestCloseRefusesWhenFunderAccountsDisagreeWithWallets(t *testing.T) {
	st := closeBook()
	st.wallets = []string{"noy"} // bee's entries have no wallet: the replay misses them
	st.entries["bee"] = st.entries["bee"][:1]
	_, err := ledger.NewCloser(st, atNow(dec2)).Close(context.Background(), novMonth)
	if !errors.Is(err, ledger.ErrCloseMismatch) || !strings.Contains(err.Error(), "funder accounts hold 110, wallets 160") {
		t.Errorf("err = %v", err)
	}
	if len(st.rows) != 0 {
		t.Errorf("stored %d rows", len(st.rows))
	}
}

func TestCloseReplaysEveryPageOfUsers(t *testing.T) {
	st := &memClose{entries: map[string][]ledger.TrailEntry{}}
	for i := range 1001 {
		u := fmt.Sprintf("u%04d", i)
		st.wallets = append(st.wallets, u)
		st.entries[u] = []ledger.TrailEntry{credit(int64(i+1), ledger.FundedTripbuddy, 2, 1)}
	}
	res, err := ledger.NewCloser(st, atNow(dec2)).Close(context.Background(), novMonth)
	if err != nil {
		t.Fatal(err)
	}
	if got := lines(res.Rows); !slices.Equal(got, []string{"entries:earn=2002", "users:tripbuddy=2002", "wallets:total=2002"}) {
		t.Errorf("rows = %v", got)
	}
}

func TestCloseErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := ledger.NewCloser(closeBook(), atNow(dec2)).Verify(ctx, novMonth); !errors.Is(err, ledger.ErrNotClosed) {
		t.Errorf("verify of an open month: %v", err)
	}
	if _, err := ledger.NewCloser(closeBook(), atNow(dec2)).Verify(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); !errors.Is(err, ledger.ErrMonthOpen) {
		t.Errorf("verify of december: %v", err)
	}
	bad := closeBook()
	bad.entries["noy"] = append(bad.entries["noy"], ledger.TrailEntry{ID: 9, Type: ledger.TypeEarn, At: nov(20)})
	if _, err := ledger.NewCloser(bad, atNow(dec2)).Close(ctx, novMonth); !errors.Is(err, ledger.ErrDrawAmount) {
		t.Errorf("zero entry: %v", err)
	}
	// The real clock: October 2020 ended long ago.
	if _, err := ledger.NewCloser(closeBook(), nil).Close(ctx, time.Date(2020, 10, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Errorf("real clock: %v", err)
	}
	for _, method := range []string{"InCloseSnapshot", "EntryTotals", "UsersAfter", "TrailEntries", "InCloseTx", "CloseRows", "InsertCloseRows"} {
		st := closeBook()
		st.failOn = method
		if _, err := ledger.NewCloser(st, atNow(dec2)).Close(ctx, novMonth); !errors.Is(err, errFail) {
			t.Errorf("close, %s failing: %v", method, err)
		}
		if method == "InsertCloseRows" {
			continue
		}
		if _, err := ledger.NewCloser(st, atNow(dec2)).Verify(ctx, novMonth); !errors.Is(err, errFail) {
			t.Errorf("verify, %s failing: %v", method, err)
		}
	}
}
