package report_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
)

// TestFarmingRows: D.8's filter (≥ 4 redemptions, ≥ 50% at one vendor), its order and the share.
func TestFarmingRows(t *testing.T) {
	p := func(user, vendor string, n, total int64) report.FarmingPair {
		return report.FarmingPair{UserID: user, VendorID: vendor, Redemptions: n, UserRedemptions: total}
	}
	tests := []struct {
		name  string
		pairs []report.FarmingPair
		want  string // user/vendor/share‰ per row
	}{
		{"3 redemptions are too few", []report.FarmingPair{p("u", "v", 3, 3)}, "[]"},
		{"4 at one vendor", []report.FarmingPair{p("u", "v", 4, 4)}, "[u/v/1000]"},
		{"exactly 50% is listed", []report.FarmingPair{p("u", "v", 2, 4)}, "[u/v/500]"},
		{"under 50% is not", []report.FarmingPair{p("u", "v", 2, 5)}, "[]"},
		{"two vendors at 50% each", []report.FarmingPair{p("u", "b", 4, 8), p("u", "a", 4, 8)}, "[u/a/500 u/b/500]"},
		{"two thirds rounds half up", []report.FarmingPair{p("u", "v", 4, 6)}, "[u/v/667]"},
		{"order: share, then redemptions", []report.FarmingPair{p("u1", "v", 3, 5), p("u2", "v", 4, 4), p("u3", "v", 6, 10), p("u4", "v", 4, 6)},
			"[u2/v/1000 u4/v/667 u3/v/600 u1/v/600]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := []string{}
			for _, r := range report.FarmingRows(tt.pairs, report.FarmingDefault) {
				got = append(got, fmt.Sprintf("%s/%s/%d", r.UserID, r.VendorID, r.SharePermille))
			}
			if s := fmt.Sprint(got); s != tt.want {
				t.Errorf("rows = %s, want %s", s, tt.want)
			}
		})
	}
}

type farmingStore struct {
	from, to time.Time
	pairs    []report.FarmingPair
	links    []report.LinkedAccount
	asked    []string
	err      error
}

func (s *farmingStore) FarmingPairs(_ context.Context, from, to time.Time, _, _ int64) ([]report.FarmingPair, error) {
	s.from, s.to = from, to
	return s.pairs, s.err
}

func (s *farmingStore) LinkedAccounts(_ context.Context, users []string) ([]report.LinkedAccount, error) {
	s.asked = users
	return s.links, nil
}

func TestLatestMonday(t *testing.T) {
	for at, want := range map[time.Time]string{
		time.Date(2026, 11, 22, 16, 59, 0, 0, time.UTC): "2026-11-16", // Sunday 23:59 Lao
		time.Date(2026, 11, 22, 17, 0, 0, 0, time.UTC):  "2026-11-23", // Monday 00:00 Lao
		time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC):  "2026-11-23", // Sunday 19:00 Lao
	} {
		if got := report.LatestMonday(at).Format(time.DateOnly); got != want {
			t.Errorf("LatestMonday(%v) = %s, want %s", at, got, want)
		}
	}
}

func TestFarmingWeek(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 24, 3, 0, 0, 0, time.UTC) // Tuesday 10:00 Lao
	st := &farmingStore{
		pairs: []report.FarmingPair{
			{UserID: "u-1", VendorID: "v-cafe", Redemptions: 4, UserRedemptions: 4},
			{UserID: "u-2", VendorID: "v-cafe", Redemptions: 3, UserRedemptions: 5},
		},
		links: []report.LinkedAccount{
			{UserID: "u-1", LinkedUserID: "u-b", SamePhone: true},
			{UserID: "u-1", LinkedUserID: "u-a", SameDevice: true, StaffVendors: []string{"v-other"}},
			{UserID: "u-1", LinkedUserID: "u-z", SameDevice: true, StaffVendors: []string{"v-cafe"}},
		},
	}
	set := report.FarmingDefault
	set.MaxLinked = 2
	f := report.NewFarming(st, set, func() time.Time { return now })

	rep, err := f.Week(ctx, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	// Monday 23 Nov starts at 22 Nov 17:00 UTC; the window is the 60 Lao days before it.
	if rep.Week.Format(time.DateOnly) != "2026-11-23" || !st.to.Equal(time.Date(2026, 11, 22, 17, 0, 0, 0, time.UTC)) ||
		!st.from.Equal(time.Date(2026, 9, 23, 17, 0, 0, 0, time.UTC)) || !rep.From.Equal(st.from) || !rep.To.Equal(st.to) {
		t.Fatalf("week %v window %v–%v", rep.Week, st.from, st.to)
	}
	if fmt.Sprint(st.asked) != "[u-1 u-2]" || len(rep.Rows) != 2 {
		t.Fatalf("asked %v rows %+v", st.asked, rep.Rows)
	}
	// The vendor's own staff first, then by id; capped at MaxLinked, total kept.
	r := rep.Rows[0]
	if r.UserID != "u-1" || r.LinkedTotal != 3 || len(r.Linked) != 2 || r.Linked[0].UserID != "u-z" || !r.Linked[0].VendorStaff ||
		r.Linked[1].UserID != "u-a" || r.Linked[1].VendorStaff || !r.Linked[1].SameDevice {
		t.Errorf("u-1 links %+v", r)
	}
	if r := rep.Rows[1]; r.UserID != "u-2" || r.LinkedTotal != 0 || r.Linked == nil {
		t.Errorf("u-2 %+v", r)
	}

	// An explicit Monday, today's Monday, a future one, and not a Monday.
	if _, err := f.Week(ctx, time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Errorf("past Monday: %v", err)
	}
	var e *apperr.Error
	if _, err := f.Week(ctx, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)); !errors.As(err, &e) || e.Code != "WEEK_NOT_STARTED" {
		t.Errorf("next Monday: %v", err)
	}
	if _, err := f.Week(ctx, time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)); !errors.As(err, &e) || e.Kind != apperr.Invalid {
		t.Errorf("a Tuesday: %v", err)
	}
	// Nobody listed: no linked-accounts query.
	st.pairs, st.asked = nil, nil
	if rep, err := f.Week(ctx, time.Time{}); err != nil || len(rep.Rows) != 0 || st.asked != nil {
		t.Errorf("empty: %+v %v %v", rep, err, st.asked)
	}
	st.err = errors.New("db down")
	if _, err := f.Week(ctx, time.Time{}); err == nil {
		t.Error("store error not returned")
	}
}
