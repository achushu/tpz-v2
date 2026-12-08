package catalog

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
)

// exampleOrigin is the instant example timed marks count from.
var exampleOrigin = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// RunExamples computes every worked example in the definition and reports
// each whose result or components differ from what it expects, as problems
// located at the example (3.4).
func RunExamples(def *ruleset.Definition) ruleset.Problems {
	var ps ruleset.Problems
	for i, ex := range def.Examples {
		path := fmt.Sprintf("examples[%d]", i)
		in, err := exampleInputs(def, ex)
		if err != nil {
			ps = append(ps, ruleset.Problem{Path: path + ".inputs", Message: err.Error()})
			continue
		}
		res, err := engine.Compute(def, in)
		if err != nil {
			ps = append(ps, ruleset.Problem{Path: path, Message: fmt.Sprintf("%q cannot be computed: %v", ex.Name, err)})
			continue
		}
		if res.Final == nil {
			ps = append(ps, ruleset.Problem{Path: path + ".expect.result", Message: fmt.Sprintf("%q gives no result: waiting on %s", ex.Name, strings.Join(res.Missing, ", "))})
			continue
		}
		if !res.Final.Equal(ex.Expect.Result) {
			ps = append(ps, ruleset.Problem{Path: path + ".expect.result", Message: fmt.Sprintf("%q gives %s, not %s:\n  %s", ex.Name, res.Final, ex.Expect.Result, strings.Join(res.Explain(def), "\n  "))})
		}
		ids := make([]string, 0, len(ex.Expect.Components))
		for id := range ex.Expect.Components {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			want := ex.Expect.Components[id]
			c, ok := res.Components[id]
			switch {
			case !ok:
				ps = append(ps, ruleset.Problem{Path: path + ".expect.components." + id, Message: fmt.Sprintf("%q has no %s component", ex.Name, id)})
			case !c.Value.Equal(want):
				ps = append(ps, ruleset.Problem{Path: path + ".expect.components." + id, Message: fmt.Sprintf("%q gives %s = %s, not %s", ex.Name, id, c.Value, want)})
			}
		}
	}
	return ps
}

// exampleInputs turns an example's loosely typed inputs into engine inputs.
func exampleInputs(def *ruleset.Definition, ex ruleset.Example) (engine.Inputs, error) {
	in := engine.Inputs{
		Style:      ex.Style,
		Declared:   ex.Declared,
		PanelSizes: ex.PanelSizes,
		Scores:     map[string][]engine.Score{},
		Marks:      map[string][]engine.Mark{},
		Checklists: map[string][]engine.Checklist{},
	}
	for _, a := range ex.Adjustments {
		in.Adjustments = append(in.Adjustments, engine.Adjustment{Code: a.Code, Value: a.Value, Reason: a.Reason})
	}
	ids := make([]string, 0, len(ex.Inputs))
	for id := range ex.Inputs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := def.Panel(id)
		if p == nil {
			return in, fmt.Errorf("no panel is called %q", id)
		}
		byPosition := ex.Inputs[id]
		keys := make([]string, 0, len(byPosition))
		for k := range byPosition {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			pos, err := parsePosition(key)
			if err != nil {
				return in, fmt.Errorf("%s: %v", id, err)
			}
			raw := byPosition[key]
			switch p.Input {
			case ruleset.InputScore:
				v, err := parseDecimal(raw)
				if err != nil {
					return in, fmt.Errorf("%s position %s: score %v", id, key, err)
				}
				in.Scores[id] = append(in.Scores[id], engine.Score{Position: pos, Value: v})
			case ruleset.InputTimedMarks:
				items, ok := raw.([]any)
				if !ok {
					return in, fmt.Errorf("%s position %s: marks must be a list of { at, code }", id, key)
				}
				for i, it := range items {
					m, ok := it.(map[string]any)
					if !ok {
						return in, fmt.Errorf("%s position %s: mark %d must be { at, code }", id, key, i+1)
					}
					at, ok := m["at"].(string)
					if !ok {
						return in, fmt.Errorf("%s position %s: mark %d needs at: a duration", id, key, i+1)
					}
					d, err := time.ParseDuration(at)
					if err != nil {
						return in, fmt.Errorf("%s position %s: mark %d: %v", id, key, i+1, err)
					}
					mark := engine.Mark{ID: fmt.Sprintf("%s-%d", key, i+1), Position: pos, At: exampleOrigin.Add(d)}
					if c, ok := m["code"]; ok && c != nil {
						mark.Code = ruleset.Code(stringOf(c))
					}
					in.Marks[id] = append(in.Marks[id], mark)
				}
			case ruleset.InputChecklist:
				items, ok := raw.([]any)
				if !ok {
					return in, fmt.Errorf("%s position %s: a checklist is a list of findings", id, key)
				}
				cl := engine.Checklist{Position: pos}
				for _, it := range items {
					s := stringOf(it)
					if s == "untouched" {
						s = ""
					}
					cl.Outcomes = append(cl.Outcomes, engine.Outcome(s))
				}
				in.Checklists[id] = append(in.Checklists[id], cl)
			}
		}
	}
	return in, nil
}

func parsePosition(key string) (engine.Position, error) {
	if key == "head" {
		return engine.HeadPosition, nil
	}
	n, err := strconv.Atoi(key)
	if err != nil || n < 1 {
		return engine.Position{}, fmt.Errorf("position %q must be 1, 2, … or head", key)
	}
	return engine.Pos(n), nil
}

func parseDecimal(v any) (decimal.Decimal, error) {
	switch x := v.(type) {
	case string:
		return decimal.NewFromString(x)
	case json.Number:
		return decimal.NewFromString(x.String())
	case float64:
		return decimal.NewFromFloat(x), nil
	case int:
		return decimal.NewFromInt(int64(x)), nil
	}
	return decimal.Zero, fmt.Errorf("%v is not a number", v)
}

func stringOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	default:
		return fmt.Sprint(v)
	}
}
