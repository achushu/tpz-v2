package engine

import (
	"errors"
	"fmt"
	"sort"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// Outcome is a judge's finding on one declared element (9.2).
type Outcome string

const (
	// Untouched means the judge has not set the element, which neither
	// confirms nor fails it (9.3, D6). As a panel's outcome it means that
	// nothing is decided yet.
	Untouched Outcome = ""
	Confirmed Outcome = "confirmed"
	Failed    Outcome = "failed"
	// Mismatch is given on a connection the judge saw performed but not as
	// registered (D3). It applies to connections only.
	Mismatch Outcome = "mismatch"
)

// Checklist is one position's findings, one per declared element in sheet
// order: submitted, or as its judge has marked them so far (9.2).
type Checklist struct {
	Position Position
	Outcomes []Outcome
}

// ValidateChecklist checks a checklist against the declaration: one outcome
// per element, known values, mismatch on connections only. The error is an
// *InputError.
func ValidateChecklist(decl *Declaration, cl Checklist) error {
	if len(cl.Outcomes) != len(decl.Elements) {
		return &InputError{fmt.Sprintf("%d findings for %d declared elements", len(cl.Outcomes), len(decl.Elements))}
	}
	for i, o := range cl.Outcomes {
		switch o {
		case Untouched, Confirmed, Failed:
		case Mismatch:
			if decl.Elements[i].IsTechnique() {
				return &InputError{fmt.Sprintf("element %d (%s) is a technique; mismatch applies to connections", i+1, decl.Elements[i].Code)}
			}
		default:
			return &InputError{fmt.Sprintf("element %d: unknown finding %q", i+1, string(o))}
		}
	}
	return nil
}

// ForceFailed returns a copy of one judge's outcomes in which every
// connection beside a technique the judge failed is itself failed, whatever
// the judge set on it: untouched, confirmed or mismatch (9.2, D3). The
// dependency is FailsWith's and nothing more: a technique is never changed,
// and a connection failed here fails nothing in its turn. Outcomes that are
// not one per declared element are returned as they are, for ValidateChecklist
// to refuse.
//
// This is the dependency within one judge's checklist; CappedSum applies the
// same one to the outcomes the panel agreed on.
func ForceFailed(decl *Declaration, outcomes []Outcome) []Outcome {
	out := make([]Outcome, len(outcomes))
	copy(out, outcomes)
	if decl == nil || len(outcomes) != len(decl.Elements) {
		return out
	}
	for i := range out {
		for _, t := range decl.FailsWith(i) {
			if outcomes[t] == Failed {
				out[i] = Failed
				break
			}
		}
	}
	return out
}

// PositionOutcome is what one position found on an element.
type PositionOutcome struct {
	Position Position
	Given    Outcome
}

// AgreedElement is a declared element with the judges' findings and the
// outcome they agreed on.
type AgreedElement struct {
	Element
	// Findings are per position, in position order.
	Findings []PositionOutcome
	// Confirmations, Failures and Mismatches count the findings given.
	Confirmations, Failures, Mismatches int
	// Agreed is Confirmed, Mismatch or Failed, or Untouched while the element
	// is undecided: not confirmed, and the positions that have not marked it could
	// still confirm it.
	Agreed Outcome
}

// AgreementResult is the outcome of element-agreement over a panel's
// checklists.
type AgreementResult struct {
	// Size is the panel size: the positions the layout gives the panel (10.5).
	Size int
	// Minimum is the agreeing positions an outcome needed at this size.
	Minimum  int
	Elements []AgreedElement
}

// ElementAgreement aggregates checklists by the element-agreement step a on a
// panel of size positions (10.4, D5). An element is confirmed when at least the
// minimum number of positions confirmed it; failing that, a connection is
// mismatched when at least the minimum found a mismatch; failing that, it is
// undecided while the positions that have not marked it could make up the minimum,
// and otherwise it failed. An element a position left unmarked is neither
// confirmed nor failed by it (D6), and a position without a checklist has
// marked none.
func ElementAgreement(a *ruleset.Aggregation, decl *Declaration, size int, lists []Checklist) (*AgreementResult, error) {
	if a.Kind != ruleset.AggElementAgreement {
		return nil, fmt.Errorf("engine: ElementAgreement given a %s step", a.Kind)
	}
	if decl == nil {
		return nil, errors.New("engine: no declaration")
	}
	if size < 1 {
		return nil, fmt.Errorf("engine: panel size %d", size)
	}
	minimum, ok := minimumFor(a, size)
	if !ok {
		return nil, fmt.Errorf("engine: no minimum rule for a panel of %d", size)
	}

	sorted := make([]Checklist, len(lists))
	copy(sorted, lists)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Position.Less(sorted[j].Position) })
	seen := map[Position]bool{}
	for _, cl := range sorted {
		if cl.Position.Head || cl.Position.Number < 1 || cl.Position.Number > size {
			return nil, fmt.Errorf("engine: checklist from position %s on a panel of %d", cl.Position, size)
		}
		if seen[cl.Position] {
			return nil, fmt.Errorf("engine: two checklists from position %s", cl.Position)
		}
		seen[cl.Position] = true
		if err := ValidateChecklist(decl, cl); err != nil {
			return nil, fmt.Errorf("engine: checklist from position %s: %w", cl.Position, err)
		}
	}

	res := &AgreementResult{Size: size, Minimum: minimum}
	for _, e := range decl.Elements {
		ae := AgreedElement{Element: e}
		for _, cl := range sorted {
			given := cl.Outcomes[e.Index]
			ae.Findings = append(ae.Findings, PositionOutcome{cl.Position, given})
			switch given {
			case Confirmed:
				ae.Confirmations++
			case Mismatch:
				ae.Mismatches++
			case Failed:
				ae.Failures++
			}
		}
		switch {
		case ae.Confirmations >= minimum:
			ae.Agreed = Confirmed
		case ae.Mismatches >= minimum:
			ae.Agreed = Mismatch
		case size-ae.Failures-ae.Mismatches >= minimum:
			ae.Agreed = Untouched
		default:
			ae.Agreed = Failed
		}
		res.Elements = append(res.Elements, ae)
	}
	return res, nil
}

// Status is an element's final standing after dependencies and caps.
type Status string

const (
	// StatusConfirmed: the element stands and earns its value, as far as the cap allows.
	StatusConfirmed Status = "confirmed"
	// StatusFailed: the judges did not confirm it.
	StatusFailed Status = "failed"
	// StatusUndecided: too few judges have marked the element to say, or it is a
	// confirmed connection that waits for a technique it joins; earns nothing.
	StatusUndecided Status = "undecided"
	// StatusMismatched: a connection performed but not as registered; earns nothing.
	StatusMismatched Status = "mismatched"
	// StatusVoidedByTechnique: a confirmed connection voided because a technique it joins failed (D3).
	StatusVoidedByTechnique Status = "voided-by-technique"
	// StatusVoidedByMismatch: a confirmed technique voided by its mismatched connection (D3).
	StatusVoidedByMismatch Status = "voided-by-mismatch"
	// StatusRepeated: an element of a combination declared earlier on the
	// sheet, which counts at its first attempt only; earns nothing whatever
	// the judges found (IWUF 2024, Article 22 §2.3).
	StatusRepeated Status = "repeated"
)

// ElementResult is one element's line of the explanation (10.7).
type ElementResult struct {
	AgreedElement
	Status Status
	// Declared is the element's declared value; Earned what it earned after
	// caps; LostToCap the confirmed value the cap refused.
	Declared, Earned, LostToCap decimal.Decimal
	// VoidedBy names the element that voided this one, when one did.
	VoidedBy *Element
}

// ClassTotal is the running account for one element class.
type ClassTotal struct {
	Cap      decimal.Decimal
	Declared decimal.Decimal
	Earned   decimal.Decimal
}

// ElementsComponent is the outcome of capped-sum over agreed elements.
type ElementsComponent struct {
	// Value is the earned total, rounded as the definition says.
	Value    decimal.Decimal
	Elements []ElementResult
	// Minimum is the agreeing positions an outcome needed (AgreementResult).
	Minimum int
	// ByClass has an entry for every class that has a cap or an element.
	ByClass map[string]*ClassTotal
	// Positional says whether caps were applied along the sheet (D4).
	Positional bool
}

// ConfirmedGrades lists the grades of elements that earned their standing, in
// sheet order; the grade-profile tie-break compares them (15.1).
func (c *ElementsComponent) ConfirmedGrades() []string {
	var out []string
	for _, e := range c.Elements {
		if e.Status == StatusConfirmed && e.Grade != "" {
			out = append(out, e.Grade)
		}
	}
	return out
}

// CappedSum values agreed elements by the capped-sum step a (10.4, D3, D4).
// Techniques stand on their own. A connection is voided when a technique it
// joins failed, and undecided while one is, and a mismatched connection voids
// the technique it is attached to, each where the step says so. With positional
// caps every element, confirmed or not, adds its declared value to its class's
// running total, and a confirmed element earns only the part of its value still under the cap at
// that point; otherwise the confirmed values are summed and the sum capped.
//
// Where the step says each combination counts once, a combination declared
// again anywhere on the sheet is passed over whole: its elements are repeated,
// earn nothing whether the first attempt stood or not, add nothing to a
// running total and void nothing.
func CappedSum(a *ruleset.Aggregation, decl *Declaration, agreed *AgreementResult) (*ElementsComponent, error) {
	if a.Kind != ruleset.AggCappedSum {
		return nil, fmt.Errorf("engine: CappedSum given a %s step", a.Kind)
	}
	if a.Rounding == nil {
		return nil, errors.New("engine: capped-sum step has no rounding")
	}
	if a.Positional == nil || a.ConnectionDependsOnTechniques == nil || a.MismatchVoidsTechnique == nil {
		return nil, errors.New("engine: capped-sum step is missing a dependency flag")
	}
	if decl == nil || agreed == nil {
		return nil, errors.New("engine: no declaration or agreement")
	}
	if len(agreed.Elements) != len(decl.Elements) {
		return nil, fmt.Errorf("engine: %d agreed elements for %d declared", len(agreed.Elements), len(decl.Elements))
	}

	c := &ElementsComponent{Positional: *a.Positional, Minimum: agreed.Minimum, ByClass: map[string]*ClassTotal{}}
	for class, cap := range a.Caps {
		c.ByClass[class] = &ClassTotal{Cap: cap}
	}
	total := func(class string) *ClassTotal {
		t, ok := c.ByClass[class]
		if !ok {
			t = &ClassTotal{Cap: decimal.NewFromInt(-1)} // no cap
			c.ByClass[class] = t
		}
		return t
	}

	var repeated []bool
	if a.EachCombinationOnce != nil && *a.EachCombinationOnce {
		repeated = decl.Repeated()
	}

	// Dependencies first (each depends only on agreed outcomes, so order is
	// immaterial), then values along the sheet.
	for _, ae := range agreed.Elements {
		r := ElementResult{AgreedElement: ae, Declared: ae.Value}
		switch {
		case repeated != nil && repeated[ae.Index]:
			r.Status = StatusRepeated
		case ae.Agreed == Mismatch:
			r.Status = StatusMismatched
		case ae.Agreed == Failed:
			r.Status = StatusFailed
		case ae.Agreed == Untouched:
			r.Status = StatusUndecided
		case ae.IsTechnique():
			r.Status = StatusConfirmed
			if *a.MismatchVoidsTechnique {
				for _, other := range agreed.Elements {
					if other.Agreed == Mismatch && !other.IsTechnique() {
						if t := decl.AttachedTechnique(other.Element); t != nil && t.Index == ae.Index {
							r.Status = StatusVoidedByMismatch
							r.VoidedBy = &decl.Elements[other.Index]
							break
						}
					}
				}
			}
		default: // confirmed connection
			r.Status = StatusConfirmed
			if *a.ConnectionDependsOnTechniques {
				prev, next := decl.Neighbours(ae.Element)
				for _, t := range []*Element{prev, next} {
					if t == nil || !t.IsTechnique() {
						continue
					}
					if o := agreed.Elements[t.Index].Agreed; o == Untouched {
						r.Status = StatusUndecided
					} else if o != Confirmed {
						r.Status = StatusVoidedByTechnique
						r.VoidedBy = t
						break
					}
				}
			}
		}
		c.Elements = append(c.Elements, r)
	}

	for i := range c.Elements {
		r := &c.Elements[i]
		t := total(r.Class)
		if r.Status == StatusRepeated {
			continue // counted at its first attempt: no value, and none declared
		}
		stands := r.Status == StatusConfirmed
		if c.Positional {
			room := r.Declared
			if t.Cap.Sign() >= 0 {
				room = t.Cap.Sub(t.Declared)
				if room.Sign() < 0 {
					room = decimal.Zero
				}
				if room.Cmp(r.Declared) > 0 {
					room = r.Declared
				}
			}
			t.Declared = t.Declared.Add(r.Declared)
			if stands {
				r.Earned = room
				r.LostToCap = r.Declared.Sub(room)
			}
		} else {
			t.Declared = t.Declared.Add(r.Declared)
			if stands {
				r.Earned = r.Declared
			}
		}
		t.Earned = t.Earned.Add(r.Earned)
	}
	if !c.Positional {
		// Cap the class sums, charging the excess to the last confirmed elements.
		for _, t := range c.ByClass {
			if t.Cap.Sign() < 0 || t.Earned.Cmp(t.Cap) <= 0 {
				continue
			}
			excess := t.Earned.Sub(t.Cap)
			t.Earned = t.Cap
			for i := len(c.Elements) - 1; i >= 0 && excess.Sign() > 0; i-- {
				r := &c.Elements[i]
				if c.ByClass[r.Class] != t || r.Earned.Sign() == 0 {
					continue
				}
				cut := decimal.Min(excess, r.Earned)
				r.Earned = r.Earned.Sub(cut)
				r.LostToCap = r.LostToCap.Add(cut)
				excess = excess.Sub(cut)
			}
		}
	}

	sum := decimal.Zero
	for _, t := range c.ByClass {
		sum = sum.Add(t.Earned)
	}
	c.Value = Round(sum, *a.Rounding)
	return c, nil
}

// LiveElements says where each declared element stands while a checklist
// panel's judges are still marking (14.11): Confirmed or Failed once nothing
// the remaining judges may still set can change it, Untouched while it is
// open. It is stricter than the result, which counts an element as soon as
// enough judges confirmed it: a connection the judges may still call
// mismatched leaves its technique open here (D3).
//
// A submitted checklist is a position's final word. A draft gives what its
// judge has set so far, with the connections beside a technique the judge
// failed failed with it where the panel has that rule (9.2, D3); what it leaves
// untouched, and everything from a position with neither, is not known yet. The
// panel's own steps are then run twice, over the best and the worst the unknown findings could turn
// out to be, so that agreement, dependencies and mismatches are the engine's
// and are not said a second time here: an element that stands at the worst is
// confirmed, one that does not stand at the best has failed. A draft that is
// not one finding per declared element is left out.
func LiveElements(p *ruleset.Panel, decl *Declaration, size int, submitted, drafts []Checklist) ([]Outcome, error) {
	if p == nil || p.Input != ruleset.InputChecklist {
		return nil, errors.New("engine: LiveElements needs a checklist panel")
	}
	if decl == nil {
		return nil, errors.New("engine: no declaration")
	}
	var agreement, sum *ruleset.Aggregation
	for i := range p.Aggregation {
		switch a := &p.Aggregation[i]; a.Kind {
		case ruleset.AggElementAgreement:
			agreement = a
		case ruleset.AggCappedSum:
			sum = a
		}
	}
	if agreement == nil || sum == nil {
		return nil, fmt.Errorf("engine: panel %s has no element-agreement and capped-sum steps", p.ID)
	}
	dependent := sum.ConnectionDependsOnTechniques != nil && *sum.ConnectionDependsOnTechniques

	final := map[Position]bool{}
	for _, cl := range submitted {
		final[cl.Position] = true
	}
	open := map[Position][]Outcome{}
	for _, d := range drafts {
		if final[d.Position] || len(d.Outcomes) != len(decl.Elements) {
			continue
		}
		if dependent {
			open[d.Position] = ForceFailed(decl, d.Outcomes)
		} else {
			open[d.Position] = d.Outcomes
		}
	}
	// standing runs the panel's steps with every unknown finding filled in.
	standing := func(fill func(Element) Outcome) ([]bool, error) {
		lists := append([]Checklist(nil), submitted...)
		for n := 1; n <= size; n++ {
			pos := Pos(n)
			if final[pos] {
				continue
			}
			outcomes := make([]Outcome, len(decl.Elements))
			for i, e := range decl.Elements {
				if set := open[pos]; set != nil && set[i] != Untouched {
					outcomes[i] = set[i]
				} else {
					outcomes[i] = fill(e)
				}
			}
			lists = append(lists, Checklist{Position: pos, Outcomes: outcomes})
		}
		agreed, err := ElementAgreement(agreement, decl, size, lists)
		if err != nil {
			return nil, err
		}
		c, err := CappedSum(sum, decl, agreed)
		if err != nil {
			return nil, err
		}
		out := make([]bool, len(c.Elements))
		for i, e := range c.Elements {
			out[i] = e.Status == StatusConfirmed
		}
		return out, nil
	}
	best, err := standing(func(Element) Outcome { return Confirmed })
	if err != nil {
		return nil, err
	}
	// The worst for a technique is its own failure and a mismatch on the
	// connection attached to it, which voids it (D3).
	worst, err := standing(func(e Element) Outcome {
		if e.IsTechnique() {
			return Failed
		}
		return Mismatch
	})
	if err != nil {
		return nil, err
	}
	out := make([]Outcome, len(decl.Elements))
	for i := range out {
		switch {
		case worst[i]:
			out[i] = Confirmed
		case !best[i]:
			out[i] = Failed
		}
	}
	return out, nil
}
