package engine

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// Position is where an input came from: a numbered panel position under the
// routine's layout, or the head judge's own optional score (11.11).
type Position struct {
	Number int
	Head   bool
}

// HeadPosition is the head judge's own position on the head judge panel.
var HeadPosition = Position{Head: true}

// Pos is the numbered position n.
func Pos(n int) Position { return Position{Number: n} }

// String is "1", "2", … or "head".
func (p Position) String() string {
	if p.Head {
		return "head"
	}
	return strconv.Itoa(p.Number)
}

// Less orders positions: numbered positions by number, then the head judge.
// Every ordering in the engine that falls back to position uses this, so that
// the same inputs always explain the same way (10.2).
func (p Position) Less(q Position) bool {
	if p.Head != q.Head {
		return !p.Head
	}
	return p.Number < q.Number
}

// Score is one submitted score on a score panel.
type Score struct {
	Position Position
	Value    decimal.Decimal
}

// InputError says why an input is not acceptable; its text is for the judge.
type InputError struct {
	Reason string
}

func (e *InputError) Error() string { return e.Reason }

// ErrNoRange is returned when a score is checked against a panel without one.
var ErrNoRange = errors.New("engine: panel has no range")

// ValidateScore checks a score against the panel's range and increment (7.1).
// Both ends of the range are valid. The returned error is an *InputError
// whose text names the problem.
func ValidateScore(p *ruleset.Panel, v decimal.Decimal) error {
	if p.Range == nil {
		return ErrNoRange
	}
	r := p.Range
	switch {
	case v.Cmp(r.Min) < 0:
		return &InputError{fmt.Sprintf("%s is below the minimum %s", fixed(v, r), fixed(r.Min, r))}
	case v.Cmp(r.Max) > 0:
		return &InputError{fmt.Sprintf("%s is above the maximum %s", fixed(v, r), fixed(r.Max, r))}
	case !OnIncrement(v.Sub(r.Min), r.Increment):
		return &InputError{fmt.Sprintf("%s is not a step of %s from %s", v, fixed(r.Increment, r), fixed(r.Min, r))}
	}
	return nil
}

// fixed formats a value with the range's number of places.
func fixed(v decimal.Decimal, r *ruleset.Range) string {
	places := -r.Increment.Exponent()
	if places < 0 {
		places = 0
	}
	return v.StringFixed(places)
}
