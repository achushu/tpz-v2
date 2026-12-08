package ruleset

import (
	"fmt"
	"strings"
	"unicode"
)

// AdjustmentsTerm is the word that stands for the sum of adjustments in a
// result formula; no panel may use it as an id.
const AdjustmentsTerm = "adjustments"

// Term is one operand of a result formula.
type Term struct {
	// Name is a panel id or AdjustmentsTerm.
	Name string
	// Negative is true for a subtracted term.
	Negative bool
}

// ParseFormula parses a result formula: operands separated by + and -, with an
// optional leading sign. Operands are panel ids or the word "adjustments".
//
//	A + B + C - adjustments
func ParseFormula(src string) ([]Term, error) {
	toks, err := tokenize(src)
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 {
		return nil, fmt.Errorf("formula is empty")
	}
	var terms []Term
	expectOperand := true
	negative := false
	for i, t := range toks {
		switch t {
		case "+", "-":
			if !expectOperand {
				// binary operator between operands
				negative = t == "-"
				expectOperand = true
				continue
			}
			if i == 0 {
				negative = t == "-"
				continue
			}
			return nil, fmt.Errorf("unexpected %q in formula", t)
		default:
			if !expectOperand {
				return nil, fmt.Errorf("missing operator before %q", t)
			}
			terms = append(terms, Term{Name: t, Negative: negative})
			expectOperand = false
			negative = false
		}
	}
	if expectOperand {
		return nil, fmt.Errorf("formula ends with an operator")
	}
	return terms, nil
}

func tokenize(src string) ([]string, error) {
	var toks []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			toks = append(toks, cur.String())
			cur.Reset()
		}
	}
	for _, r := range src {
		switch {
		case r == '+' || r == '-':
			flush()
			toks = append(toks, string(r))
		case unicode.IsSpace(r):
			flush()
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			cur.WriteRune(r)
		default:
			return nil, fmt.Errorf("unexpected character %q in formula", r)
		}
	}
	flush()
	return toks, nil
}
