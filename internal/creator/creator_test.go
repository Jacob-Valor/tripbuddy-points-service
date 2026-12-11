package creator_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
)

var (
	lao    = time.FixedZone("Asia/Vientiane", 7*60*60)
	launch = day("2026-12-17")
)

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

const validTarget = `{"month":"2026-12","met":true,"followers":240,"followers_target":100,"views_30d":3150,"views_target":1500}`

func data(founding, target string) string {
	return `{"user_id":"u_42","version":15,"payout_ready":true,` + founding + `,"target":` + target + `}`
}

const noFounding = `"founding_from":null,"founding_until":null`

func TestValidateAccepts(t *testing.T) {
	// 17:20Z on 31 Dec is 00:20 on 1 Jan in Vientiane: the snapshot applies from the 1st (req. 9).
	occurred := time.Date(2026, 12, 31, 17, 20, 0, 0, time.UTC)
	s, err := creator.Validate([]byte(data(noFounding, validTarget)), occurred, launch, lao)
	if err != nil {
		t.Fatal(err)
	}
	if s.UserID != "u_42" || s.Version != 15 || !s.PayoutReady || s.FoundingFrom != nil || !s.EffectiveOn.Equal(day("2027-01-01")) {
		t.Errorf("snapshot = %+v", s)
	}
	want := creator.Target{Month: day("2026-12-01"), Met: true, Followers: 240, FollowersTarget: 100, Views30d: 3150, ViewsTarget: 1500}
	if s.Target == nil || *s.Target != want {
		t.Errorf("target = %+v", s.Target)
	}
	f, err := creator.Validate([]byte(data(`"founding_from":"2026-12-17","founding_until":"2027-12-16"`, "null")), occurred, launch, lao)
	if err != nil || !f.FoundingFrom.Equal(launch) || !f.FoundingUntil.Equal(day("2027-12-16")) || f.Target != nil {
		t.Errorf("founding = %+v, %v", f, err)
	}
	// A target exactly on its numbers is met; a one-day window is allowed.
	edge := `{"month":"2026-11","met":true,"followers":100,"followers_target":100,"views_30d":1500,"views_target":1500}`
	if _, err := creator.Validate([]byte(data(`"founding_from":"2026-12-17","founding_until":"2026-12-17"`, edge)), occurred, launch, lao); err != nil {
		t.Errorf("edge: %v", err)
	}
}

func TestValidateRejects(t *testing.T) {
	occurred := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	tests := map[string]string{
		"not an object":         `[]`,
		"null data":             `null`,
		"missing user_id":       `{"version":1,"payout_ready":false,"founding_from":null,"founding_until":null,"target":null}`,
		"empty user_id":         `{"user_id":"","version":1,"payout_ready":false,"founding_from":null,"founding_until":null,"target":null}`,
		"long user_id":          `{"user_id":"` + strings.Repeat("u", 129) + `","version":1,"payout_ready":false,"founding_from":null,"founding_until":null,"target":null}`,
		"missing version":       `{"user_id":"u","payout_ready":false,"founding_from":null,"founding_until":null,"target":null}`,
		"zero version":          `{"user_id":"u","version":0,"payout_ready":false,"founding_from":null,"founding_until":null,"target":null}`,
		"fractional version":    `{"user_id":"u","version":1.5,"payout_ready":false,"founding_from":null,"founding_until":null,"target":null}`,
		"string version":        `{"user_id":"u","version":"1","payout_ready":false,"founding_from":null,"founding_until":null,"target":null}`,
		"null payout_ready":     `{"user_id":"u","version":1,"payout_ready":null,"founding_from":null,"founding_until":null,"target":null}`,
		"missing payout_ready":  `{"user_id":"u","version":1,"founding_from":null,"founding_until":null,"target":null}`,
		"missing founding":      `{"user_id":"u","version":1,"payout_ready":false,"target":null}`,
		"missing target":        data(noFounding, "")[:len(data(noFounding, ""))-len(`,"target":}`)] + `}`,
		"one founding date":     data(`"founding_from":"2026-12-17","founding_until":null`, "null"),
		"other founding date":   data(`"founding_from":null,"founding_until":"2027-12-16"`, "null"),
		"until before from":     data(`"founding_from":"2026-12-20","founding_until":"2026-12-19"`, "null"),
		"from before launch":    data(`"founding_from":"2026-12-16","founding_until":"2027-12-15"`, "null"),
		"bad date":              data(`"founding_from":"2026-02-30","founding_until":"2027-12-15"`, "null"),
		"datetime as date":      data(`"founding_from":"2026-12-17T00:00:00Z","founding_until":"2027-12-16"`, "null"),
		"target not object":     data(noFounding, `"met"`),
		"target missing met":    data(noFounding, `{"month":"2026-12","followers":240,"followers_target":100,"views_30d":3150,"views_target":1500}`),
		"bad month":             data(noFounding, `{"month":"2026-13","met":true,"followers":240,"followers_target":100,"views_30d":3150,"views_target":1500}`),
		"met disagrees":         data(noFounding, `{"month":"2026-12","met":false,"followers":240,"followers_target":100,"views_30d":3150,"views_target":1500}`),
		"not met says met":      data(noFounding, `{"month":"2026-12","met":true,"followers":99,"followers_target":100,"views_30d":3150,"views_target":1500}`),
		"followers floor":       data(noFounding, `{"month":"2026-12","met":true,"followers":240,"followers_target":99,"views_30d":3150,"views_target":1500}`),
		"views floor":           data(noFounding, `{"month":"2026-12","met":true,"followers":240,"followers_target":100,"views_30d":3150,"views_target":1499}`),
		"negative followers":    data(noFounding, `{"month":"2026-12","met":false,"followers":-1,"followers_target":100,"views_30d":3150,"views_target":1500}`),
		"negative views":        data(noFounding, `{"month":"2026-12","met":false,"followers":240,"followers_target":100,"views_30d":-1,"views_target":1500}`),
		"followers over int32":  data(noFounding, `{"month":"2026-12","met":true,"followers":2147483648,"followers_target":100,"views_30d":3150,"views_target":1500}`),
		"fractional followers":  data(noFounding, `{"month":"2026-12","met":true,"followers":240.5,"followers_target":100,"views_30d":3150,"views_target":1500}`),
		"string payout_ready":   `{"user_id":"u","version":1,"payout_ready":"true","founding_from":null,"founding_until":null,"target":null}`,
		"number user_id":        `{"user_id":42,"version":1,"payout_ready":false,"founding_from":null,"founding_until":null,"target":null}`,
		"target month as date":  data(noFounding, `{"month":"2026-12-01","met":true,"followers":240,"followers_target":100,"views_30d":3150,"views_target":1500}`),
		"founding not a string": data(`"founding_from":20261217,"founding_until":"2027-12-16"`, "null"),
	}
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := creator.Validate([]byte(raw), occurred, launch, lao)
			var bad *creator.Invalid
			if !errors.As(err, &bad) {
				t.Fatalf("err = %v, want *creator.Invalid (%s)", err, raw)
			}
		})
	}
}

func TestEligibleOn(t *testing.T) {
	founding := &creator.Snapshot{Version: 3, FoundingFrom: new(day("2026-12-17")), FoundingUntil: new(day("2027-12-16")),
		Target: &creator.Target{Met: false}}
	met := &creator.Snapshot{Version: 7, Target: &creator.Target{Met: true}}
	foundingAndMet := &creator.Snapshot{Version: 8, FoundingFrom: new(day("2026-12-17")), FoundingUntil: new(day("2027-12-16")),
		Target: &creator.Target{Met: true}}
	tests := []struct {
		name string
		s    *creator.Snapshot
		day  string
		want creator.Eligibility
	}{
		{"no snapshot", nil, "2026-12-20", creator.Eligibility{Basis: creator.BasisNone, Reason: creator.ReasonNotCreator}},
		{"never checked", &creator.Snapshot{Version: 1, PayoutReady: true}, "2026-12-20", creator.Eligibility{Basis: creator.BasisNone, Version: 1}},
		{"window first day", founding, "2026-12-17", creator.Eligibility{Eligible: true, Basis: creator.BasisFounding, Version: 3}},
		{"window last day", founding, "2027-12-16", creator.Eligibility{Eligible: true, Basis: creator.BasisFounding, Version: 3}},
		{"before window, target failed", founding, "2026-12-16", creator.Eligibility{Basis: creator.BasisNone, Version: 3}},
		{"after window, target failed", founding, "2027-12-17", creator.Eligibility{Basis: creator.BasisNone, Version: 3}},
		{"target met", met, "2027-01-01", creator.Eligibility{Eligible: true, Basis: creator.BasisTarget, Version: 7}},
		{"founding wins inside window", foundingAndMet, "2027-06-01", creator.Eligibility{Eligible: true, Basis: creator.BasisFounding, Version: 8}},
		{"target after window", foundingAndMet, "2027-12-17", creator.Eligibility{Eligible: true, Basis: creator.BasisTarget, Version: 8}},
		{"not payout ready still earns", &creator.Snapshot{Version: 2, PayoutReady: false, Target: &creator.Target{Met: true}}, "2027-01-01",
			creator.Eligibility{Eligible: true, Basis: creator.BasisTarget, Version: 2}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := creator.EligibleOn(tc.s, day(tc.day)); got != tc.want {
				t.Errorf("EligibleOn = %+v, want %+v", got, tc.want)
			}
		})
	}
	// A day given as a Lao midnight compares by its calendar date.
	if got := creator.EligibleOn(founding, time.Date(2026, 12, 17, 0, 0, 0, 0, lao)); !got.Eligible {
		t.Errorf("Lao midnight on the first day = %+v", got)
	}
}

func TestDeadline(t *testing.T) {
	tests := map[string]string{
		"2026-12-17": "2027-06-17",
		"2026-08-31": "2027-02-28", // clamped to the month's last day
		"2027-08-31": "2028-02-29", // leap year
		"2026-12-31": "2027-06-30",
		"2026-07-01": "2027-01-01", // across the year
	}
	for launchDay, want := range tests {
		got := creator.Deadline(day(launchDay), lao)
		w := day(want)
		if exp := time.Date(w.Year(), w.Month(), w.Day(), 0, 0, 0, 0, lao); !got.Equal(exp) || got.Location() != lao {
			t.Errorf("Deadline(%s) = %v, want %v", launchDay, got, exp)
		}
	}
}

// TestEligibilityVectors runs every contract vector through the real validation (launch day
// 2026-12-17, the planned value).
func TestEligibilityVectors(t *testing.T) {
	files, err := filepath.Glob("../../contracts/events/vectors/creator.eligibility_changed.*.json")
	if err != nil || len(files) < 4 {
		t.Fatalf("vectors: %v %v", files, err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f) //nolint:gosec // repo file from a fixed glob
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Expect string `json:"expect"`
			Event  struct {
				Type       string          `json:"type"`
				OccurredAt time.Time       `json:"occurred_at"`
				Data       json.RawMessage `json:"data"`
			} `json:"event"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		_, err = creator.Validate(v.Event.Data, v.Event.OccurredAt, launch, lao)
		got := "accepted"
		if err != nil {
			got = "VALIDATION_ERROR"
		}
		if got != v.Expect || v.Event.Type != "creator.eligibility_changed" {
			t.Errorf("%s: got %s (%v), want %s", filepath.Base(f), got, err, v.Expect)
		}
	}
}

type listRepo struct {
	f   creator.Filter
	day time.Time
}

func (r *listRepo) List(_ context.Context, f creator.Filter, day time.Time) ([]creator.Creator, error) {
	r.f, r.day = f, day
	return nil, nil
}

func (r *listRepo) Get(context.Context, string, time.Time) (creator.Creator, bool, error) {
	return creator.Creator{}, false, nil
}

func (r *listRepo) History(context.Context, string) ([]creator.Snapshot, error) { return nil, nil }

func TestStaffListFilterAndToday(t *testing.T) {
	// 17:30Z on 9 Dec is already 10 Dec in Vientiane.
	now := time.Date(2026, 12, 9, 17, 30, 0, 0, time.UTC)
	repo := &listRepo{}
	s := creator.NewStaff(repo, lao, func() time.Time { return now })
	today := s.Today()
	if !today.Equal(day("2026-12-10")) {
		t.Fatalf("Today = %v, want 2026-12-10", today)
	}
	for limit, want := range map[int]int{0: creator.DefaultListLimit, -3: creator.DefaultListLimit, 7: 7, 500: creator.MaxListLimit} {
		if _, err := s.List(context.Background(), creator.Filter{Basis: creator.BasisTarget, Limit: limit}, today); err != nil {
			t.Fatal(err)
		}
		if repo.f.Limit != want || repo.f.Basis != creator.BasisTarget || !repo.day.Equal(day("2026-12-10")) {
			t.Errorf("limit %d: repo got %+v on %v", limit, repo.f, repo.day)
		}
	}
	var bad *creator.Invalid
	if _, err := s.List(context.Background(), creator.Filter{Basis: "gold"}, today); !errors.As(err, &bad) {
		t.Errorf("unknown basis: err = %v", err)
	}
	if _, _, ok, err := s.Get(context.Background(), "u_none", today); ok || err != nil {
		t.Errorf("Get of no creator = %v %v", ok, err)
	}
}

// TestInForce: the highest version effective by the day, even when a lower version took effect
// later (a late event); none before the first.
func TestInForce(t *testing.T) {
	snaps := []creator.Snapshot{
		{Version: 1, EffectiveOn: day("2027-01-01")},
		{Version: 3, EffectiveOn: day("2027-01-10")},
		{Version: 2, EffectiveOn: day("2027-01-20")},
	}
	for d, want := range map[string]int64{"2026-12-31": 0, "2027-01-01": 1, "2027-01-09": 1, "2027-01-10": 3, "2027-01-25": 3} {
		var got int64
		if s := creator.InForce(snaps, day(d)); s != nil {
			got = s.Version
		}
		if got != want {
			t.Errorf("InForce(%s) = version %d, want %d", d, got, want)
		}
	}
}

// TestFoundingEveryDay: each day is decided by the snapshot in force on it; one day without the
// founding basis (a revoke later undone, a window starting after the first day) fails the range.
func TestFoundingEveryDay(t *testing.T) {
	window := func(v int64, effective string, founding bool) creator.Snapshot {
		s := creator.Snapshot{Version: v, EffectiveOn: day(effective)}
		if founding {
			s.FoundingFrom, s.FoundingUntil = new(day("2026-12-17")), new(day("2027-12-16"))
		}
		return s
	}
	invited := window(1, "2026-12-17", true)
	for _, c := range []struct {
		name  string
		snaps []creator.Snapshot
		want  bool
	}{
		{"founding all month", []creator.Snapshot{invited}, true},
		{"revoked on the 10th, restored on the 20th", []creator.Snapshot{invited, window(2, "2027-01-10", false), window(3, "2027-01-20", true)}, false},
		{"revoked after the month", []creator.Snapshot{invited, window(2, "2027-02-01", false)}, true},
		{"invited on the 5th", []creator.Snapshot{{Version: 1, EffectiveOn: day("2027-01-05"), FoundingFrom: new(day("2027-01-05")), FoundingUntil: new(day("2028-01-04"))}}, false},
		{"no snapshot", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := creator.FoundingEveryDay(c.snaps, day("2027-01-01"), day("2027-01-31")); got != c.want {
				t.Errorf("FoundingEveryDay = %v, want %v", got, c.want)
			}
		})
	}
}
