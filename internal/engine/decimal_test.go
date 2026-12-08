package engine

import (
	"math/big"
	"testing"

	"github.com/shopspring/decimal"
	"pgregory.net/rapid"

	"tpz/internal/ruleset"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func r(places int, mode string) ruleset.Rounding { return ruleset.Rounding{Places: places, Mode: mode} }

func TestRoundModes(t *testing.T) {
	cases := []struct {
		in     string
		places int
		want   map[string]string
	}{
		{"2.5", 0, map[string]string{ModeHalfUp: "3", ModeHalfEven: "2", ModeHalfDown: "2", ModeDown: "2", ModeUp: "3"}},
		{"3.5", 0, map[string]string{ModeHalfUp: "4", ModeHalfEven: "4", ModeHalfDown: "3", ModeDown: "3", ModeUp: "4"}},
		{"-2.5", 0, map[string]string{ModeHalfUp: "-3", ModeHalfEven: "-2", ModeHalfDown: "-2", ModeDown: "-2", ModeUp: "-3"}},
		{"2.4999", 0, map[string]string{ModeHalfUp: "2", ModeHalfEven: "2", ModeHalfDown: "2", ModeDown: "2", ModeUp: "3"}},
		{"2.5001", 0, map[string]string{ModeHalfUp: "3", ModeHalfEven: "3", ModeHalfDown: "3", ModeDown: "2", ModeUp: "3"}},
		{"2", 0, map[string]string{ModeHalfUp: "2", ModeHalfEven: "2", ModeHalfDown: "2", ModeDown: "2", ModeUp: "2"}},
		// The cases the shipped definitions meet: means to 3 places, results to 2.
		{"8.6625", 3, map[string]string{ModeHalfUp: "8.663", ModeHalfEven: "8.662", ModeHalfDown: "8.662", ModeDown: "8.662", ModeUp: "8.663"}},
		{"8.713", 2, map[string]string{ModeHalfUp: "8.71", ModeHalfEven: "8.71", ModeHalfDown: "8.71", ModeDown: "8.71", ModeUp: "8.72"}},
		{"8.715", 2, map[string]string{ModeHalfUp: "8.72", ModeHalfEven: "8.72", ModeHalfDown: "8.71", ModeDown: "8.71", ModeUp: "8.72"}},
		{"8.725", 2, map[string]string{ModeHalfUp: "8.73", ModeHalfEven: "8.72", ModeHalfDown: "8.72", ModeDown: "8.72", ModeUp: "8.73"}},
		{"0.005", 2, map[string]string{ModeHalfUp: "0.01", ModeHalfEven: "0.00", ModeHalfDown: "0.00", ModeDown: "0.00", ModeUp: "0.01"}},
		{"9.999", 2, map[string]string{ModeHalfUp: "10.00", ModeHalfEven: "10.00", ModeHalfDown: "10.00", ModeDown: "9.99", ModeUp: "10.00"}},
		{"0", 2, map[string]string{ModeHalfUp: "0.00", ModeHalfEven: "0.00", ModeHalfDown: "0.00", ModeDown: "0.00", ModeUp: "0.00"}},
	}
	for _, c := range cases {
		for mode, want := range c.want {
			got := Round(d(c.in), r(c.places, mode))
			if got.String() != d(want).String() {
				t.Errorf("Round(%s, %d, %s) = %s, want %s", c.in, c.places, mode, got, want)
			}
			if got.Exponent() != -int32(c.places) {
				t.Errorf("Round(%s, %d, %s) has exponent %d, want %d", c.in, c.places, mode, got.Exponent(), -c.places)
			}
		}
	}
}

func TestDivideIsExact(t *testing.T) {
	cases := []struct {
		a, b   string
		places int
		mode   string
		want   string
	}{
		{"1", "3", 3, ModeDown, "0.333"},
		{"1", "3", 3, ModeUp, "0.334"},
		{"2", "3", 3, ModeHalfUp, "0.667"},
		{"2", "3", 3, ModeHalfDown, "0.667"},
		{"1", "8", 2, ModeHalfUp, "0.13"},   // 0.125 exactly half
		{"1", "8", 2, ModeHalfEven, "0.12"}, // to the even neighbour
		{"1", "8", 2, ModeHalfDown, "0.12"},
		{"26.65", "10", 3, ModeHalfUp, "2.665"},
		{"34.65", "4", 3, ModeHalfUp, "8.663"}, // 8.6625 exactly: a four-score mean on a half
		{"-1", "8", 2, ModeHalfUp, "-0.13"},
		{"-1", "8", 2, ModeDown, "-0.12"},
		{"-1", "8", 2, ModeUp, "-0.13"},
		{"1", "-8", 2, ModeHalfEven, "-0.12"},
		{"0", "7", 3, ModeHalfUp, "0.000"},
		{"5", "0.5", 0, ModeHalfUp, "10"},
		{"0.1", "0.3", 4, ModeHalfEven, "0.3333"},
		// A quotient whose 17th digit would push a 16-digit intermediate over a half.
		{"1.0000000000000000499999", "1", 16, ModeHalfUp, "1.0000000000000000"},
	}
	for _, c := range cases {
		got := Divide(d(c.a), d(c.b), r(c.places, c.mode))
		if got.String() != d(c.want).String() {
			t.Errorf("Divide(%s, %s, %d, %s) = %s, want %s", c.a, c.b, c.places, c.mode, got, c.want)
		}
	}
}

func TestSumMeanExact(t *testing.T) {
	if got := Sum([]decimal.Decimal{d("0.1"), d("0.2")}); !got.Equal(d("0.3")) {
		t.Errorf("0.1 + 0.2 = %s", got)
	}
	scores := []decimal.Decimal{d("8.5"), d("8.7"), d("8.6"), d("9.0")}
	if got := Mean(scores, r(3, ModeHalfUp)); got.StringFixed(3) != "8.700" || got.Exponent() != -3 {
		t.Errorf("mean = %s (exp %d), want 8.700", got, got.Exponent())
	}
	// 8.5, 8.7, 8.6, 9.0 and 8.2 with none dropped: 43.0 / 5 = 8.6; with the
	// 8.2 and 9.0 dropped, 25.8 / 3 = 8.6; and 34.65 / 4 = 8.6625 rounds up.
	if got := Mean([]decimal.Decimal{d("8.5"), d("8.7"), d("8.6"), d("8.85")}, r(3, ModeHalfUp)); got.StringFixed(3) != "8.663" {
		t.Errorf("mean = %s, want 8.663", got)
	}
	if got := Mean([]decimal.Decimal{d("8.5")}, r(3, ModeHalfUp)); got.StringFixed(3) != "8.500" || got.Exponent() != -3 {
		t.Errorf("mean of one = %s (exp %d), want 8.500", got, got.Exponent())
	}
	if got := Sum(nil); !got.IsZero() {
		t.Errorf("empty sum = %s", got)
	}
}

func TestIncrementAndRange(t *testing.T) {
	inc := d("0.05")
	for v, want := range map[string]bool{"8.55": true, "8.50": true, "0": true, "8.52": false, "8.525": false, "10": true} {
		if got := OnIncrement(d(v), inc); got != want {
			t.Errorf("OnIncrement(%s, 0.05) = %v", v, got)
		}
	}
	if OnIncrement(d("1"), decimal.Zero) {
		t.Error("zero increment accepted")
	}
	lo, hi := d("0.00"), d("10.00")
	for v, want := range map[string]bool{"0": true, "10": true, "5.55": true, "-0.01": false, "10.01": false} {
		if got := InRange(d(v), lo, hi); got != want {
			t.Errorf("InRange(%s) = %v", v, got)
		}
	}
}

func TestPanics(t *testing.T) {
	expectPanic := func(name string, f func()) {
		defer func() {
			if recover() == nil {
				t.Errorf("%s did not panic", name)
			}
		}()
		f()
	}
	expectPanic("unknown mode", func() { Round(d("1"), r(0, "nearest")) })
	expectPanic("division by zero", func() { Divide(d("1"), decimal.Zero, r(0, ModeHalfUp)) })
	expectPanic("empty mean", func() { Mean(nil, r(0, ModeHalfUp)) })
	expectPanic("negative places", func() { Round(d("1"), r(-1, ModeHalfUp)) })
}

// The property test checks Divide against exact rational arithmetic: the
// result is within one unit of the true quotient, on the side each mode
// demands, and breaks exact halves the way the mode says.
func TestDivideAgainstRationals(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		a := decimal.New(rapid.Int64Range(-1_000_000_000, 1_000_000_000).Draw(rt, "a"), int32(rapid.IntRange(-6, 1).Draw(rt, "ea")))
		bCoef := rapid.Int64Range(1, 1_000_000).Draw(rt, "b")
		if rapid.Bool().Draw(rt, "negB") {
			bCoef = -bCoef
		}
		b := decimal.New(bCoef, int32(rapid.IntRange(-4, 1).Draw(rt, "eb")))
		places := rapid.IntRange(0, 5).Draw(rt, "places")
		mode := rapid.SampledFrom(Modes).Draw(rt, "mode")

		got := Divide(a, b, r(places, mode))
		if got.Exponent() != -int32(places) {
			rt.Fatalf("exponent %d, want %d", got.Exponent(), -places)
		}

		exact := new(big.Rat).SetFrac(a.Rat().Num(), a.Rat().Denom())
		exact.Quo(exact, b.Rat())
		unit := new(big.Rat).SetFrac(big.NewInt(1), pow10(places))
		result := got.Rat()
		diff := new(big.Rat).Sub(result, exact)
		absDiff := new(big.Rat).Abs(diff)
		half := new(big.Rat).Quo(unit, big.NewRat(2, 1))

		if absDiff.Cmp(unit) >= 0 {
			rt.Fatalf("%s/%s %s → %s is a whole unit or more from %s", a, b, mode, got, exact.FloatString(8))
		}
		// result/exact signs: towards or away from zero.
		absResult := new(big.Rat).Abs(result)
		absExact := new(big.Rat).Abs(exact)
		towardZero := absResult.Cmp(absExact) <= 0
		awayFromZero := absResult.Cmp(absExact) >= 0
		switch mode {
		case ModeDown:
			if !towardZero {
				rt.Fatalf("down moved away from zero: %s → %s", exact.FloatString(8), got)
			}
		case ModeUp:
			if !awayFromZero {
				rt.Fatalf("up moved toward zero: %s → %s", exact.FloatString(8), got)
			}
		default:
			switch absDiff.Cmp(half) {
			case 1:
				rt.Fatalf("%s is not the nearest: %s → %s", mode, exact.FloatString(8), got)
			case 0:
				switch mode {
				case ModeHalfUp:
					if !awayFromZero {
						rt.Fatalf("half-up broke a half toward zero: %s → %s", exact.FloatString(8), got)
					}
				case ModeHalfDown:
					if !towardZero {
						rt.Fatalf("half-down broke a half away from zero: %s → %s", exact.FloatString(8), got)
					}
				case ModeHalfEven:
					if got.Coefficient().Bit(0) != 0 {
						rt.Fatalf("half-even chose an odd neighbour: %s → %s", exact.FloatString(8), got)
					}
				}
			}
		}

		// Rounding is idempotent at the same places.
		if again := Round(got, r(places, mode)); !again.Equal(got) {
			rt.Fatalf("rounding %s again gave %s", got, again)
		}
	})
}
