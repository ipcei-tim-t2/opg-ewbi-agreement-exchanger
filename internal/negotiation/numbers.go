package negotiation

import (
	"math"
	"math/big"
)

// numericRational converts supported CEL numeric literals to rationals for comparison.
// A float retains the exact value of its existing float64 representation.
func numericRational(value any) (*big.Rat, bool) {
	switch n := value.(type) {
	case int64:
		return new(big.Rat).SetInt64(n), true
	case uint64:
		return new(big.Rat).SetInt(new(big.Int).SetUint64(n)), true
	case float64:
		if !math.IsNaN(n) && !math.IsInf(n, 0) {
			return new(big.Rat).SetFloat64(n), true
		}
	}
	return nil, false
}
