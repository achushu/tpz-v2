package engine

import (
	"fmt"
	"strings"

	"tpz/internal/ruleset"
)

// Explain renders how the result was reached as plain lines (10.7): which
// scores were dropped, which marks agreed, which deductions the head judge
// made by code, which elements were confirmed, and each adjustment. It is for the head judge's view and for tests; the apps
// render the same facts from the structured components.
func (r *Result) Explain(def *ruleset.Definition) []string {
	var lines []string
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }

	if r.DeclarationProblem != nil {
		add("No valid declaration: %s. Difficulty counts as zero.", r.DeclarationProblem.Error())
	}
	for _, p := range def.Panels {
		c, ok := r.Components[p.ID]
		if !ok {
			add("%s: no scores yet", p.ID)
			continue
		}
		switch {
		case c.Scores != nil:
			s := c.Scores
			add("%s: %s from %d scores, mean of %s", p.ID, s.Value, s.Count, scoreList(s.Kept))
			if s.DropCount > 0 {
				add("  dropped low %s, dropped high %s", scoreList(s.DroppedLow), scoreList(s.DroppedHigh))
			}
		case c.Marks != nil:
			m := c.Marks
			add("%s: %s = base %s less %s in deductions (%d of %d must agree)", p.ID, m.Value, m.Base, m.Deductions, m.Minimum, m.Size)
			for _, g := range m.Groups {
				var seats []string
				for _, mk := range g.Marks {
					seats = append(seats, mk.Position.String())
				}
				if g.Stands {
					add("  code %s −%s: positions %s agreed", g.Code, g.Value, strings.Join(seats, ", "))
				} else {
					add("  code %s from position %s: no agreement", g.Code, seats[0])
				}
			}
			if len(m.Uncoded) > 0 {
				add("  %d mark(s) without a code ignored", len(m.Uncoded))
			}
			for _, h := range m.HeadJudge {
				add("  code %s −%s: head judge", h.Code, h.Value)
			}
		case c.Elements != nil:
			e := c.Elements
			add("%s: %s from the declared sheet", p.ID, e.Value)
			for _, el := range e.Elements {
				line := fmt.Sprintf("  %s (%s) %s", el.Code, el.Declared, el.Status)
				if el.VoidedBy != nil {
					line += " by " + string(el.VoidedBy.Code)
				}
				if el.Status == StatusConfirmed {
					line += fmt.Sprintf(": earned %s", el.Earned)
					if el.LostToCap.Sign() > 0 {
						line += fmt.Sprintf(" (%s over the cap)", el.LostToCap)
					}
				}
				add("%s", line)
			}
		default:
			add("%s: %s", p.ID, c.Value)
		}
	}
	for _, a := range r.Adjustments {
		if a.Panel != "" {
			continue // shown with its panel, whose deduction it is
		}
		if a.Code != "" {
			add("adjustment %s: %s (%s)", a.Code, a.Value, a.Reason)
		} else {
			add("adjustment: %s (%s)", a.Value, a.Reason)
		}
	}
	if r.Final != nil {
		add("result: %s (%s)", r.Final.StringFixed(int32(def.Result.Rounding.Places)), def.Result.Formula)
	} else {
		add("no result: waiting on %s", strings.Join(r.Missing, ", "))
	}
	return lines
}

func scoreList(scores []Score) string {
	parts := make([]string, len(scores))
	for i, s := range scores {
		parts[i] = fmt.Sprintf("%s@%s", s.Value, s.Position)
	}
	return strings.Join(parts, " ")
}
