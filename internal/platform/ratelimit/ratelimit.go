// Package ratelimit is an in-memory token bucket per key (GCRA: one time per key, no floats).
// Buckets live in this process only: with N replicas a key gets up to N times its Rule.
package ratelimit

import (
	"fmt"
	"sync"
	"time"
)

// Rule is a sustained rate and a bucket size.
type Rule struct {
	PerMinute int // tokens added per minute
	Burst     int // bucket size: requests a full bucket allows at once
}

// Limiter keeps, per key, the time its bucket is full again. A key whose bucket is full is the same
// as an unknown key, so the periodic sweep drops it; the map holds only keys seen in the last two
// refill periods.
type Limiter struct {
	interval  time.Duration // one token
	tolerance time.Duration // Burst-1 tokens: how far ahead of now a full time may be and still allow
	now       func() time.Time

	mu        sync.Mutex
	full      map[string]time.Time
	nextSweep time.Time
}

// New panics on a rule below 1 per minute or a burst below 1; config refuses them first.
func New(r Rule, now func() time.Time) *Limiter {
	if r.PerMinute < 1 || r.Burst < 1 {
		panic(fmt.Sprintf("ratelimit: rule %+v needs PerMinute and Burst of at least 1", r))
	}
	interval := time.Minute / time.Duration(r.PerMinute)
	return &Limiter{
		interval:  interval,
		tolerance: interval * time.Duration(r.Burst-1),
		now:       now,
		full:      map[string]time.Time{},
	}
}

// Allow takes one token from key's bucket. When it is empty it answers false and how long until the
// next token.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	full := l.full[key]
	if full.Before(now) {
		full = now
	}
	if wait := full.Sub(now) - l.tolerance; wait > 0 {
		return false, wait
	}
	l.full[key] = full.Add(l.interval)
	return true, 0
}

// sweep drops full buckets once per refill period (interval × Burst, the longest a used bucket
// stays below full), so it costs one pass over the map per period.
func (l *Limiter) sweep(now time.Time) {
	if now.Before(l.nextSweep) {
		return
	}
	for k, full := range l.full {
		if !full.After(now) {
			delete(l.full, k)
		}
	}
	l.nextSweep = now.Add(l.tolerance + l.interval)
}
