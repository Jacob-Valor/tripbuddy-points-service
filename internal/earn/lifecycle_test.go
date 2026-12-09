package earn_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

// DecideAge, Spec §3.3: points [13]+, sponsor games [18]+; the birthday itself counts; unknown is
// refused only when the setting says so.
func TestDecideAge(t *testing.T) {
	teen := earn.Age{Known: true, Turns13On: day("2026-11-23"), Turns18On: day("2031-11-23")}
	refuse := earn.Default
	refuse.RefuseUnknownAge = true
	tests := []struct {
		name   string
		s      earn.Settings
		age    earn.Age
		minAge int
		on     string
		want   string
	}{
		{"day before 13th birthday", earn.Default, teen, earn.AgePoints, "2026-11-22", earn.OutcomeUnderAge},
		{"13th birthday earns", earn.Default, teen, earn.AgePoints, "2026-11-23", ""},
		{"13 but sponsor game", earn.Default, teen, earn.AgeAdult, "2026-11-23", earn.OutcomeUnderAge},
		{"18th birthday plays sponsor games", earn.Default, teen, earn.AgeAdult, "2031-11-23", ""},
		{"16+ reward needs the 18th birthday", earn.Default, teen, 16, "2029-11-23", earn.OutcomeUnderAge},
		{"no minimum", earn.Default, teen, 0, "2026-11-22", earn.OutcomeUnderAge},
		{"unknown allowed by default", earn.Default, earn.Age{}, earn.AgePoints, "2026-11-23", ""},
		{"unknown refused by setting", refuse, earn.Age{}, earn.AgePoints, "2026-11-23", earn.OutcomeAgeUnknown},
		{"known ignores the unknown setting", refuse, teen, earn.AgePoints, "2026-11-23", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.s.DecideAge(tc.age, tc.minAge, day(tc.on))
			if err != nil || got != tc.want {
				t.Errorf("DecideAge = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	if _, err := earn.Default.DecideAge(teen, 21, day("2040-01-01")); !errors.Is(err, earn.ErrAgeUnsupported) {
		t.Errorf("min age 21: err = %v", err)
	}
}

// The bucket is fixed per user, inside 0..9999, and spreads users evenly enough for a split.
func TestTestGroupBucket(t *testing.T) {
	// Pinned: SHA-256("u_42"), first 8 bytes big-endian, mod 10,000. A change re-assigns users.
	if b := earn.TestGroupBucket("u_42"); b != 7348 {
		t.Fatalf("bucket(u_42) = %d, want 7348", b)
	}
	in := 0
	for i := range 10000 {
		b := earn.TestGroupBucket(fmt.Sprintf("u_%d", i))
		if b < 0 || b >= earn.TestGroupBuckets {
			t.Fatalf("bucket %d out of range", b)
		}
		if earn.InTestGroup(b, 5000) {
			in++
		}
	}
	if in < 4700 || in > 5300 {
		t.Errorf("50%% split put %d of 10000 in the test", in)
	}
}

// SplitBP, RM §8.1: standard is 50% until both groups hold 1,570, then 5%; small is 20% throughout.
func TestSplitBP(t *testing.T) {
	g := earn.Default.TestGroup
	tests := []struct {
		split            string
		inTest, inCtl, w int
	}{
		{earn.SplitStandard, 0, 0, 5000},
		{earn.SplitStandard, 1570, 1569, 5000},
		{earn.SplitStandard, 1569, 9000, 5000},
		{earn.SplitStandard, 1570, 1570, 500},
		{earn.SplitSmall, 0, 0, 2000},
		{earn.SplitSmall, 5000, 5000, 2000},
		{"other", 0, 0, 0},
	}
	for _, tc := range tests {
		if got := g.SplitBP(tc.split, tc.inTest, tc.inCtl); got != tc.w {
			t.Errorf("SplitBP(%s, %d, %d) = %d, want %d", tc.split, tc.inTest, tc.inCtl, got, tc.w)
		}
	}
	if earn.InTestGroup(500, 500) || !earn.InTestGroup(499, 500) {
		t.Error("InTestGroup: bucket < split is in")
	}
}

// A test user earns nothing for [90] days from assignment.
func TestWithheld(t *testing.T) {
	g := earn.Default.TestGroup
	at := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	if !g.Withheld(at, at.Add(90*24*time.Hour-time.Second)) || g.Withheld(at, at.Add(90*24*time.Hour)) {
		t.Error("withheld for exactly 90 days")
	}
}
