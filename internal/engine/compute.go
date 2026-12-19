package engine

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// Inputs is everything the engine is given for one routine (10.1): the
// event's style, the entry's declaration, the layout's panel sizes, every
// position's inputs and the head judge's adjustments. Nothing else reaches
// the calculation.
type Inputs struct {
	// Style is the event's style; it picks the style group for per-style
	// values and wording. Empty means no style.
	Style string
	// Declared is the entry's declared content, one text per section; nil
	// when nothing was declared.
	Declared []string
	// PanelSizes gives the positions the layout gives each timed-marks or
	// checklist panel. A panel left out has the definition's default size.
	PanelSizes map[string]int
	// Scores, Marks and Checklists are keyed by panel id.
	Scores      map[string][]Score
	Marks       map[string][]Mark
	Checklists  map[string][]Checklist
	Adjustments []Adjustment
}

// Adjustment is a head judge adjustment (11.3, 11.4): a value taken off the
// result, with the code it came from when it was applied by code. An
// adjustment by a code from a timed-marks panel's own deduction table is
// taken off that panel's score and not off the result: it is that panel's
// deduction, made on the head judge's authority alone.
type Adjustment struct {
	// ID is the caller's name for the adjustment, carried through to what
	// the result says of it and otherwise unused.
	ID     string
	Code   ruleset.Code
	Value  decimal.Decimal
	Reason string
	// Panel is the timed-marks panel the adjustment counts on, "" when it is
	// taken off the result. Compute sets it; what is given is ignored.
	Panel string
}

// ValidateAdjustment checks an adjustment for its increment only (11.4):
// adjustments are not limited by the definition.
func ValidateAdjustment(def *ruleset.Definition, a Adjustment) error {
	inc := def.Result.Adjustments.Increment
	if !OnIncrement(a.Value.Abs(), inc) {
		return &InputError{fmt.Sprintf("adjustment %s is not a step of %s", a.Value, inc)}
	}
	return nil
}

// Component is one panel's contribution to the result, with its explanation.
type Component struct {
	Panel string
	Value decimal.Decimal
	// Exactly one of these is set, by the panel's input kind; all are nil for
	// a checklist panel valued zero because the declaration is invalid.
	Scores   *ScoreComponent
	Marks    *MarksComponent
	Elements *ElementsComponent
}

// Result is what the engine returns for a routine (design §2.2).
type Result struct {
	RulesetID      string
	RulesetVersion int
	StyleGroup     string
	// Components holds every panel that could be valued, by panel id.
	Components map[string]*Component
	// Missing lists panels in the formula with nothing to value yet: score
	// panels that received no scores. While it is not empty there is no
	// result (10.8).
	Missing []string
	// Final is the result, or nil when a component is missing.
	Final *decimal.Decimal
	// Adjustments are every adjustment given, each with the panel it counts
	// on, if any; AdjustmentTotal is the signed total of the others, which is
	// what the formula applies.
	Adjustments     []Adjustment
	AdjustmentTotal decimal.Decimal
	// Declaration is the parsed declared content, when valid.
	Declaration *Declaration
	// DeclarationProblem is set when the entry has no valid declaration (9.4):
	// checklist panels are then valued zero and the judges and head judge are
	// told.
	DeclarationProblem *DeclarationError
}

// Compute calculates a routine's result from the definition and inputs, and
// nothing else (10.1). It is deterministic in the inputs' content (10.2).
// Input-level errors (a score off its increment, a mark with an unknown code)
// are returned as errors, since the ring refuses them before they get here.
func Compute(def *ruleset.Definition, in Inputs) (*Result, error) {
	res := &Result{
		RulesetID: def.ID, RulesetVersion: def.Version,
		StyleGroup:  def.StyleGroupOf(in.Style),
		Components:  map[string]*Component{},
		Adjustments: append([]Adjustment(nil), in.Adjustments...),
	}
	for i := range res.Adjustments {
		a := &res.Adjustments[i]
		if err := ValidateAdjustment(def, *a); err != nil {
			return nil, err
		}
		// A code from a timed-marks panel's table is that panel's deduction (11.3).
		if a.Panel = def.DeductionPanel(a.Code); a.Panel == "" {
			res.AdjustmentTotal = res.AdjustmentTotal.Add(a.Value)
		}
	}

	// Inputs must be keyed to a panel of their kind.
	for id := range in.Scores {
		if p := def.Panel(id); p == nil || p.Input != ruleset.InputScore {
			return nil, fmt.Errorf("engine: scores for %q, which is not a score panel", id)
		}
	}
	for id := range in.Marks {
		if p := def.Panel(id); p == nil || p.Input != ruleset.InputTimedMarks {
			return nil, fmt.Errorf("engine: marks for %q, which is not a timed-marks panel", id)
		}
	}
	for id := range in.Checklists {
		if p := def.Panel(id); p == nil || p.Input != ruleset.InputChecklist {
			return nil, fmt.Errorf("engine: checklists for %q, which is not a checklist panel", id)
		}
	}

	// The declaration, when the ruleset has declared content (9.4).
	if def.Declared != nil {
		decl, err := ParseDeclaration(def, res.StyleGroup, in.Declared)
		var de *DeclarationError
		switch {
		case err == nil:
			res.Declaration = decl
		case errors.As(err, &de):
			res.DeclarationProblem = de
		default:
			return nil, err
		}
	}

	for i := range def.Panels {
		p := &def.Panels[i]
		c, err := computePanel(def, p, in, res)
		if err != nil {
			return nil, err
		}
		if c == nil {
			res.Missing = append(res.Missing, p.ID)
			continue
		}
		res.Components[p.ID] = c
	}

	terms, err := ruleset.ParseFormula(def.Result.Formula)
	if err != nil {
		return nil, err
	}
	if len(res.Missing) > 0 {
		return res, nil
	}
	sum := decimal.Zero
	for _, t := range terms {
		var v decimal.Decimal
		if t.Name == ruleset.AdjustmentsTerm {
			v = res.AdjustmentTotal
		} else {
			c, ok := res.Components[t.Name]
			if !ok {
				return nil, fmt.Errorf("engine: formula names panel %q, which has no component", t.Name)
			}
			v = c.Value
		}
		if t.Negative {
			sum = sum.Sub(v)
		} else {
			sum = sum.Add(v)
		}
	}
	final := Round(sum, def.Result.Rounding)
	res.Final = &final
	return res, nil
}

func computePanel(def *ruleset.Definition, p *ruleset.Panel, in Inputs, res *Result) (*Component, error) {
	size := p.DefaultSize
	if n, ok := in.PanelSizes[p.ID]; ok {
		size = n
	}
	c := &Component{Panel: p.ID}
	switch p.Input {
	case ruleset.InputScore:
		scores := in.Scores[p.ID]
		for _, s := range scores {
			if s.Position.Head && p.ID != def.HeadJudgePanel {
				return nil, fmt.Errorf("engine: head judge score on panel %q, which is not the head judge panel", p.ID)
			}
			if err := ValidateScore(p, s.Value); err != nil {
				return nil, fmt.Errorf("engine: score from position %s on panel %s: %w", s.Position, p.ID, err)
			}
		}
		if len(scores) == 0 {
			return nil, nil
		}
		sc, err := TrimmedMean(&p.Aggregation[0], scores)
		if err != nil {
			return nil, err
		}
		c.Scores, c.Value = sc, sc.Value
	case ruleset.InputTimedMarks:
		table, ok := def.CodeTables[p.Codes]
		if !ok {
			return nil, fmt.Errorf("engine: panel %s codes table %q missing", p.ID, p.Codes)
		}
		mc, err := TimedAgreement(&p.Aggregation[0], &table, size, in.Marks[p.ID])
		if err != nil {
			return nil, err
		}
		for _, a := range res.Adjustments {
			if a.Panel == p.ID {
				mc.AddHeadJudge(a.ID, a.Code, a.Value)
			}
		}
		// A code's limit for the routine, for the event's style family: the
		// judges' deductions and the head judge's count toward it alike.
		mc.ApplyLimits(func(code ruleset.Code) *decimal.Decimal {
			if e := table.Find(code); e != nil {
				return e.LimitFor(res.StyleGroup)
			}
			if e, _ := def.FindDeduction(code); e != nil {
				return e.LimitFor(res.StyleGroup)
			}
			return nil
		})
		c.Marks, c.Value = mc, mc.Value
	case ruleset.InputChecklist:
		if res.Declaration == nil {
			// No valid declaration: difficulty is zero (9.4).
			c.Value = decimal.Zero
			return c, nil
		}
		var agreed *AgreementResult
		var err error
		for i := range p.Aggregation {
			a := &p.Aggregation[i]
			switch a.Kind {
			case ruleset.AggElementAgreement:
				agreed, err = ElementAgreement(a, res.Declaration, size, in.Checklists[p.ID])
			case ruleset.AggCappedSum:
				if agreed == nil {
					return nil, fmt.Errorf("engine: panel %s: capped-sum before element-agreement", p.ID)
				}
				c.Elements, err = CappedSum(a, res.Declaration, agreed)
			default:
				return nil, fmt.Errorf("engine: panel %s: unexpected step %s", p.ID, a.Kind)
			}
			if err != nil {
				return nil, err
			}
		}
		if c.Elements == nil {
			return nil, fmt.Errorf("engine: panel %s produced no value", p.ID)
		}
		c.Value = c.Elements.Value
	default:
		return nil, fmt.Errorf("engine: unknown input kind %q", p.Input)
	}
	return c, nil
}

// Comparison is the outcome of comparing two results by a ruleset's tie-breaks.
type Comparison struct {
	// Order is negative when a ranks ahead of b, positive when b ranks ahead,
	// zero when they remain tied after every tie-break (15.2).
	Order int
	// DecidedBy is the index of the tie-break that decided, or -1 for a tie.
	DecidedBy int
}

// Compare ranks two results by the definition's tie-breaks in order (15.1).
// Both results must be complete (Final set).
func Compare(def *ruleset.Definition, a, b *Result) Comparison {
	return CompareTieValues(def, TieValues(def, a), TieValues(def, b))
}

// TieValue is one tie-break's value for a result, computed at publication
// and stored with the Result (design §9), so that ranking never
// recalculates it. Value is the decimal as text, "" when the result has no
// such value; Grades is the grade profile for the grade-profile tie-break,
// the confirmed grades in sheet order.
type TieValue struct {
	Value  string   `json:"value,omitempty"`
	Grades []string `json:"grades,omitempty"`
}

// TieValues computes a result's values for the definition's tie-breaks, in
// the definition's order (15.1).
func TieValues(def *ruleset.Definition, r *Result) []TieValue {
	out := make([]TieValue, len(def.TieBreaks))
	for i, tb := range def.TieBreaks {
		if tb.Value == ruleset.TieGradeProfile {
			out[i].Grades = confirmedGrades(r)
			if out[i].Grades == nil {
				out[i].Grades = []string{}
			}
			continue
		}
		if v := tieValue(tb, r); v != nil {
			out[i].Value = v.String()
		}
	}
	return out
}

// CompareTieValues ranks two results by their stored tie-break values in
// the definition's order (15.1): Order is negative when a ranks ahead. A
// value one side lacks decides nothing; results equal on every value remain
// tied (15.2).
func CompareTieValues(def *ruleset.Definition, a, b []TieValue) Comparison {
	order := ruleset.GradeOrder(def)
	for i, tb := range def.TieBreaks {
		if i >= len(a) || i >= len(b) {
			break
		}
		var c int
		if tb.Value == ruleset.TieGradeProfile {
			c = CompareGradeProfiles(order, a[i].Grades, b[i].Grades)
		} else {
			if a[i].Value == "" || b[i].Value == "" {
				continue
			}
			va, errA := decimal.NewFromString(a[i].Value)
			vb, errB := decimal.NewFromString(b[i].Value)
			if errA != nil || errB != nil {
				continue
			}
			c = va.Cmp(vb)
		}
		if c == 0 {
			continue
		}
		if tb.Direction == "lower" {
			c = -c
		}
		// c > 0 means a has the winning value.
		return Comparison{Order: -c, DecidedBy: i}
	}
	return Comparison{Order: 0, DecidedBy: -1}
}

// MaxResult is the highest result a definition can produce: every added
// panel at its maximum and no adjustments. Rulesets whose maxima differ
// have different score ranges (24.6).
func MaxResult(def *ruleset.Definition) decimal.Decimal {
	terms, err := ruleset.ParseFormula(def.Result.Formula)
	if err != nil {
		return decimal.Zero
	}
	sum := decimal.Zero
	for _, t := range terms {
		if t.Name == ruleset.AdjustmentsTerm || t.Negative {
			continue
		}
		if p := def.Panel(t.Name); p != nil {
			sum = sum.Add(panelMax(p))
		}
	}
	return sum
}

func panelMax(p *ruleset.Panel) decimal.Decimal {
	switch p.Input {
	case ruleset.InputScore:
		if p.Range != nil {
			return p.Range.Max
		}
	case ruleset.InputTimedMarks:
		for _, a := range p.Aggregation {
			if a.Base != nil {
				return *a.Base
			}
		}
	case ruleset.InputChecklist:
		sum := decimal.Zero
		for _, a := range p.Aggregation {
			for _, c := range a.Caps {
				sum = sum.Add(c)
			}
		}
		return sum
	}
	return decimal.Zero
}

func tieValue(tb ruleset.TieBreak, r *Result) *decimal.Decimal {
	switch tb.Value {
	case ruleset.TieResult:
		return r.Final
	case ruleset.TieComponent:
		if c, ok := r.Components[tb.Panel]; ok {
			v := c.Value
			return &v
		}
	case ruleset.TieLowestDiscarded:
		if c, ok := r.Components[tb.Panel]; ok && c.Scores != nil {
			return c.Scores.LowestDiscarded
		}
	case ruleset.TieSpread:
		if c, ok := r.Components[tb.Panel]; ok && c.Scores != nil {
			v := c.Scores.Spread
			return &v
		}
	}
	return nil
}

func confirmedGrades(r *Result) []string {
	var out []string
	ids := slices.Sorted(maps.Keys(r.Components))
	for _, id := range ids {
		if c := r.Components[id]; c.Elements != nil {
			out = append(out, c.Elements.ConfirmedGrades()...)
		}
	}
	return out
}

// CompareGradeProfiles compares two sets of confirmed grades from the highest
// grade down: at each grade, having any beats having none, then more beats
// fewer (design §4.1). order lists the grades lowest first. It returns
// positive when a's profile is higher, negative when b's is, zero when equal.
func CompareGradeProfiles(order []string, a, b []string) int {
	count := func(grades []string, g string) int {
		n := 0
		for _, x := range grades {
			if x == g {
				n++
			}
		}
		return n
	}
	for i := len(order) - 1; i >= 0; i-- {
		na, nb := count(a, order[i]), count(b, order[i])
		switch {
		case na > 0 && nb == 0:
			return 1
		case nb > 0 && na == 0:
			return -1
		case na != nb:
			if na > nb {
				return 1
			}
			return -1
		}
	}
	return 0
}
