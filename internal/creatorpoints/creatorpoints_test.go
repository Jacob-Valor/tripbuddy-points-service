package creatorpoints

import (
	"testing"
	"time"
)

func TestPeriods(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC) // a Monday
	cases := []struct {
		rng             string
		from, to        string
		prevFrom, label string
	}{
		{"7d", "2026-11-17", "2026-11-24", "2026-11-10", "Nov 10–Nov 16"},
		{"", "2026-11-17", "2026-11-24", "2026-11-10", "Nov 10–Nov 16"},
		{"month", "2026-11-01", "2026-11-24", "2026-10-01", "Oct"},
	}
	for _, c := range cases {
		cur, prev, label, err := periods(c.rng, now)
		if err != nil || prev == nil {
			t.Fatalf("%q: %v %v", c.rng, err, prev)
		}
		if got := cur.from.Format(time.DateOnly) + " " + cur.to.Format(time.DateOnly) + " " + prev.from.Format(time.DateOnly); got != c.from+" "+c.to+" "+c.prevFrom {
			t.Errorf("%q: windows %s", c.rng, got)
		}
		if label != c.label {
			t.Errorf("%q: label %q, want %q", c.rng, label, c.label)
		}
	}
	if _, prev, _, err := periods("all", now); err != nil || prev != nil {
		t.Errorf("all: prev %v err %v, want no previous period", prev, err)
	}
	if _, _, _, err := periods("year", now); err == nil {
		t.Error("an unknown range must be refused")
	}
}

func TestChangePctAndRatio(t *testing.T) {
	if changePct(5, 0) != nil {
		t.Error("no previous value must give no percentage")
	}
	if v := changePct(116, 100); v == nil || *v != 16 {
		t.Errorf("changePct(116,100) = %v, want 16", v)
	}
	if v := changePct(0, 100); v == nil || *v != -100 {
		t.Errorf("changePct(0,100) = %v, want -100", v)
	}
	for _, c := range []struct {
		clicks, views int64
		want          float64
	}{{0, 0, 0}, {1, 3, 0.3333}, {9, 3, 1}} {
		if got := ratio(c.clicks, c.views); got != c.want {
			t.Errorf("ratio(%d,%d) = %v, want %v", c.clicks, c.views, got, c.want)
		}
	}
}
