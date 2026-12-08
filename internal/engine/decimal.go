// Package engine is the ruleset engine (design.md section 2.2): a pure
// component that turns a ruleset definition, declared content, inputs and
// adjustments into a result with an explanation. No clock, storage or network.
//
// This file is the arithmetic every building block is built on (10.3): exact
// decimals, with rounding only where a definition asks for it and only in the
// mode it names.
package engine

import (
	"fmt"
	"math/big"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// Rounding modes a definition may name. "Up" and "down" are away from and
// toward zero; the half modes break an exact half the same way, half-even to
// the even neighbour. Scores are never negative, so for them half-up is the
// familiar school rounding.
const (
	ModeHalfUp   = "half-up"
	ModeHalfEven = "half-even"
	ModeHalfDown = "half-down"
	ModeDown     = "down"
	ModeUp       = "up"
)

// Modes lists every rounding mode the engine implements.
var Modes = []string{ModeHalfUp, ModeHalfEven, ModeHalfDown, ModeDown, ModeUp}

// Round rounds d to r.Places decimal places in r.Mode. The mode must be one of
// Modes; definitions are validated before they reach the engine, so an unknown
// mode is a programming error and panics.
func Round(d decimal.Decimal, r ruleset.Rounding) decimal.Decimal {
	return Divide(d, decimal.NewFromInt(1), r)
}

// Divide returns a/b rounded to r.Places in r.Mode, computed exactly: the
// quotient is never held at an intermediate precision, so no double rounding
// can occur. It panics if b is zero.
func Divide(a, b decimal.Decimal, r ruleset.Rounding) decimal.Decimal {
	if b.IsZero() {
		panic("engine: division by zero")
	}
	if r.Places < 0 {
		panic(fmt.Sprintf("engine: negative rounding places %d", r.Places))
	}
	// a/b = (A·10^ea) / (B·10^eb). Scale so that the integer quotient is the
	// result in units of 10^-places, then round that integer.
	num := new(big.Int).Set(a.Coefficient())
	den := new(big.Int).Set(b.Coefficient())
	numExp := int(a.Exponent()) + r.Places
	denExp := int(b.Exponent())
	shift := min(numExp, denExp)
	num.Mul(num, pow10(numExp-shift))
	den.Mul(den, pow10(denExp-shift))

	negative := (num.Sign() < 0) != (den.Sign() < 0)
	num.Abs(num)
	den.Abs(den)

	q, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	// cmp says whether the discarded part is below (-1), exactly (0) or above
	// (+1) one half of a unit.
	cmp := new(big.Int).Lsh(rem, 1).Cmp(den)
	var up bool
	switch r.Mode {
	case ModeDown:
		up = false
	case ModeUp:
		up = rem.Sign() != 0
	case ModeHalfUp:
		up = cmp >= 0
	case ModeHalfDown:
		up = cmp > 0
	case ModeHalfEven:
		up = cmp > 0 || (cmp == 0 && q.Bit(0) == 1)
	default:
		panic(fmt.Sprintf("engine: unknown rounding mode %q", r.Mode))
	}
	if up {
		q.Add(q, big.NewInt(1))
	}
	if negative {
		q.Neg(q)
	}
	return decimal.NewFromBigInt(q, -int32(r.Places))
}

// Sum adds the values exactly.
func Sum(values []decimal.Decimal) decimal.Decimal {
	total := decimal.Zero
	for _, v := range values {
		total = total.Add(v)
	}
	return total
}

// Mean is the exact mean of the values rounded in r. It panics on an empty
// list; callers decide what no values mean.
func Mean(values []decimal.Decimal, r ruleset.Rounding) decimal.Decimal {
	if len(values) == 0 {
		panic("engine: mean of no values")
	}
	return Divide(Sum(values), decimal.NewFromInt(int64(len(values))), r)
}

// OnIncrement reports whether v is a whole number of increments. A score of
// 8.55 is on an increment of 0.05; 8.52 is not (7.1).
func OnIncrement(v, increment decimal.Decimal) bool {
	if increment.Sign() <= 0 {
		return false
	}
	return v.Mod(increment).IsZero()
}

// InRange reports whether lo <= v <= hi.
func InRange(v, lo, hi decimal.Decimal) bool {
	return v.Cmp(lo) >= 0 && v.Cmp(hi) <= 0
}

var ten = big.NewInt(10)

func pow10(n int) *big.Int {
	return new(big.Int).Exp(ten, big.NewInt(int64(n)), nil)
}
