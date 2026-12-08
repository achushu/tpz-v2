package engine

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// TimeAssessment says where a routine's duration stands against the ruleset's
// time limits for the event's style (6.7), and the adjustment the ruleset
// prescribes for being under or over, which the head judge may apply and the
// system never applies by itself.
type TimeAssessment struct {
	Minimum, Maximum *time.Duration
	// Under or Over is how far outside the limits the duration is; both are
	// zero within them.
	Under, Over time.Duration
	// Deduction is the prescribed adjustment, nil when none applies: within
	// the limits, or no time deduction defined for the style.
	Deduction *decimal.Decimal
	// Periods started and the period length behind the deduction.
	Periods int
	Per     time.Duration
	Reason  string
}

// Within reports whether the duration is inside the limits.
func (a *TimeAssessment) Within() bool { return a.Under == 0 && a.Over == 0 }

// AssessTime applies the ruleset's time limits and time deductions for a
// style to a duration. It returns nil when the ruleset has no limit for the
// style.
func AssessTime(def *ruleset.Definition, style string, d time.Duration) *TimeAssessment {
	group := def.StyleGroupOf(style)
	var limit *ruleset.TimeLimit
	for i := range def.Result.TimeLimits {
		if appliesTo(def.Result.TimeLimits[i].StyleGroups, group) {
			limit = &def.Result.TimeLimits[i]
			break
		}
	}
	if limit == nil {
		return nil
	}
	a := &TimeAssessment{}
	if limit.Minimum != nil {
		m := time.Duration(*limit.Minimum)
		a.Minimum = &m
		if d < m {
			a.Under = m - d
		}
	}
	if limit.Maximum != nil {
		m := time.Duration(*limit.Maximum)
		a.Maximum = &m
		if d > m {
			a.Over = d - m
		}
	}
	excess := a.Under + a.Over
	if excess == 0 {
		return a
	}
	for _, td := range def.Result.Adjustments.Time {
		if !appliesTo(td.StyleGroups, group) || time.Duration(td.Per) <= 0 {
			continue
		}
		a.Per = time.Duration(td.Per)
		a.Periods = int((excess + a.Per - 1) / a.Per)
		v := td.Value.Mul(decimal.NewFromInt(int64(a.Periods)))
		a.Deduction = &v
		which := "over"
		if a.Under > 0 {
			which = "under"
		}
		a.Reason = fmt.Sprintf("time: %s the limit by %s (%d period(s) of %s at %s)", which, excess.Round(time.Millisecond), a.Periods, a.Per, td.Value)
		break
	}
	return a
}

// appliesTo reports whether a rule limited to style groups applies to a
// group; a rule with no groups applies to every style.
func appliesTo(groups []string, group string) bool {
	if len(groups) == 0 {
		return true
	}
	for _, g := range groups {
		if g == group {
			return true
		}
	}
	return false
}
