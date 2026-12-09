package ledger

import (
	"errors"
	"hash/fnv"
	"slices"
)

// Slices is how many slices a busy account (budget, end, busy sponsor) is split into, so writes of
// different users rarely wait on one row.
const Slices = 16

// ErrNoSlice: no slice holds the amount; the account stops at 0 (hard stop), it never borrows from
// several slices or goes below 0.
var ErrNoSlice = errors.New("no slice holds the amount (hard stop at 0)")

// HomeSlice is the slice a key (user id, or user id plus a sequence) starts from: FNV-1a mod 16.
func HomeSlice(key string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return int(h.Sum32() % Slices)
}

// PickSlice picks the slice that pays amount: the first one from key's home slice, going round,
// that holds at least amount. Empty or short slices are skipped; when none holds it the debit is
// refused with ErrNoSlice.
func PickSlice(key string, balances [Slices]int, amount int) (int, error) {
	if amount <= 0 {
		return 0, ErrDrawAmount
	}
	home := HomeSlice(key)
	for i := range Slices {
		s := (home + i) % Slices
		if balances[s] >= amount {
			return s, nil
		}
	}
	return 0, ErrNoSlice
}

// ErrSlicesShort: the slices of an account hold less than a staff move takes from it; the move is
// refused (an account never goes below 0).
var ErrSlicesShort = errors.New("the account's slices hold less than the amount (hard stop at 0)")

// Spread is how an approved credit lands on an account's slices: evenly, the remainder one point
// each on the lowest slices (migration 00025 spreads the old balances the same way).
func Spread(amount int) [Slices]int {
	var out [Slices]int
	for s := range Slices {
		out[s] = amount / Slices
		if s < amount%Slices {
			out[s]++
		}
	}
	return out
}

// TakeSlices is how a staff move (refund, top-up, reclass) takes amount out of an account: the
// fullest slices first, levelling them down (the lowest slices give the last odd points), each
// clamped at what it holds, so the slices stay even for the earns that draw one slice each. Less
// than amount in all slices: ErrSlicesShort.
func TakeSlices(balances [Slices]int, amount int) ([Slices]int, error) {
	var take [Slices]int
	if amount <= 0 {
		return take, ErrDrawAmount
	}
	above := func(level int) int { // points above level in all slices
		n := 0
		for _, b := range balances {
			n += max(b-level, 0)
		}
		return n
	}
	if above(0) < amount {
		return take, ErrSlicesShort
	}
	// The highest level the slices can be cut down to and still give amount.
	lo, hi := 0, slices.Max(balances[:])
	for lo < hi {
		if mid := (lo + hi + 1) / 2; above(mid) >= amount {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	// Cut every slice to lo+1, then one more point from the slices at lo+1, lowest slice first.
	left := amount - above(lo+1)
	for s, b := range balances {
		take[s] = max(b-lo-1, 0)
		if left > 0 && b > lo {
			take[s]++
			left--
		}
	}
	return take, nil
}

// TakeEnd is how a move out of an end account (a refunded spend, a lifted take-back) leaves its
// slices (intent 0036): all of it from the user's home slice when that slice holds it, else the
// fullest slices first (TakeSlices), clamped at what all slices hold. missing is the part no slice
// holds (points that reached the end before the shadow): recorded as a gap, never a slice below 0.
func TakeEnd(balances [Slices]int, home, need int) (take [Slices]int, missing int) {
	if need <= 0 {
		return take, 0
	}
	if balances[home] >= need {
		take[home] = need
		return take, 0
	}
	held := 0
	for _, b := range balances {
		held += max(b, 0)
	}
	got := min(need, held)
	if got > 0 {
		take, _ = TakeSlices(balances, got) // got ≤ held: never ErrSlicesShort
	}
	return take, need - got
}
