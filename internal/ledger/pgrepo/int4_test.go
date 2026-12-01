package pgrepo

import (
	"math"
	"testing"
)

// The ledger's amounts and page sizes are int4 columns: a value outside int32 must be refused,
// never wrapped into a different (possibly negative) amount.
func TestInt4RefusesWhatTheColumnCannotHold(t *testing.T) {
	for _, v := range []int{math.MaxInt32, math.MinInt32, 0, -2000} {
		got, err := int4(v)
		if err != nil || int(got) != v {
			t.Errorf("int4(%d) = %d, %v", v, got, err)
		}
	}
	for _, v := range []int{math.MaxInt32 + 1, math.MinInt32 - 1, 1 << 40} {
		if got, err := int4(v); err == nil {
			t.Errorf("int4(%d) = %d, want an error", v, got)
		}
	}
}
