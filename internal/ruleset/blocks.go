package ruleset

import (
	"maps"
	"slices"
)

// dataKind is what flows between an input kind and the aggregation steps.
type dataKind string

const (
	dataScores     dataKind = "scores"
	dataMarks      dataKind = "timed marks"
	dataChecklists dataKind = "checklists"
	dataElements   dataKind = "confirmed elements"
	dataValue      dataKind = "a component value"
)

// inputKinds is the closed set of input kinds the engine implements, with what
// each produces (design.md section 4.2).
var inputKinds = map[string]dataKind{
	InputScore:      dataScores,
	InputTimedMarks: dataMarks,
	InputChecklist:  dataChecklists,
}

// aggregationKinds is the closed set of aggregations the engine implements,
// with what each consumes and produces.
var aggregationKinds = map[string]struct{ in, out dataKind }{
	AggTrimmedMean:      {dataScores, dataValue},
	AggTimedAgreement:   {dataMarks, dataValue},
	AggElementAgreement: {dataChecklists, dataElements},
	AggCappedSum:        {dataElements, dataValue},
}

// aggregationFields lists, per aggregation kind, the parameter fields it uses.
// Any other parameter set on the step is a problem.
var aggregationFields = map[string][]string{
	AggTrimmedMean:      {"drop", "rounding"},
	AggTimedAgreement:   {"window", "minimum", "base"},
	AggElementAgreement: {"minimum", "untouched"},
	AggCappedSum:        {"caps", "positional", "connection-depends-on-techniques", "mismatch-voids-technique", "each-combination-once", "rounding"},
}

// InputKinds returns the input kinds the engine implements.
func InputKinds() []string { return slices.Sorted(maps.Keys(inputKinds)) }

// AggregationKinds returns the aggregation kinds the engine implements.
func AggregationKinds() []string { return slices.Sorted(maps.Keys(aggregationKinds)) }

// setFields returns the names of the parameter fields set on an aggregation.
func (a Aggregation) setFields() []string {
	var out []string
	if a.Drop != nil {
		out = append(out, "drop")
	}
	if a.Rounding != nil {
		out = append(out, "rounding")
	}
	if a.Window != 0 {
		out = append(out, "window")
	}
	if a.Minimum != nil {
		out = append(out, "minimum")
	}
	if a.Base != nil {
		out = append(out, "base")
	}
	if a.Untouched != "" {
		out = append(out, "untouched")
	}
	if a.Caps != nil {
		out = append(out, "caps")
	}
	if a.Positional != nil {
		out = append(out, "positional")
	}
	if a.ConnectionDependsOnTechniques != nil {
		out = append(out, "connection-depends-on-techniques")
	}
	if a.MismatchVoidsTechnique != nil {
		out = append(out, "mismatch-voids-technique")
	}
	if a.EachCombinationOnce != nil {
		out = append(out, "each-combination-once")
	}
	return out
}
