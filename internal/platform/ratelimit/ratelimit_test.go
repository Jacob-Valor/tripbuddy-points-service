package ratelimit

import (
	"strconv"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newClock() *clock { return &clock{t: time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC)} }

func allowN(t *testing.T, l *Limiter, key string, n int) {
	t.Helper()
	for i := range n {
		if ok, _ := l.Allow(key); !ok {
			t.Fatalf("%s: request %d refused", key, i+1)
		}
	}
}

func refused(t *testing.T, l *Limiter, key string, wantWait time.Duration) {
	t.Helper()
	if ok, wait := l.Allow(key); ok || wait != wantWait {
		t.Fatalf("%s: allowed %v, wait %v; want refused, wait %v", key, ok, wait, wantWait)
	}
}

// 10 per minute, burst 5: five at once, then one token every 6 s, never more than five banked.
func TestBurstThenRefill(t *testing.T) {
	c := newClock()
	l := New(Rule{PerMinute: 10, Burst: 5}, c.now)
	allowN(t, l, "a", 5)
	refused(t, l, "a", 6*time.Second)

	c.t = c.t.Add(4 * time.Second)
	refused(t, l, "a", 2*time.Second)
	c.t = c.t.Add(2 * time.Second)
	allowN(t, l, "a", 1)
	refused(t, l, "a", 6*time.Second)

	c.t = c.t.Add(time.Hour)
	allowN(t, l, "a", 5)
	refused(t, l, "a", 6*time.Second)
}

// A refused request takes no token: retrying while empty does not push the next token back.
func TestRefusalCostsNothing(t *testing.T) {
	c := newClock()
	l := New(Rule{PerMinute: 60, Burst: 1}, c.now)
	allowN(t, l, "a", 1)
	for range 10 {
		refused(t, l, "a", time.Second)
	}
	c.t = c.t.Add(time.Second)
	allowN(t, l, "a", 1)
}

func TestKeysAreIndependent(t *testing.T) {
	c := newClock()
	l := New(Rule{PerMinute: 10, Burst: 2}, c.now)
	allowN(t, l, "a", 2)
	refused(t, l, "a", 6*time.Second)
	allowN(t, l, "b", 2)
}

// Keys idle for a full refill are dropped; a key still below full keeps its state.
func TestIdleKeysAreEvicted(t *testing.T) {
	c := newClock()
	l := New(Rule{PerMinute: 10, Burst: 5}, c.now) // refill period 30 s
	for i := range 1000 {
		allowN(t, l, "idle-"+strconv.Itoa(i), 1)
	}
	allowN(t, l, "busy", 5)
	if len(l.full) != 1001 {
		t.Fatalf("map = %d keys, want 1001", len(l.full))
	}

	c.t = c.t.Add(30 * time.Second)
	allowN(t, l, "busy", 5) // refilled to five, spent again
	if len(l.full) != 1 {
		t.Fatalf("after a refill period: %d keys, want 1 (busy)", len(l.full))
	}
	refused(t, l, "busy", 6*time.Second)

	c.t = c.t.Add(time.Hour)
	allowN(t, l, "other", 1)
	if _, ok := l.full["busy"]; ok || len(l.full) != 1 {
		t.Errorf("after an idle hour: %v", l.full)
	}
}

func TestNewRefusesEmptyRule(t *testing.T) {
	for _, r := range []Rule{{PerMinute: 0, Burst: 1}, {PerMinute: 1, Burst: 0}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%+v accepted", r)
				}
			}()
			New(r, time.Now)
		}()
	}
}
