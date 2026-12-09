package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func TestPlanMigration(t *testing.T) {
	cases := []struct {
		name                       string
		in                         ledger.OldWallet
		points, shortfall, carried int64
		err                        string
	}{
		{name: "points only", in: ledger.OldWallet{OldBalance: 50}, points: 500},
		{name: "creator points move to cash", in: ledger.OldWallet{OldBalance: 100, CreatorPoints: 30, CreatorLAK: 3000}, points: 700, carried: 3000},
		{name: "zero balance", in: ledger.OldWallet{}},
		{name: "all creator points", in: ledger.OldWallet{OldBalance: 10, CreatorPoints: 10, CreatorLAK: 1500}, carried: 1500},
		{name: "creator points above balance: shortfall", in: ledger.OldWallet{OldBalance: 20, CreatorPoints: 50, CreatorLAK: 5000}, shortfall: 30, carried: 2000},
		{name: "shortfall uses up the creator cash", in: ledger.OldWallet{CreatorPoints: 10, CreatorLAK: 1000}, shortfall: 10},
		{name: "shortfall above the creator cash", in: ledger.OldWallet{CreatorPoints: 10, CreatorLAK: 900}, shortfall: 10},
		{name: "largest entry", in: ledger.OldWallet{OldBalance: math.MaxInt32 / 10}, points: math.MaxInt32 / 10 * 10},
		{name: "largest creator cash, no overflow", in: ledger.OldWallet{CreatorPoints: math.MaxInt32, CreatorLAK: math.MaxInt64},
			shortfall: math.MaxInt32, carried: math.MaxInt64 - math.MaxInt32*100},
		{name: "entry above int4", in: ledger.OldWallet{OldBalance: math.MaxInt32/10 + 1}, err: "do not fit a ledger amount"},
		{name: "old balance above int4", in: ledger.OldWallet{OldBalance: math.MaxInt32 + 1, CreatorPoints: math.MaxInt32}, err: "must be <="},
		{name: "creator points above int4", in: ledger.OldWallet{CreatorPoints: math.MaxInt32 + 1}, err: "must be <="},
		{name: "negative balance", in: ledger.OldWallet{OldBalance: -1}, err: ">= 0"},
		{name: "negative creator points", in: ledger.OldWallet{CreatorPoints: -1}, err: ">= 0"},
		{name: "negative creator lak", in: ledger.OldWallet{CreatorLAK: -1}, err: ">= 0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.in.UserID = "u1"
			m, err := ledger.PlanMigration(c.in)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if m.NewPoints != c.points || m.Shortfall != c.shortfall || m.CreatorLAKCarried != c.carried || m.OldWallet != c.in {
				t.Errorf("got %+v, want points %d shortfall %d carried %d", m, c.points, c.shortfall, c.carried)
			}
			if err := ledger.CheckMigration(m.OldWallet, m.NewPoints, m.CreatorLAKCarried, m.Shortfall); err != nil {
				t.Errorf("checks on the plan: %v", err)
			}
		})
	}
	for _, id := range []string{"", strings.Repeat("x", ledger.MaxIDLen+1)} {
		if _, err := ledger.PlanMigration(ledger.OldWallet{UserID: id}); err == nil {
			t.Errorf("user_id of %d bytes accepted", len(id))
		}
	}
}

// Each Spec B.0 step 4 check fails on its own wrong value.
func TestCheckMigrationCatchesWrongValues(t *testing.T) {
	in := ledger.OldWallet{UserID: "u1", OldBalance: 20, CreatorPoints: 50, CreatorLAK: 5000} // 0 points, shortfall 30, 2000 LAK
	cases := []struct {
		points, lak, shortfall int64
		want                   []string
	}{
		{0, 2000, 30, nil},
		{10, 2000, 30, []string{"(a)", "(c)"}},
		{0, 2100, 30, []string{"(b)"}},
		{0, 2000, 29, []string{"(a)", "(b)", "(c)"}},
	}
	for _, c := range cases {
		err := ledger.CheckMigration(in, c.points, c.lak, c.shortfall)
		var got []string
		for _, k := range []string{"(a)", "(b)", "(c)"} {
			if err != nil && strings.Contains(err.Error(), k) {
				got = append(got, k)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("points %d lak %d shortfall %d: failed %v, want %v (%v)", c.points, c.lak, c.shortfall, got, c.want, err)
		}
	}
}

func TestParseOldWallets(t *testing.T) {
	ms, err := ledger.ParseOldWallets(strings.NewReader("user_id,old_balance,creator_points,creator_lak\r\nu1,100,30,3000\r\n\"u,2\",0,0,0\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []ledger.OldWallet{{UserID: "u1", OldBalance: 100, CreatorPoints: 30, CreatorLAK: 3000}, {UserID: "u,2"}}
	if len(ms) != 2 || ms[0].OldWallet != want[0] || ms[1].OldWallet != want[1] || ms[0].NewPoints != 700 {
		t.Errorf("parsed %+v", ms)
	}

	const header = "user_id,old_balance,creator_points,creator_lak\n"
	bad := []struct{ name, file, want string }{
		{"empty", "", "empty file"},
		{"header only", header, "no rows"},
		{"other header", "user,balance,creator_points,creator_lak\nu1,1,0,0\n", "line 1: the header"},
		{"header order", "user_id,creator_points,old_balance,creator_lak\nu1,1,0,0\n", "line 1: the header"},
		{"short header", "user_id,old_balance\n", "line 1: the header"},
		{"missing field", header + "u1,1,0\n", "line 2: want 4 fields, got 3"},
		{"extra field", header + "u1,1,0,0,9\n", "line 2: want 4 fields, got 5"},
		{"decimal", header + "u1,1,0,10.5\n", "line 2: creator_lak is not an integer"},
		{"blank number", header + "u1,,0,0\n", "line 2: old_balance is not an integer"},
		{"spaces in number", header + "u1, 1,0,0\n", "line 2: old_balance is not an integer"},
		{"int64 overflow", header + "u1,1,0,9223372036854775808\n", "line 2: creator_lak is not an integer"},
		{"negative", header + "u1,-1,0,0\n", "line 2: old_balance, creator_points and creator_lak must be >= 0"},
		{"empty user", header + ",1,0,0\n", "line 2: user_id must be"},
		{"spaced user", header + " u1,1,0,0\n", "line 2: user_id has surrounding spaces"},
		{"duplicate user", header + "u1,1,0,0\nu2,1,0,0\nu1,2,0,0\n", "line 4: user_id repeats line 2"},
		{"entry overflow", header + "u1,214748365,0,0\n", "line 2: 2147483650 new points do not fit"},
		{"broken quote", header + "\"u1,1,0,0\n", "not a valid CSV file"},
		{"good rows do not save a bad one", header + "u1,1,0,0\nu2,x,0,0\nu3,1,0,0\n", "1 bad rows, nothing written:\nline 3:"},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			ms, err := ledger.ParseOldWallets(strings.NewReader(c.file))
			if err == nil || !strings.Contains(err.Error(), c.want) || ms != nil {
				t.Errorf("err = %v (rows %d), want %q", err, len(ms), c.want)
			}
		})
	}

	var many strings.Builder
	many.WriteString(header)
	for i := range 25 {
		fmt.Fprintf(&many, "u%d,-1,0,0\n", i)
	}
	_, err = ledger.ParseOldWallets(strings.NewReader(many.String()))
	if err == nil || !strings.HasPrefix(err.Error(), "25 bad rows") || !strings.Contains(err.Error(), "line 21:") ||
		strings.Contains(err.Error(), "line 22:") || !strings.HasSuffix(err.Error(), "… and 5 more") {
		t.Errorf("capped list: %v", err)
	}
}

func TestSumMigrations(t *testing.T) {
	plan := func(w ledger.OldWallet) ledger.WalletMigration {
		m, err := ledger.PlanMigration(w)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	ms := []ledger.WalletMigration{
		plan(ledger.OldWallet{UserID: "a", OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500}),
		plan(ledger.OldWallet{UserID: "b", OldBalance: 20, CreatorPoints: 50, CreatorLAK: 5000}),
		plan(ledger.OldWallet{UserID: "c", CreatorPoints: 10, CreatorLAK: 900}),
		plan(ledger.OldWallet{UserID: "d", OldBalance: 7}),
	}
	got, err := ledger.SumMigrations(ms)
	if err != nil {
		t.Fatal(err)
	}
	want := ledger.MigrationTotals{
		Users: 4, OldPoints: 127, NewPoints: 770, CreatorPoints: 90, CreatorLAK: 8400, CreatorLAKCarried: 4500,
		ShortfallUsers: 2, Shortfall: 40, NoCreatorRowUsers: 1, CreatorLAKNotCarried: 3900,
		LAKDifferenceUsers: 2, LAKDifference: -600,
	}
	if got != want {
		t.Errorf("totals\n got %+v\nwant %+v", got, want)
	}
	huge := plan(ledger.OldWallet{UserID: "x", CreatorLAK: math.MaxInt64})
	if _, err := ledger.SumMigrations([]ledger.WalletMigration{huge, huge}); err == nil {
		t.Error("overflowing totals accepted")
	}
}

// memMigrations adds the migration tables to memRepo; InMigrationTx rolls back on error.
type memMigrations struct {
	*memRepo
	records  map[string]ledger.MigrationRecord
	creators map[string]int64 // idempotency key → amount
	extraLAK map[string]int64 // creator rows written by something else, per user
	onInputs func()           // runs once after the first WalletMigrationInputs: a concurrent run commits
}

func newMemMigrations() *memMigrations {
	return &memMigrations{memRepo: newMemRepo(), records: map[string]ledger.MigrationRecord{},
		creators: map[string]int64{}, extraLAK: map[string]int64{}}
}

func (m *memMigrations) InMigrationTx(_ context.Context, fn func(ledger.MigrationTx) error) error {
	entries, wallets := slices.Clone(m.entries), maps.Clone(m.wallets)
	records, creators := maps.Clone(m.records), maps.Clone(m.creators)
	funders, gaps := map[string][]ledger.FunderBalance{}, slices.Clone(m.gaps)
	for u, accts := range m.funders {
		funders[u] = slices.Clone(accts)
	}
	if err := fn(m); err != nil {
		m.entries, m.wallets, m.records, m.creators = entries, wallets, records, creators
		m.funders, m.gaps = funders, gaps
		return err
	}
	return nil
}

func (m *memMigrations) WalletMigrations(context.Context) ([]ledger.MigrationState, error) {
	if err := m.fail("WalletMigrations"); err != nil {
		return nil, err
	}
	var out []ledger.MigrationState
	for _, r := range m.records {
		s := ledger.MigrationState{OldWallet: r.OldWallet, Shortfall: r.Shortfall, CreatorRowsLAK: m.creators["migration:"+r.UserID] + m.extraLAK[r.UserID]}
		for _, e := range m.entries {
			if e.UserID == r.UserID && e.SourceType == ledger.SourceMigration {
				s.LedgerPoints += int64(e.Amount)
			}
		}
		out = append(out, s)
	}
	return out, nil
}

func (m *memMigrations) WalletMigrationInputs(_ context.Context, userID string) (ledger.OldWallet, bool, error) {
	if err := m.fail("WalletMigrationInputs"); err != nil {
		return ledger.OldWallet{}, false, err
	}
	r, ok := m.records[userID]
	if hook := m.onInputs; hook != nil {
		m.onInputs = nil
		hook()
	}
	return r.OldWallet, ok, nil
}

func (m *memMigrations) InsertMigrationCreatorEarning(_ context.Context, userID string, amount int64, _ time.Time) (int64, bool, error) {
	if err := m.fail("InsertMigrationCreatorEarning"); err != nil {
		return 0, false, err
	}
	key := "migration:" + userID
	if _, ok := m.creators[key]; ok {
		return 0, false, nil
	}
	m.creators[key] = amount
	return int64(len(m.creators)), true, nil
}

func (m *memMigrations) InsertWalletMigration(_ context.Context, r ledger.MigrationRecord) (bool, error) {
	if err := m.fail("InsertWalletMigration"); err != nil {
		return false, err
	}
	if _, ok := m.records[r.UserID]; ok {
		return false, nil
	}
	m.records[r.UserID] = r
	return true, nil
}

var migratedAt = time.Date(2026, 12, 9, 18, 30, 0, 0, time.UTC) // 01:30 on 10 Dec in Vientiane

func planned(t *testing.T, w ledger.OldWallet) ledger.WalletMigration {
	t.Helper()
	m, err := ledger.PlanMigration(w)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMigratorApply(t *testing.T) {
	ctx := context.Background()
	repo := newMemMigrations()
	mig := ledger.NewMigrator(repo, func() time.Time { return migratedAt })
	w := planned(t, ledger.OldWallet{UserID: "u1", OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500})

	if ok, err := mig.Apply(ctx, w); !ok || err != nil {
		t.Fatalf("first apply = %v, %v", ok, err)
	}
	if len(repo.entries) != 1 {
		t.Fatalf("entries %+v", repo.entries)
	}
	e := repo.entries[0]
	want := ledger.NewEntry{UserID: "u1", Type: ledger.TypeEarn, Category: ledger.CategoryAdmin, Amount: 700,
		RuleKey: "migration:u1:earn:u1:1", ActionDay: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
		FundedBy: ledger.FundedTripbuddy, Reason: ledger.ReasonMigration, SourceType: ledger.SourceMigration,
		SourceID: "u1", CreatedAt: migratedAt}
	if e.SpendableAfter != nil || fmt.Sprint(e) != fmt.Sprint(want) {
		t.Errorf("entry\n got %+v\nwant %+v", e, want)
	}
	if wal := repo.wallets["u1"]; wal.Balance != 700 || wal.LastActivityAt == nil || !wal.LastActivityAt.Equal(migratedAt) {
		t.Errorf("wallet %+v", wal)
	}
	if repo.creators["migration:u1"] != 2500 {
		t.Errorf("creator rows %v", repo.creators)
	}
	if r := repo.records["u1"]; r.WalletMigration != w || r.EntryID != 1 || r.CreatorEarningID != 1 || !r.MigratedAt.Equal(migratedAt) {
		t.Errorf("record %+v", r)
	}

	if ok, err := mig.Apply(ctx, w); ok || err != nil {
		t.Errorf("re-run = %v, %v, want already applied", ok, err)
	}
	changed := planned(t, ledger.OldWallet{UserID: "u1", OldBalance: 101, CreatorPoints: 30, CreatorLAK: 2500})
	if _, err := mig.Apply(ctx, changed); !errors.Is(err, ledger.ErrMigrationMismatch) {
		t.Errorf("changed input: err = %v", err)
	}
	if len(repo.entries) != 1 || repo.wallets["u1"].Balance != 700 || len(repo.creators) != 1 {
		t.Errorf("re-runs wrote: entries %d wallet %+v creators %v", len(repo.entries), repo.wallets["u1"], repo.creators)
	}
}

// With the shadow on, the import moves the funder accounts like every other wallet write: a user
// whose accounts already exist gets the migrated points there too, so they still add up to the wallet.
func TestMigratorApplyMovesFunderAccounts(t *testing.T) {
	ctx := context.Background()
	repo := newMemMigrations()
	repo.shadow = true
	opened := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	repo.wallets["u1"] = ledger.Wallet{UserID: "u1", Balance: 40}
	repo.funders["u1"] = []ledger.FunderBalance{{Funder: ledger.FundedTripbuddy, LaoDay: opened, Balance: 40}}
	mig := ledger.NewMigrator(repo, func() time.Time { return migratedAt })

	if ok, err := mig.Apply(ctx, planned(t, ledger.OldWallet{UserID: "u1", OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500})); !ok || err != nil {
		t.Fatalf("apply = %v, %v", ok, err)
	}
	sum := 0
	for _, b := range repo.funders["u1"] {
		sum += b.Balance
	}
	if wal := repo.wallets["u1"]; wal.Balance != 740 || sum != wal.Balance || len(repo.gaps) != 0 {
		t.Fatalf("wallet %d, funder accounts %+v (sum %d), gaps %+v", wal.Balance, repo.funders["u1"], sum, repo.gaps)
	}

	// A failing shadow write rolls the whole user back: no entry, no record, no wallet change.
	repo.failOn = "CreditFunder"
	if _, err := mig.Apply(ctx, planned(t, ledger.OldWallet{UserID: "u2", OldBalance: 10})); err == nil {
		t.Fatal("apply with a failing shadow write succeeded")
	}
	if _, ok := repo.records["u2"]; ok || repo.wallets["u2"].Balance != 0 || len(repo.entries) != 1 {
		t.Fatalf("rolled-back user written: records %v, wallet %+v, entries %d", repo.records, repo.wallets["u2"], len(repo.entries))
	}
}

// No points and no cash: only the record; no wallet is created.
func TestMigratorApplyNothingToCarry(t *testing.T) {
	repo := newMemMigrations()
	mig := ledger.NewMigrator(repo, nil)
	w := planned(t, ledger.OldWallet{UserID: "u1", CreatorPoints: 10, CreatorLAK: 900})
	if ok, err := mig.Apply(context.Background(), w); !ok || err != nil {
		t.Fatalf("apply = %v, %v", ok, err)
	}
	r, ok := repo.records["u1"]
	if !ok || r.EntryID != 0 || r.CreatorEarningID != 0 || r.Shortfall != 10 || len(repo.entries) != 0 || len(repo.wallets) != 0 || len(repo.creators) != 0 {
		t.Errorf("record %+v, entries %d, wallets %v, creators %v", r, len(repo.entries), repo.wallets, repo.creators)
	}
}

// A failure at any step leaves nothing of the user behind (one transaction, money rule 4).
func TestMigratorApplyRollsBack(t *testing.T) {
	w := planned(t, ledger.OldWallet{UserID: "u1", OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500})
	for _, step := range []string{"LockWallet", "WalletMigrationInputs", "InsertEntry", "InsertMigrationCreatorEarning", "InsertWalletMigration", "ApplyToWallet"} {
		t.Run(step, func(t *testing.T) {
			repo := newMemMigrations()
			repo.failOn = step
			ok, err := ledger.NewMigrator(repo, func() time.Time { return migratedAt }).Apply(context.Background(), w)
			if ok || !errors.Is(err, errFail) {
				t.Fatalf("apply = %v, %v", ok, err)
			}
			if len(repo.entries)+len(repo.wallets)+len(repo.creators)+len(repo.records) != 0 {
				t.Errorf("left behind: entries %v wallets %v creators %v records %v", repo.entries, repo.wallets, repo.creators, repo.records)
			}
		})
	}
	if _, err := ledger.NewMigrator(newMemMigrations(), nil).Apply(context.Background(), ledger.WalletMigration{OldWallet: w.OldWallet, NewPoints: 1}); err == nil {
		t.Error("a plan failing the checks was applied")
	}
}

// Money rule 3: a key that already exists is "already applied" when a run recorded it, and refused
// (nothing written) when something else wrote it.
func TestMigratorApplyExistingKeys(t *testing.T) {
	ctx := context.Background()
	w := planned(t, ledger.OldWallet{UserID: "u1", OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500})
	cashOnly := planned(t, ledger.OldWallet{UserID: "u1", OldBalance: 30, CreatorPoints: 30, CreatorLAK: 2500})
	nothing := planned(t, ledger.OldWallet{UserID: "u1"})
	cases := []struct {
		name  string
		w     ledger.WalletMigration
		setup func(*memMigrations)
		want  string
	}{
		{"entry without record", w, func(r *memMigrations) {
			r.entries = append(r.entries, ledger.NewEntry{UserID: "u1", RuleKey: "migration:u1:earn:u1:1", Amount: 5})
		}, "entry migration:u1:earn:u1:1 already exists without a migration record"},
		{"creator row without record", cashOnly, func(r *memMigrations) { r.creators["migration:u1"] = 1 },
			"creator row migration:u1 already exists without a migration record"},
		{"concurrent run, entry", w, func(r *memMigrations) {
			r.onInputs = func() {
				r.entries = append(r.entries, ledger.NewEntry{UserID: "u1", RuleKey: "migration:u1:earn:u1:1", Amount: 700})
				r.records["u1"] = ledger.MigrationRecord{WalletMigration: w}
			}
		}, ""},
		{"concurrent run, creator row", cashOnly, func(r *memMigrations) {
			r.onInputs = func() {
				r.creators["migration:u1"] = 2500
				r.records["u1"] = ledger.MigrationRecord{WalletMigration: cashOnly}
			}
		}, ""},
		{"concurrent run, record", nothing, func(r *memMigrations) {
			r.onInputs = func() { r.records["u1"] = ledger.MigrationRecord{WalletMigration: nothing} }
		}, ""},
		{"concurrent run with other values", nothing, func(r *memMigrations) {
			r.onInputs = func() { r.records["u1"] = ledger.MigrationRecord{WalletMigration: w} }
		}, ledger.ErrMigrationMismatch.Error()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := newMemMigrations()
			c.setup(repo)
			before := len(repo.entries)
			ok, err := ledger.NewMigrator(repo, nil).Apply(ctx, c.w)
			if ok || (c.want == "" && err != nil) || (c.want != "" && (err == nil || err.Error() != c.want)) {
				t.Fatalf("apply = %v, %v, want error %q", ok, err, c.want)
			}
			if c.want != "" && (len(repo.entries) != before || len(repo.wallets) != 0) {
				t.Errorf("refused apply wrote: entries %v wallets %v", repo.entries, repo.wallets)
			}
		})
	}
}

func TestMigratorCheck(t *testing.T) {
	ctx := context.Background()
	repo := newMemMigrations()
	mig := ledger.NewMigrator(repo, nil)
	a := planned(t, ledger.OldWallet{UserID: "a", OldBalance: 100, CreatorPoints: 30, CreatorLAK: 2500})
	b := planned(t, ledger.OldWallet{UserID: "b", OldBalance: 5})
	c := planned(t, ledger.OldWallet{UserID: "c", CreatorPoints: 4, CreatorLAK: 900})
	for _, w := range []ledger.WalletMigration{a, b, c} {
		if _, err := mig.Apply(ctx, w); err != nil {
			t.Fatal(err)
		}
	}
	d := planned(t, ledger.OldWallet{UserID: "d", OldBalance: 1})
	got, err := mig.Check(ctx, []ledger.WalletMigration{a, b, c, d})
	if err != nil || !got.OK() || got.Done != 3 || len(got.Pending) != 1 || got.Pending[0] != d {
		t.Fatalf("clean check = %+v, %v", got, err)
	}

	repo.extraLAK["a"] = 100 // a stray creator row
	bChanged := planned(t, ledger.OldWallet{UserID: "b", OldBalance: 6})
	wrong := d
	wrong.NewPoints = 20
	got, err = mig.Check(ctx, []ledger.WalletMigration{a, bChanged, wrong})
	if err != nil {
		t.Fatal(err)
	}
	problems := map[string]string{}
	for _, f := range got.Failures {
		problems[f.UserID] = f.Problem
	}
	if got.OK() || got.Done != 0 || len(got.Pending) != 0 || len(problems) != 4 ||
		!strings.HasPrefix(problems["a"], "stored: (b)") || problems["b"] != ledger.ErrMigrationMismatch.Error() ||
		problems["c"] != "migrated, but not in this file" || !strings.HasPrefix(problems["d"], "computed: (a)") {
		t.Errorf("check = %+v", got)
	}

	// A stored user whose file values fail the computed check is reported once, not also as
	// missing from the file.
	cWrong := c
	cWrong.CreatorLAKCarried++
	got, err = mig.Check(ctx, []ledger.WalletMigration{a, b, cWrong})
	if err != nil {
		t.Fatal(err)
	}
	var cFailures []string
	for _, f := range got.Failures {
		if f.UserID == "c" {
			cFailures = append(cFailures, f.Problem)
		}
	}
	if len(cFailures) != 1 || !strings.HasPrefix(cFailures[0], "computed: (b)") {
		t.Errorf("c reported %q, want one computed failure", cFailures)
	}

	repo.failOn = "WalletMigrations"
	if _, err := mig.Check(ctx, nil); !errors.Is(err, errFail) {
		t.Errorf("read failure: %v", err)
	}
}
