package engine

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// Mark is one timed deduction mark from a timed-marks panel position (8.1).
// The instant is recorded at the touch; the code may be attached later and is
// empty until then.
type Mark struct {
	// ID identifies the mark within the routine. It is the last key of the total
	// order, so that two marks at the same instant from the same position still
	// sort the same way every time.
	ID       string
	Position Position
	At       time.Time
	Code     ruleset.Code
}

// Coded reports whether the mark has a code. Marks without one count toward
// no deduction (8.6).
func (m Mark) Coded() bool { return m.Code != "" }

// Before is the total order of design §4.3: instant, then position, then id.
// Arrival order plays no part (10.2).
func (m Mark) Before(o Mark) bool {
	if !m.At.Equal(o.At) {
		return m.At.Before(o.At)
	}
	if m.Position != o.Position {
		return m.Position.Less(o.Position)
	}
	return m.ID < o.ID
}

// Uncoded counts a position's marks that still lack a code. Done is enabled
// only when it is zero (8.8): every mark coded, or no marks at all.
func Uncoded(marks []Mark) int {
	n := 0
	for _, m := range marks {
		if !m.Coded() {
			n++
		}
	}
	return n
}

// DoneEnabled reports whether a position may give Done for these marks (8.8).
func DoneEnabled(marks []Mark) bool { return Uncoded(marks) == 0 }

// ValidateCode checks that a code exists in the panel's deduction table. Any
// code in the table is accepted for any event (8.2), in either case of its
// letters; CanonicalCode gives the code as the table writes it.
func ValidateCode(table *ruleset.CodeTable, code ruleset.Code) error {
	_, err := CanonicalCode(table, code)
	return err
}

// CanonicalCode returns a deduction code as its table writes it, so that
// "70a" and "70A" are recorded, compared and shown as one code.
func CanonicalCode(table *ruleset.CodeTable, code ruleset.Code) (ruleset.Code, error) {
	e := table.FindFold(code)
	if e == nil {
		return "", &InputError{fmt.Sprintf("code %s is not in the deduction table", code)}
	}
	return e.Code, nil
}

// MarkGroup is one step of the agreement: the earliest unconsumed mark and the
// marks from other positions that agreed with it. Stands says whether the
// group reached the minimum; a group that did not holds only its first mark,
// since the others stay available to agree later.
type MarkGroup struct {
	Code   ruleset.Code
	Marks  []Mark
	Stands bool
	// Value is the deduction taken when the group stands.
	Value decimal.Decimal
	// Counted is what the group took off the panel: its value, or less where
	// the code's limit for the routine was reached (ApplyLimits), and nothing
	// for a group that does not stand.
	Counted decimal.Decimal
}

// Refused reports whether the group stands and yet took nothing off the
// panel, its code having reached its limit before it.
func (g MarkGroup) Refused() bool { return g.Stands && refused(g.Value, g.Counted) }

func refused(value, counted decimal.Decimal) bool {
	return value.Sign() > 0 && counted.Sign() <= 0
}

// MarksComponent is the outcome of timed-agreement over a panel's marks, with
// the explanation the head judge sees (10.7).
type MarksComponent struct {
	// Value is Base less the deductions.
	Value decimal.Decimal
	Base  decimal.Decimal
	// Deductions is the sum of the standing deductions and the head judge's.
	Deductions decimal.Decimal
	// HeadJudge are the deductions the head judge applied by a code of this
	// panel's table (11.3), in the order they were applied. They need no
	// agreement and are kept apart from the groups so that they can be marked
	// as the head judge's wherever they appear.
	HeadJudge []HeadDeduction
	// Size is the panel size: the positions the layout gives the panel (10.5).
	Size int
	// Minimum is the agreeing positions a deduction needed at this size.
	Minimum int
	// Groups are every agreement step in order, standing or not.
	Groups []MarkGroup
	// Uncoded are the marks ignored for lacking a code (8.6), in order.
	Uncoded []Mark
	// Limits are the codes that reached their limit for the routine, by
	// code: what the limit kept back of each (ApplyLimits).
	Limits []CodeLimit
}

// CodeLimit says what a code's limit for one routine did: the most the code
// may take off the panel, what its standing deductions came to, and the part
// of that the limit refused.
type CodeLimit struct {
	Code                   ruleset.Code
	Limit, Marked, Refused decimal.Decimal
}

// HeadDeduction is one deduction of a timed-marks panel made by the head
// judge alone: the code and the value taken.
type HeadDeduction struct {
	// ID is the adjustment's, as the caller named it.
	ID    string
	Code  ruleset.Code
	Value decimal.Decimal
	// Counted is what the deduction took off the panel: its value, or less
	// where the code's limit for the routine was reached (ApplyLimits).
	Counted decimal.Decimal
}

// Refused reports whether the deduction took nothing off the panel, its code
// having reached its limit before it.
func (h HeadDeduction) Refused() bool { return refused(h.Value, h.Counted) }

// AddHeadJudge takes a head judge's deduction off the panel's score.
func (c *MarksComponent) AddHeadJudge(id string, code ruleset.Code, value decimal.Decimal) {
	c.HeadJudge = append(c.HeadJudge, HeadDeduction{ID: id, Code: code, Value: value, Counted: value})
	c.Deductions = c.Deductions.Add(value)
	c.Value = c.Base.Sub(c.Deductions)
}

// ApplyLimits holds each code to the most it may take off the panel in one
// routine (IWUF 2024, Table 10-1-3: 0.3 for each taiji hand form, body
// posture and hand technique). limitOf gives a code's limit, nil for a code
// that has none. The deductions of a limited code are taken in one order —
// the agreed ones as they stand in Groups, then the head judge's as they were
// applied — and each takes what is left under the limit: its value, part of
// it, or nothing. Values stay as the table gives them; Counted, Deductions
// and Value are what the limit leaves, and Limits says what it kept back. It
// is called once, after the last AddHeadJudge.
func (c *MarksComponent) ApplyLimits(limitOf func(ruleset.Code) *decimal.Decimal) {
	taken := map[ruleset.Code]*CodeLimit{}
	var order []ruleset.Code
	count := func(code ruleset.Code, value decimal.Decimal) decimal.Decimal {
		limit := limitOf(code)
		if limit == nil || value.Sign() <= 0 {
			return value
		}
		l, ok := taken[code]
		if !ok {
			l = &CodeLimit{Code: code, Limit: *limit}
			taken[code] = l
			order = append(order, code)
		}
		room := decimal.Max(l.Limit.Sub(l.Marked.Sub(l.Refused)), decimal.Zero)
		counted := decimal.Min(value, room)
		l.Marked = l.Marked.Add(value)
		l.Refused = l.Refused.Add(value.Sub(counted))
		return counted
	}
	c.Deductions = decimal.Zero
	for i := range c.Groups {
		if g := &c.Groups[i]; g.Stands {
			g.Counted = count(g.Code, g.Value)
			c.Deductions = c.Deductions.Add(g.Counted)
		}
	}
	for i := range c.HeadJudge {
		h := &c.HeadJudge[i]
		h.Counted = count(h.Code, h.Value)
		c.Deductions = c.Deductions.Add(h.Counted)
	}
	c.Value = c.Base.Sub(c.Deductions)
	c.Limits = nil
	for _, code := range order {
		if l := taken[code]; l.Refused.Sign() > 0 {
			c.Limits = append(c.Limits, *l)
		}
	}
}

// StandingCodes lists the codes of the deductions that count, in order, with
// repeats — the agreed ones, then the head judge's; it is what the display
// shows beside the component (14.3). A deduction its code's limit refused
// whole is left out.
func (c *MarksComponent) StandingCodes() []ruleset.Code {
	var out []ruleset.Code
	for _, g := range c.Groups {
		if g.Stands && !g.Refused() {
			out = append(out, g.Code)
		}
	}
	for _, h := range c.HeadJudge {
		if !h.Refused() {
			out = append(out, h.Code)
		}
	}
	return out
}

// TimedAgreement aggregates a timed-marks panel's marks by the timed-agreement
// step a, with codes valued from table, on a panel of size positions (design
// §4.3). Marks without a code are ignored. In the total order, the earliest
// unconsumed mark gathers, from each other position, that position's earliest
// unconsumed mark with the same code within the window after it; if the group
// reaches the minimum for this panel size the deduction stands once and the
// group is consumed, otherwise only the earliest mark is. A position's own
// marks never agree with one another.
func TimedAgreement(a *ruleset.Aggregation, table *ruleset.CodeTable, size int, marks []Mark) (*MarksComponent, error) {
	if a.Kind != ruleset.AggTimedAgreement {
		return nil, fmt.Errorf("engine: TimedAgreement given a %s step", a.Kind)
	}
	if a.Base == nil {
		return nil, errors.New("engine: timed-agreement step has no base")
	}
	if a.Window <= 0 {
		return nil, errors.New("engine: timed-agreement step has no window")
	}
	if size < 1 {
		return nil, fmt.Errorf("engine: panel size %d", size)
	}
	minimum, ok := minimumFor(a, size)
	if !ok {
		return nil, fmt.Errorf("engine: no minimum rule for a panel of %d", size)
	}
	window := time.Duration(a.Window)

	c := &MarksComponent{Base: *a.Base, Size: size, Minimum: minimum, Deductions: decimal.Zero}

	var coded []Mark
	for _, m := range marks {
		if m.Position.Head || m.Position.Number < 1 || m.Position.Number > size {
			return nil, fmt.Errorf("engine: mark %s from position %s on a panel of %d", m.ID, m.Position, size)
		}
		if !m.Coded() {
			c.Uncoded = append(c.Uncoded, m)
			continue
		}
		e := table.FindFold(m.Code)
		if e == nil {
			return nil, fmt.Errorf("engine: mark %s has code %s, which is not in the deduction table", m.ID, m.Code)
		}
		// Positions agree on a code however each one typed its letters.
		m.Code = e.Code
		coded = append(coded, m)
	}
	sort.Slice(c.Uncoded, func(i, j int) bool { return c.Uncoded[i].Before(c.Uncoded[j]) })
	sort.Slice(coded, func(i, j int) bool { return coded[i].Before(coded[j]) })

	consumed := make([]bool, len(coded))
	for i, first := range coded {
		if consumed[i] {
			continue
		}
		consumed[i] = true
		group := MarkGroup{Code: first.Code, Marks: []Mark{first}}
		var agreeing []int
		seen := map[Position]bool{first.Position: true}
		for j := i + 1; j < len(coded); j++ {
			m := coded[j]
			if m.At.Sub(first.At) > window {
				break // coded is in time order, so nothing later is in the window
			}
			if consumed[j] || m.Code != first.Code || seen[m.Position] {
				continue
			}
			seen[m.Position] = true
			agreeing = append(agreeing, j)
		}
		if 1+len(agreeing) >= minimum {
			for _, j := range agreeing {
				consumed[j] = true
				group.Marks = append(group.Marks, coded[j])
			}
			group.Stands = true
			group.Value = table.Find(first.Code).Value
			group.Counted = group.Value
			c.Deductions = c.Deductions.Add(group.Value)
		}
		c.Groups = append(c.Groups, group)
	}
	c.Value = c.Base.Sub(c.Deductions)
	return c, nil
}

func minimumFor(a *ruleset.Aggregation, size int) (int, bool) {
	for _, r := range a.Minimum {
		if r.Sizes.Contains(size) {
			return r.Judges, true
		}
	}
	return 0, false
}
