package engine

import (
	"errors"
	"fmt"
	"sort"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// ErrNoScores is returned when a score panel has received no scores: the
// routine has no component from that panel yet, which is distinct from a
// component of zero (10.8).
var ErrNoScores = errors.New("engine: no scores")

// ScoreComponent is the outcome of a trimmed-mean over a panel's scores, with
// everything the head judge needs to see how it was reached (10.7) and the
// values tie-breaks may compare (15.1).
type ScoreComponent struct {
	// Value is the mean of the kept scores, rounded as the definition says.
	Value decimal.Decimal
	// Count is the panel size for this routine: the scores received, the head
	// judge's own included (10.5).
	Count int
	// DropCount is how many highest and how many lowest scores were dropped.
	DropCount int
	// DroppedLow, Kept and DroppedHigh partition the scores in ascending order.
	DroppedLow  []Score
	Kept        []Score
	DroppedHigh []Score
	// LowestDiscarded is the lowest score the trim discarded, when any was.
	LowestDiscarded *decimal.Decimal
	// Spread is the highest submitted score minus the lowest.
	Spread decimal.Decimal
}

// TrimmedMean aggregates a score panel's scores by the trimmed-mean step a:
// scores are sorted, the highest and lowest DropCount dropped according to the
// drop rule for this many scores, and the rest averaged (10.4). Arrival order
// plays no part (10.2): equal values are ordered by position, which changes
// only which of two equal scores the explanation calls dropped, never the
// value.
func TrimmedMean(a *ruleset.Aggregation, scores []Score) (*ScoreComponent, error) {
	if a.Kind != ruleset.AggTrimmedMean {
		return nil, fmt.Errorf("engine: TrimmedMean given a %s step", a.Kind)
	}
	n := len(scores)
	if n == 0 {
		return nil, ErrNoScores
	}
	if a.Rounding == nil {
		return nil, errors.New("engine: trimmed-mean step has no rounding")
	}
	rule, ok := dropRuleFor(a, n)
	if !ok {
		return nil, fmt.Errorf("engine: no drop rule for %d scores", n)
	}
	if 2*rule.Count >= n {
		return nil, fmt.Errorf("engine: dropping %d high and %d low leaves nothing from %d scores", rule.Count, rule.Count, n)
	}

	sorted := make([]Score, n)
	copy(sorted, scores)
	sort.SliceStable(sorted, func(i, j int) bool {
		if c := sorted[i].Value.Cmp(sorted[j].Value); c != 0 {
			return c < 0
		}
		return sorted[i].Position.Less(sorted[j].Position)
	})

	k := rule.Count
	c := &ScoreComponent{
		Count:       n,
		DropCount:   k,
		DroppedLow:  sorted[:k],
		Kept:        sorted[k : n-k],
		DroppedHigh: sorted[n-k:],
		Spread:      sorted[n-1].Value.Sub(sorted[0].Value),
	}
	if k > 0 {
		v := sorted[0].Value
		c.LowestDiscarded = &v
	}
	values := make([]decimal.Decimal, len(c.Kept))
	for i, s := range c.Kept {
		values[i] = s.Value
	}
	c.Value = Mean(values, *a.Rounding)
	return c, nil
}

func dropRuleFor(a *ruleset.Aggregation, n int) (ruleset.DropRule, bool) {
	for _, r := range a.Drop {
		if r.Sizes.Contains(n) {
			return r, true
		}
	}
	return ruleset.DropRule{}, false
}
