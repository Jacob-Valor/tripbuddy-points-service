package ledger

import (
	"errors"
	"hash/fnv"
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
