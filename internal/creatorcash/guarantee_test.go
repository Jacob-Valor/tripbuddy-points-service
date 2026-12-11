package creatorcash_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
)

// window is a founding window in force on the month's last day, founding on every day of it.
func window(from, until string) creatorcash.Founding {
	f, u := day(from), day(until)
	return creatorcash.Founding{From: &f, Until: &u, EveryDay: true}
}

func months(vs ...string) []string { return vs }

func TestGuaranteeMonthsOf(t *testing.T) {
	for _, c := range []struct {
		name, from, until string
		want              []string
	}{
		{"invited by the launch: the half December does not count", "2026-12-17", "2027-12-16",
			months("2027-01", "2027-02", "2027-03", "2027-04", "2027-05", "2027-06")},
		{"from the first of a month", "2027-01-01", "2027-12-31", months("2027-01", "2027-02", "2027-03", "2027-04", "2027-05", "2027-06")},
		{"a window ending a day short of a month", "2027-01-01", "2027-03-30", months("2027-01", "2027-02")},
		{"a window ending on a month's last day", "2027-01-02", "2027-02-28", months("2027-02")},
		{"no full month", "2027-01-15", "2027-02-10", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, m := range creatorcash.GuaranteeMonthsOf(day(c.from), day(c.until)) {
				got = append(got, m.Format("2006-01"))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("months = %v, want %v", got, c.want)
			}
		})
	}
}

func TestIsGuaranteeMonth(t *testing.T) {
	invited := window("2026-12-17", "2027-12-16")
	for _, c := range []struct {
		name  string
		f     creatorcash.Founding
		month string
		want  bool
	}{
		{"a month of the first six", invited, "2027-06-01", true},
		{"the seventh full month", invited, "2027-07-01", false},
		{"the half launch month", invited, "2026-12-01", false},
		{"no window in force on the last day", creatorcash.Founding{}, "2027-01-01", false},
		{"a second window counts its own first six", window("2027-03-01", "2028-02-29"), "2027-08-01", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.f.IsGuaranteeMonth(day(c.month)); got != c.want {
				t.Errorf("IsGuaranteeMonth = %v, want %v", got, c.want)
			}
		})
	}
}

// TestDecideGuarantee (req. 6): the first outcome that applies wins; top-up = 150,000 − earned.
func TestDecideGuarantee(t *testing.T) {
	jan := day("2027-01-01")
	good := creatorcash.GuaranteeFacts{SwitchOn: true, Founding: window("2026-12-17", "2027-12-16"), Posts: 8, EarnedLAK: 100_000}
	with := func(mod func(*creatorcash.GuaranteeFacts)) creatorcash.GuaranteeFacts {
		f := good
		mod(&f)
		return f
	}
	for _, c := range []struct {
		name    string
		facts   creatorcash.GuaranteeFacts
		outcome string
		topup   int64
	}{
		{"switch off wins over everything", with(func(f *creatorcash.GuaranteeFacts) { f.SwitchOn, f.Banned, f.Posts = false, true, 0 }), creatorcash.GuaranteeOff, 0},
		{"banned when computed", with(func(f *creatorcash.GuaranteeFacts) { f.Banned, f.Posts = true, 0 }), creatorcash.GuaranteeNotEligible, 0},
		{"a day of the month not founding", with(func(f *creatorcash.GuaranteeFacts) { f.Founding.EveryDay, f.Posts = false, 0 }), creatorcash.GuaranteeNotEligible, 0},
		{"seven posts", with(func(f *creatorcash.GuaranteeFacts) { f.Posts, f.EarnedLAK = 7, 200_000 }), creatorcash.GuaranteeTooFewPosts, 0},
		{"earned exactly the guarantee", with(func(f *creatorcash.GuaranteeFacts) { f.EarnedLAK = 150_000 }), creatorcash.GuaranteeEarnedEnough, 0},
		{"earned one short", with(func(f *creatorcash.GuaranteeFacts) { f.EarnedLAK = 149_999 }), creatorcash.GuaranteePending, 1},
		{"eight posts, 100,000 earned", good, creatorcash.GuaranteePending, 50_000},
		{"nothing earned", with(func(f *creatorcash.GuaranteeFacts) { f.EarnedLAK = 0 }), creatorcash.GuaranteePending, 150_000},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := creatorcash.DecideGuarantee("noy", jan, c.facts)
			if l.Outcome != c.outcome || l.TopupLAK != c.topup || l.GuaranteeLAK != 150_000 || l.Posts != c.facts.Posts || l.EarnedLAK != c.facts.EarnedLAK {
				t.Errorf("line = %+v, want %s with top-up %d", l, c.outcome, c.topup)
			}
		})
	}
}

// fakeGuarantee is the job's store: per creator its creators row and founding facts.
type fakeGuarantee struct {
	closed    bool
	off       bool
	users     []string
	noRow     map[string]bool
	founding  map[string]creatorcash.Founding
	lines     map[string]creatorcash.GuaranteeLine
	upTo      time.Time
	failUser  string
	lockOrder []string
}

func (f *fakeGuarantee) MonthClosed(context.Context, time.Time) (bool, error) { return f.closed, nil }
func (f *fakeGuarantee) FoundingCandidates(_ context.Context, upTo time.Time) ([]string, error) {
	f.upTo = upTo
	return f.users, nil
}
func (f *fakeGuarantee) InGuaranteeTx(_ context.Context, fn func(creatorcash.GuaranteeTx) error) error {
	return fn(f)
}
func (f *fakeGuarantee) Off(context.Context, ...string) ([]string, error) {
	if f.off {
		return []string{creatorcash.GuaranteeSwitchKey}, nil
	}
	return nil, nil
}
func (f *fakeGuarantee) LockCreator(_ context.Context, u string) (bool, error) {
	f.lockOrder = append(f.lockOrder, u)
	return !f.noRow[u], nil
}
func (f *fakeGuarantee) Founding(_ context.Context, u string, _ time.Time) (creatorcash.Founding, error) {
	return f.founding[u], nil
}
func (f *fakeGuarantee) UserBanned(context.Context, string) (bool, error) { return false, nil }
func (f *fakeGuarantee) EligiblePosts(context.Context, string, time.Time) (int64, error) {
	return 8, nil
}
func (f *fakeGuarantee) Earned(_ context.Context, u string, _ time.Time) (int64, error) {
	if u == f.failUser {
		return 0, errors.New("connection reset")
	}
	return 90_000, nil
}
func (f *fakeGuarantee) InsertGuaranteeLine(_ context.Context, l creatorcash.GuaranteeLine) (bool, error) {
	if _, ok := f.lines[l.UserID]; ok {
		return false, nil
	}
	f.lines[l.UserID] = l
	return true, nil
}

// TestComputeGuarantee: refused before the close and before the launch; a creator with no creators
// row or no guarantee month gets no line; a re-run writes nothing new; a failure stops the run.
func TestComputeGuarantee(t *testing.T) {
	ctx := context.Background()
	jan, launch, now := day("2027-01-01"), day("2026-12-17"), time.Date(2027, 2, 14, 20, 0, 0, 0, time.UTC)
	invited := window("2026-12-17", "2027-12-16")
	f := &fakeGuarantee{closed: true, users: []string{"a", "b", "c"}, noRow: map[string]bool{"b": true},
		founding: map[string]creatorcash.Founding{"a": invited, "b": invited, "c": window("2027-01-05", "2028-01-04")},
		lines:    map[string]creatorcash.GuaranteeLine{}}

	f.closed = false
	if _, err := creatorcash.ComputeGuarantee(ctx, f, f, jan, launch, now); !errors.Is(err, creatorcash.ErrMonthNotClosed) || len(f.lines) != 0 {
		t.Fatalf("not closed: %v, %d lines", err, len(f.lines))
	}
	f.closed = true
	if _, err := creatorcash.ComputeGuarantee(ctx, f, f, day("2026-11-01"), launch, now); !errors.Is(err, creatorcash.ErrBeforeLaunch) || len(f.lines) != 0 {
		t.Fatalf("before launch: %v, %d lines", err, len(f.lines))
	}

	run, err := creatorcash.ComputeGuarantee(ctx, f, f, jan, launch, now)
	if err != nil || !run.SwitchOn || run.Written[creatorcash.GuaranteePending] != 1 || run.Existing != 0 || len(f.lines) != 1 {
		t.Fatalf("run = %+v %v, lines %v", run, err, f.lines)
	}
	if l := f.lines["a"]; l.TopupLAK != 60_000 || !l.CreatedAt.Equal(now) || !l.Month.Equal(jan) {
		t.Errorf("line a = %+v", l)
	}
	if !f.upTo.Equal(day("2027-01-31")) || !slices.Equal(f.lockOrder, []string{"a", "b", "c"}) {
		t.Errorf("candidates up to %v, locks %v", f.upTo, f.lockOrder)
	}
	f.off = true
	if run, err = creatorcash.ComputeGuarantee(ctx, f, f, jan, launch, now); err != nil || run.Existing != 1 || len(run.Written) != 0 || run.SwitchOn {
		t.Errorf("re-run = %+v %v", run, err)
	}
	f.failUser = "a"
	f.lines = map[string]creatorcash.GuaranteeLine{}
	if _, err := creatorcash.ComputeGuarantee(ctx, f, f, jan, launch, now); err == nil || len(f.lines) != 0 {
		t.Errorf("failure: %v, %d lines", err, len(f.lines))
	}
}
