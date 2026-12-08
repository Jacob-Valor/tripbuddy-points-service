package ledger_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func mustAcct(t *testing.T, key string) ledger.Account {
	t.Helper()
	a, err := ledger.ParseAccount(key)
	if err != nil {
		t.Fatalf("ParseAccount(%q): %v", key, err)
	}
	return a
}

func TestAccountKeysRoundTrip(t *testing.T) {
	for _, key := range []string{
		"user:noy:tripbuddy", "user:noy:sponsor:s_cola", "budget:create", "budget:reserve",
		"sponsor:s_cola", "end:redeemed", "end:expired", "end:taken_back", "end:converted",
	} {
		if got := mustAcct(t, key).String(); got != key {
			t.Errorf("%q round-trips as %q", key, got)
		}
	}
	for _, key := range []string{
		"", "user", "user:noy", "user:noy:s_cola", "user::tripbuddy", "user:noy:sponsor:", "user:noy:sponsor:a b",
		"budget:", "budget:Create", "sponsor:", "end:lost", "wallet:noy", "user:n:oy:tripbuddy",
	} {
		if _, err := ledger.ParseAccount(key); !errors.Is(err, ledger.ErrAccountKey) {
			t.Errorf("ParseAccount(%q) = %v, want ErrAccountKey", key, err)
		}
	}
	if _, err := ledger.UserAccount("a:b", ledger.FundedTripbuddy); !errors.Is(err, ledger.ErrAccountKey) {
		t.Errorf("a user id with ':' must be refused, got %v", err)
	}
}

func TestMoveValidate(t *testing.T) {
	noyTB, noyCola := mustAcct(t, "user:noy:tripbuddy"), mustAcct(t, "user:noy:sponsor:s_cola")
	ken, redeemed, budget := mustAcct(t, "user:ken:tripbuddy"), mustAcct(t, "end:redeemed"), mustAcct(t, "budget:create")
	for _, c := range []struct {
		name string
		m    ledger.Move
		want error
	}{
		{"earn", ledger.Move{From: budget, To: noyTB, Amount: 10}, nil},
		{"spend", ledger.Move{From: noyCola, To: redeemed, Amount: 20}, nil},
		{"zero", ledger.Move{From: budget, To: noyTB, Amount: 0}, ledger.ErrMoveAmount},
		{"negative", ledger.Move{From: budget, To: noyTB, Amount: -5}, ledger.ErrMoveAmount},
		{"same account", ledger.Move{From: redeemed, To: redeemed, Amount: 1}, ledger.ErrMoveSameAcct},
		{"user to user", ledger.Move{From: noyTB, To: ken, Amount: 1}, ledger.ErrMoveUserToUser},
		{"own funder to funder", ledger.Move{From: noyCola, To: noyTB, Amount: 1}, ledger.ErrMoveUserToUser},
	} {
		if err := c.m.Validate(); !errors.Is(err, c.want) {
			t.Errorf("%s: Validate = %v, want %v", c.name, err, c.want)
		}
	}
	if err := ledger.ValidateMoves([]ledger.Move{{From: budget, To: noyTB, Amount: 1}, {From: noyTB, To: ken, Amount: 1}}); !errors.Is(err, ledger.ErrMoveUserToUser) {
		t.Errorf("one bad move must refuse the set, got %v", err)
	}
	if err := ledger.ValidateMoves(nil); err == nil {
		t.Error("an empty move set must be refused")
	}
}

var (
	day1 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day2 = day1.AddDate(0, 0, 1)
	day3 = day1.AddDate(0, 0, 2)
)

const cola, air = "sponsor:s_cola", "sponsor:s_air"

func TestSpendRuleSponsorFirstSplit(t *testing.T) {
	// Noy: 20 from S_cola, 480 from TripBuddy; a 500 voucher is paid 20 / 480.
	accts := []ledger.FunderBalance{
		{Funder: ledger.FundedTripbuddy, LaoDay: day1, Balance: 480},
		{Funder: cola, LaoDay: day2, Balance: 20},
	}
	draws, err := ledger.SponsorFirst.Spend(accts, 500, day3)
	if err != nil {
		t.Fatal(err)
	}
	want := []ledger.Draw{{Funder: cola, LaoDay: day2, Amount: 20}, {Funder: ledger.FundedTripbuddy, LaoDay: day1, Amount: 480}}
	if !reflect.DeepEqual(draws, want) {
		t.Fatalf("draws = %+v, want %+v", draws, want)
	}
	moves, err := ledger.DrawMoves("noy", draws, mustAcct(t, "end:redeemed"))
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 2 || moves[0].From.String() != "user:noy:sponsor:s_cola" || moves[0].Amount != 20 ||
		moves[1].From.String() != "user:noy:tripbuddy" || moves[1].Amount != 480 {
		t.Fatalf("moves = %+v", moves)
	}
}

func TestSpendRuleOrders(t *testing.T) {
	accts := []ledger.FunderBalance{
		{Funder: ledger.FundedTripbuddy, LaoDay: day1, Balance: 10},
		{Funder: air, LaoDay: day2, Balance: 10},
		{Funder: cola, LaoDay: day2, Balance: 10},
		{Funder: ledger.FundedTripbuddy, LaoDay: day2, Balance: 10},
		{Funder: cola, LaoDay: day3, Balance: 10},
		{Funder: air, LaoDay: day1, Balance: 10},
	}
	type fd struct {
		f string
		d time.Time
	}
	order := func(v ledger.RuleVersion) []fd {
		var out []fd
		for _, b := range v.Order(accts) {
			out = append(out, fd{b.Funder, b.LaoDay})
		}
		return out
	}
	v1 := []fd{{air, day1}, {air, day2}, {cola, day2}, {cola, day3}, {ledger.FundedTripbuddy, day1}, {ledger.FundedTripbuddy, day2}}
	if got := order(ledger.SponsorFirst); !reflect.DeepEqual(got, v1) {
		t.Errorf("v1 order = %v, want %v", got, v1)
	}
	// v2: oldest day first; on one day sponsors (by id) before TripBuddy.
	v2 := []fd{{air, day1}, {ledger.FundedTripbuddy, day1}, {air, day2}, {cola, day2}, {ledger.FundedTripbuddy, day2}, {cola, day3}}
	if got := order(ledger.OldestDayFirst); !reflect.DeepEqual(got, v2) {
		t.Errorf("v2 order = %v, want %v", got, v2)
	}
	if accts[0].Funder != ledger.FundedTripbuddy || accts[5].Funder != air {
		t.Error("Order must not reorder its input")
	}
	draws, err := ledger.OldestDayFirst.Spend(accts, 15, day3)
	if err != nil {
		t.Fatal(err)
	}
	want := []ledger.Draw{{Funder: air, LaoDay: day1, Amount: 10}, {Funder: ledger.FundedTripbuddy, LaoDay: day1, Amount: 5}}
	if !reflect.DeepEqual(draws, want) {
		t.Errorf("v2 draws = %+v, want %+v", draws, want)
	}
}

func TestSpendRuleLockedAndInsufficient(t *testing.T) {
	now := day3.Add(12 * time.Hour)
	later, earlier := now.Add(time.Hour), now.Add(-time.Hour)
	accts := []ledger.FunderBalance{
		{Funder: cola, LaoDay: day3, Balance: 30, SpendableAfter: &later}, // locked
		{Funder: ledger.FundedTripbuddy, LaoDay: day1, Balance: 40, SpendableAfter: &earlier},
		{Funder: ledger.FundedTripbuddy, LaoDay: day2, Balance: 0},
	}
	draws, err := ledger.SponsorFirst.Spend(accts, 40, now)
	if err != nil {
		t.Fatal(err)
	}
	if want := []ledger.Draw{{Funder: ledger.FundedTripbuddy, LaoDay: day1, Amount: 40}}; !reflect.DeepEqual(draws, want) {
		t.Errorf("locked points must be skipped: draws = %+v", draws)
	}
	if _, err := ledger.SponsorFirst.Spend(accts, 41, now); !errors.Is(err, ledger.ErrInsufficient) {
		t.Errorf("41 with 40 spendable (30 locked) = %v, want ErrInsufficient", err)
	}
	if _, err := ledger.SponsorFirst.Spend(accts, 70, later); err != nil {
		t.Errorf("at spendable_after the lock is over: %v", err)
	}
	for _, amt := range []int{0, -1} {
		if _, err := ledger.SponsorFirst.Spend(accts, amt, now); !errors.Is(err, ledger.ErrDrawAmount) {
			t.Errorf("Spend(%d) = %v, want ErrDrawAmount", amt, err)
		}
		if _, _, err := ledger.SponsorFirst.Take(accts, amt); !errors.Is(err, ledger.ErrDrawAmount) {
			t.Errorf("Take(%d) = %v, want ErrDrawAmount", amt, err)
		}
	}
	if _, err := ledger.RuleVersion(3).Spend(accts, 1, now); !errors.Is(err, ledger.ErrRuleVersion) {
		t.Errorf("version 3 = %v, want ErrRuleVersion", err)
	}
}

func TestTakeClampsAtZero(t *testing.T) {
	future := day3.AddDate(0, 0, 7)
	accts := []ledger.FunderBalance{
		{Funder: ledger.FundedTripbuddy, LaoDay: day1, Balance: 15},
		{Funder: cola, LaoDay: day2, Balance: 10, SpendableAfter: &future}, // locked points are taken too
	}
	draws, short, err := ledger.SponsorFirst.Take(accts, 40)
	if err != nil {
		t.Fatal(err)
	}
	want := []ledger.Draw{{Funder: cola, LaoDay: day2, Amount: 10}, {Funder: ledger.FundedTripbuddy, LaoDay: day1, Amount: 15}}
	if !reflect.DeepEqual(draws, want) || short != 15 {
		t.Errorf("Take(40) = %+v short %d, want %+v short 15", draws, short, want)
	}
	if draws, short, _ := ledger.SponsorFirst.Take(nil, 5); draws != nil || short != 5 {
		t.Errorf("Take from nothing = %+v short %d", draws, short)
	}
}

func TestPickSlice(t *testing.T) {
	home := ledger.HomeSlice("noy")
	if home != ledger.HomeSlice("noy") || home < 0 || home >= ledger.Slices {
		t.Fatalf("HomeSlice not stable or out of range: %d", home)
	}
	var b [ledger.Slices]int
	for i := range b {
		b[i] = 10
	}
	if s, err := ledger.PickSlice("noy", b, 10); err != nil || s != home {
		t.Errorf("full slices: got %d %v, want home %d", s, err, home)
	}
	// Home and the next are empty or short: skip to the one after.
	b[home], b[(home+1)%ledger.Slices] = 0, 5
	if s, err := ledger.PickSlice("noy", b, 10); err != nil || s != (home+2)%ledger.Slices {
		t.Errorf("skip: got %d %v, want %d", s, err, (home+2)%ledger.Slices)
	}
	// No single slice holds 11: hard stop, never split or below 0.
	if _, err := ledger.PickSlice("noy", b, 11); !errors.Is(err, ledger.ErrNoSlice) {
		t.Errorf("hard stop: got %v", err)
	}
	if _, err := ledger.PickSlice("noy", [ledger.Slices]int{}, 1); !errors.Is(err, ledger.ErrNoSlice) {
		t.Errorf("all empty: got %v", err)
	}
	if _, err := ledger.PickSlice("noy", b, 0); !errors.Is(err, ledger.ErrDrawAmount) {
		t.Errorf("zero amount: got %v", err)
	}
}

func TestTakeFirstPrefersTheFunder(t *testing.T) {
	accts := []ledger.FunderBalance{
		{Funder: cola, LaoDay: day1, Balance: 10},
		{Funder: ledger.FundedTripbuddy, LaoDay: day2, Balance: 5},
		{Funder: ledger.FundedTripbuddy, LaoDay: day1, Balance: 5},
	}
	draws, short, err := ledger.SponsorFirst.TakeFirst(ledger.FundedTripbuddy, time.Time{}, accts, 12)
	want := []ledger.Draw{{Funder: ledger.FundedTripbuddy, LaoDay: day1, Amount: 5}, {Funder: ledger.FundedTripbuddy, LaoDay: day2, Amount: 5}, {Funder: cola, LaoDay: day1, Amount: 2}}
	if err != nil || short != 0 || !reflect.DeepEqual(draws, want) {
		t.Fatalf("TakeFirst = %+v short %d err %v, want %+v", draws, short, err, want)
	}
	if _, short, _ := ledger.SponsorFirst.TakeFirst(cola, time.Time{}, accts, 25); short != 5 {
		t.Errorf("clamp: short %d, want 5", short)
	}
	// A take-back of the day-2 entry takes its own (funder, day) account first, then the funder's
	// other days, then the other funders.
	draws, _, _ = ledger.SponsorFirst.TakeFirst(ledger.FundedTripbuddy, day2, accts, 7)
	want = []ledger.Draw{{Funder: ledger.FundedTripbuddy, LaoDay: day2, Amount: 5}, {Funder: ledger.FundedTripbuddy, LaoDay: day1, Amount: 2}}
	if !reflect.DeepEqual(draws, want) {
		t.Errorf("TakeFirst day 2 = %+v, want %+v", draws, want)
	}
}
