package engine

import (
	"errors"
	"testing"

	"github.com/shopspring/decimal"
	"pgregory.net/rapid"

	"tpz/internal/ruleset"
)

// uswuStep is the shipped USWU trimming: 1–4 scores keep all, 5 or more drop
// one high and one low, mean to 3 places half-up (D1, D8).
func uswuStep() *ruleset.Aggregation {
	return &ruleset.Aggregation{
		Kind: ruleset.AggTrimmedMean,
		Drop: []ruleset.DropRule{
			{Sizes: ruleset.SizeSet{{Lo: 1, Hi: 4}}, Count: 0},
			{Sizes: ruleset.SizeSet{{Lo: 5, Hi: ruleset.Unbounded}}, Count: 1},
		},
		Rounding: &ruleset.Rounding{Places: 3, Mode: ModeHalfUp},
	}
}

func scores(values ...string) []Score {
	out := make([]Score, len(values))
	for i, v := range values {
		out[i] = Score{Position: Pos(i + 1), Value: d(v)}
	}
	return out
}

func TestTrimmedMeanDropsAtFive(t *testing.T) {
	// The worked example in testdata: 8.5 8.7 8.6 9.0 8.2 → drop 9.0 and 8.2 → 8.600.
	c, err := TrimmedMean(uswuStep(), scores("8.5", "8.7", "8.6", "9.0", "8.2"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Value.StringFixed(3) != "8.600" || c.Count != 5 || c.DropCount != 1 {
		t.Errorf("value %s count %d drop %d", c.Value, c.Count, c.DropCount)
	}
	if len(c.DroppedLow) != 1 || c.DroppedLow[0].Position != Pos(5) || len(c.DroppedHigh) != 1 || c.DroppedHigh[0].Position != Pos(4) {
		t.Errorf("dropped low %v high %v", c.DroppedLow, c.DroppedHigh)
	}
	if len(c.Kept) != 3 || c.Kept[0].Value.String() != "8.5" || c.Kept[2].Value.String() != "8.7" {
		t.Errorf("kept %v", c.Kept)
	}
	if c.LowestDiscarded == nil || c.LowestDiscarded.String() != "8.2" {
		t.Errorf("lowest discarded %v", c.LowestDiscarded)
	}
	if c.Spread.String() != "0.8" {
		t.Errorf("spread %s", c.Spread)
	}
}

func TestTrimmedMeanKeepsAllAtFour(t *testing.T) {
	c, err := TrimmedMean(uswuStep(), scores("8.5", "8.7", "8.6", "9.0"))
	if err != nil {
		t.Fatal(err)
	}
	// 34.8 / 4 = 8.700, nothing dropped.
	if c.Value.StringFixed(3) != "8.700" || c.DropCount != 0 || len(c.DroppedLow) != 0 || len(c.DroppedHigh) != 0 || len(c.Kept) != 4 {
		t.Errorf("%+v", c)
	}
	if c.LowestDiscarded != nil {
		t.Errorf("lowest discarded %v with nothing dropped", *c.LowestDiscarded)
	}
	if c.Spread.String() != "0.5" {
		t.Errorf("spread %s", c.Spread)
	}
}

// 10.5 / 11.11: four judges plus the head judge's own score make five, so
// trimming starts.
func TestHeadJudgeScoreChangesPanelSize(t *testing.T) {
	four := scores("8.5", "8.7", "8.6", "9.0")
	five := append(four, Score{Position: HeadPosition, Value: d("8.2")})
	c, err := TrimmedMean(uswuStep(), five)
	if err != nil {
		t.Fatal(err)
	}
	if c.Count != 5 || c.DropCount != 1 || c.Value.StringFixed(3) != "8.600" {
		t.Errorf("count %d drop %d value %s", c.Count, c.DropCount, c.Value)
	}
	if c.DroppedLow[0].Position != HeadPosition {
		t.Errorf("dropped low %v, want the head judge's 8.2", c.DroppedLow[0])
	}
}

func TestTrimmedMeanRoundsAtTheEnd(t *testing.T) {
	// 8.5 8.7 8.6 8.85 → 34.65 / 4 = 8.6625 → 8.663 half-up, 8.662 half-even.
	c, err := TrimmedMean(uswuStep(), scores("8.5", "8.7", "8.6", "8.85"))
	if err != nil || c.Value.StringFixed(3) != "8.663" {
		t.Errorf("got %v %v", c, err)
	}
	step := uswuStep()
	step.Rounding.Mode = ModeHalfEven
	c, err = TrimmedMean(step, scores("8.5", "8.7", "8.6", "8.85"))
	if err != nil || c.Value.StringFixed(3) != "8.662" {
		t.Errorf("got %v %v", c, err)
	}
}

func TestTrimmedMeanEqualValues(t *testing.T) {
	// With ties, the lower position is called dropped; the value is unaffected.
	c, err := TrimmedMean(uswuStep(), scores("9.0", "9.0", "9.0", "9.0", "9.0"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Value.StringFixed(3) != "9.000" || c.DroppedLow[0].Position != Pos(1) || c.DroppedHigh[0].Position != Pos(5) {
		t.Errorf("%+v", c)
	}
	if !c.Spread.IsZero() || c.LowestDiscarded.String() != "9" {
		t.Errorf("spread %s lowest %v", c.Spread, c.LowestDiscarded)
	}
}

func TestTrimmedMeanDropTwo(t *testing.T) {
	step := &ruleset.Aggregation{
		Kind:     ruleset.AggTrimmedMean,
		Drop:     []ruleset.DropRule{{Sizes: ruleset.SizeSet{{Lo: 1, Hi: ruleset.Unbounded}}, Count: 2}},
		Rounding: &ruleset.Rounding{Places: 2, Mode: ModeHalfUp},
	}
	c, err := TrimmedMean(step, scores("1", "9", "5", "2", "8", "6", "4"))
	if err != nil {
		t.Fatal(err)
	}
	// drop 1, 2 and 8, 9; keep 4, 5, 6 → 5.00; lowest discarded is 1.
	if c.Value.StringFixed(2) != "5.00" || len(c.Kept) != 3 || c.LowestDiscarded.String() != "1" || c.Spread.String() != "8" {
		t.Errorf("%+v", c)
	}
	if _, err := TrimmedMean(step, scores("1", "2", "3", "4")); err == nil {
		t.Error("dropping two each side of four scores should fail")
	}
}

func TestTrimmedMeanErrors(t *testing.T) {
	if _, err := TrimmedMean(uswuStep(), nil); !errors.Is(err, ErrNoScores) {
		t.Errorf("no scores: %v", err)
	}
	gap := uswuStep()
	gap.Drop = gap.Drop[:1] // rules for 1–4 only
	if _, err := TrimmedMean(gap, scores("1", "2", "3", "4", "5")); err == nil {
		t.Error("missing drop rule accepted")
	}
	wrong := uswuStep()
	wrong.Kind = ruleset.AggTimedAgreement
	if _, err := TrimmedMean(wrong, scores("1")); err == nil {
		t.Error("wrong step kind accepted")
	}
	bare := uswuStep()
	bare.Rounding = nil
	if _, err := TrimmedMean(bare, scores("1")); err == nil {
		t.Error("missing rounding accepted")
	}
}

// 10.2: the component does not depend on the order scores arrived in.
func TestTrimmedMeanPermutationInvariant(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 12).Draw(rt, "n")
		in := make([]Score, n)
		for i := range in {
			in[i] = Score{Position: Pos(i + 1), Value: decimal.New(rapid.Int64Range(0, 1000).Draw(rt, "v"), -2)}
		}
		if rapid.Bool().Draw(rt, "head") {
			in = append(in, Score{Position: HeadPosition, Value: decimal.New(rapid.Int64Range(0, 1000).Draw(rt, "h"), -2)})
		}
		want, err := TrimmedMean(uswuStep(), in)
		if err != nil {
			rt.Fatal(err)
		}
		perm := rapid.Permutation(in).Draw(rt, "perm")
		got, err := TrimmedMean(uswuStep(), perm)
		if err != nil {
			rt.Fatal(err)
		}
		if !got.Value.Equal(want.Value) || got.Count != want.Count || got.DropCount != want.DropCount || !got.Spread.Equal(want.Spread) {
			rt.Fatalf("permutation changed the component: %+v vs %+v", got, want)
		}
		for i := range want.Kept {
			if got.Kept[i] != want.Kept[i] {
				rt.Fatalf("permutation changed the explanation: %v vs %v", got.Kept, want.Kept)
			}
		}
		for i := range want.DroppedLow {
			if got.DroppedLow[i] != want.DroppedLow[i] || got.DroppedHigh[i] != want.DroppedHigh[i] {
				rt.Fatalf("permutation changed the dropped scores")
			}
		}
		// The mean lies within the kept scores, and dropping is symmetric.
		lo, hi := want.Kept[0].Value, want.Kept[len(want.Kept)-1].Value
		if want.Value.Cmp(lo.Sub(d("0.001"))) < 0 || want.Value.Cmp(hi.Add(d("0.001"))) > 0 {
			rt.Fatalf("mean %s outside kept %s–%s", want.Value, lo, hi)
		}
		if len(want.DroppedLow) != len(want.DroppedHigh) || len(want.Kept)+2*want.DropCount != want.Count {
			rt.Fatalf("partition wrong: %+v", want)
		}
	})
}

func TestValidateScore(t *testing.T) {
	p := &ruleset.Panel{Input: ruleset.InputScore, Range: &ruleset.Range{Min: d("0.00"), Max: d("10.00"), Increment: d("0.01")}}
	for _, ok := range []string{"0.00", "10.00", "8.55", "0.01", "9.99", "5"} {
		if err := ValidateScore(p, d(ok)); err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
	}
	bad := map[string]string{
		"10.01": "10.01 is above the maximum 10.00",
		"-0.01": "-0.01 is below the minimum 0.00",
		"8.555": "8.555 is not a step of 0.01 from 0.00",
	}
	for v, want := range bad {
		err := ValidateScore(p, d(v))
		var ie *InputError
		if !errors.As(err, &ie) || ie.Reason != want {
			t.Errorf("%s: got %v, want %q", v, err, want)
		}
	}
	// A range starting off zero: steps count from min.
	q := &ruleset.Panel{Input: ruleset.InputScore, Range: &ruleset.Range{Min: d("0.05"), Max: d("3.00"), Increment: d("0.05")}}
	if err := ValidateScore(q, d("2.95")); err != nil {
		t.Errorf("2.95 rejected: %v", err)
	}
	if err := ValidateScore(q, d("2.92")); err == nil {
		t.Error("2.92 accepted on a 0.05 increment")
	}
	if err := ValidateScore(&ruleset.Panel{Input: ruleset.InputTimedMarks}, d("1")); !errors.Is(err, ErrNoRange) {
		t.Errorf("panel without range: %v", err)
	}
}

func TestPositionOrder(t *testing.T) {
	if !Pos(1).Less(Pos(2)) || Pos(2).Less(Pos(1)) || !Pos(9).Less(HeadPosition) || HeadPosition.Less(Pos(1)) || Pos(1).Less(Pos(1)) {
		t.Error("position ordering wrong")
	}
	if Pos(3).String() != "3" || HeadPosition.String() != "head" {
		t.Error("position strings wrong")
	}
}
