package engine

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// limitTable has a code limited for the taiji family alone (05), one with no
// limit (10) and one whose value is not a whole part of its limit (60).
func limitTable() *ruleset.CodeTable {
	limit := d("0.3")
	return &ruleset.CodeTable{Kind: ruleset.TableDeduction, Codes: []ruleset.CodeEntry{
		{Code: "05", Value: d("0.1"), ByStyle: map[string]ruleset.StyleVariant{"taiji": {Limit: &limit}}},
		{Code: "10", Value: d("0.1")},
		{Code: "60", Value: d("0.2"), Limit: &limit},
	}}
}

func limitsFor(table *ruleset.CodeTable, styleGroup string) func(ruleset.Code) *decimal.Decimal {
	return func(code ruleset.Code) *decimal.Decimal {
		if e := table.Find(code); e != nil {
			return e.LimitFor(styleGroup)
		}
		return nil
	}
}

// fourTimes is a code two positions agree on four times, ten seconds apart.
func fourTimes(code string) []Mark {
	var marks []Mark
	for i := 1; i <= 4; i++ {
		marks = append(marks, mk(1, float64(10*i), code), mk(2, float64(10*i)+1, code))
	}
	return marks
}

// IWUF 2024, Table 10-1-3: a limited code takes its limit off the panel and
// no more, however often it stands, and only for the style family the limit
// is given for.
func TestLimitRefusesWhatGoesOverIt(t *testing.T) {
	table := limitTable()
	c, err := TimedAgreement(iwufAStep(), table, 3, fourTimes("05"))
	if err != nil {
		t.Fatal(err)
	}
	c.ApplyLimits(limitsFor(table, "taiji"))
	if c.Deductions.String() != "0.3" || c.Value.String() != "4.7" {
		t.Errorf("deductions %s, value %s", c.Deductions, c.Value)
	}
	for i, g := range c.Groups {
		// Every group stands and keeps its value: the fourth alone counted nothing.
		if !g.Stands || g.Value.String() != "0.1" || g.Refused() != (i == 3) || (g.Counted.Sign() == 0) != (i == 3) {
			t.Errorf("group %d: %+v", i, g)
		}
	}
	if len(c.Limits) != 1 || c.Limits[0].Code != "05" || c.Limits[0].Limit.String() != "0.3" || c.Limits[0].Marked.String() != "0.4" || c.Limits[0].Refused.String() != "0.1" {
		t.Errorf("limits %+v", c.Limits)
	}
	if codes := c.StandingCodes(); len(codes) != 3 {
		t.Errorf("standing codes %v", codes)
	}

	// The same marks in a family the limit is not given for.
	c, _ = TimedAgreement(iwufAStep(), table, 3, fourTimes("05"))
	c.ApplyLimits(limitsFor(table, "changquan"))
	if c.Deductions.String() != "0.4" || c.Value.String() != "4.6" || len(c.Limits) != 0 || len(c.StandingCodes()) != 4 {
		t.Errorf("without the limit: deductions %s, limits %+v", c.Deductions, c.Limits)
	}
	// A code without a limit beside a limited one is not held to it.
	c, _ = TimedAgreement(iwufAStep(), table, 3, append(fourTimes("05"), fourTimes("10")...))
	c.ApplyLimits(limitsFor(table, "taiji"))
	if c.Deductions.String() != "0.7" || len(c.Limits) != 1 {
		t.Errorf("a limited and an unlimited code: deductions %s, limits %+v", c.Deductions, c.Limits)
	}
}

// The head judge's deductions count toward a code's limit after the judges'
// (decision 1 of the rules audit), and a deduction the limit has room for in
// part takes that part.
func TestLimitCountsTheHeadJudgesAndTakesAPart(t *testing.T) {
	table := limitTable()
	c, err := TimedAgreement(iwufAStep(), table, 3, []Mark{mk(1, 10, "60"), mk(2, 11, "60")})
	if err != nil {
		t.Fatal(err)
	}
	c.AddHeadJudge("h1", "60", d("0.2"))
	c.AddHeadJudge("h2", "60", d("0.2"))
	c.AddHeadJudge("h3", "10", d("0.1"))
	c.ApplyLimits(limitsFor(table, ""))
	// 0.2 agreed; 0.1 of the head judge's first is under the limit of 0.3, and
	// nothing of the second; code 10 has no limit.
	if c.Deductions.String() != "0.4" || c.Value.String() != "4.6" {
		t.Errorf("deductions %s, value %s", c.Deductions, c.Value)
	}
	if h := c.HeadJudge; h[0].Counted.String() != "0.1" || h[0].Refused() || h[0].Value.String() != "0.2" || !h[1].Refused() || h[2].Counted.String() != "0.1" {
		t.Errorf("head judge's %+v", h)
	}
	if len(c.Limits) != 1 || c.Limits[0].Marked.String() != "0.6" || c.Limits[0].Refused.String() != "0.3" {
		t.Errorf("limits %+v", c.Limits)
	}
	if codes := c.StandingCodes(); len(codes) != 3 || codes[0] != "60" || codes[1] != "60" || codes[2] != "10" {
		t.Errorf("standing codes %v", codes)
	}
	// Applied again it gives the same: it counts from the values, not from
	// what it left before.
	c.ApplyLimits(limitsFor(table, ""))
	if c.Deductions.String() != "0.4" || len(c.Limits) != 1 {
		t.Errorf("applied twice: deductions %s, limits %+v", c.Deductions, c.Limits)
	}
}

// A table without limits is aggregated as it was before there were any.
func TestNoLimitChangesNothing(t *testing.T) {
	c := agree(t, fourTimes("10")...)
	before := c.Deductions
	c.AddHeadJudge("h", "71", d("0.3"))
	c.ApplyLimits(limitsFor(aTable(), "taiji"))
	if !c.Deductions.Equal(before.Add(d("0.3"))) || c.Value.String() != "4.3" || c.Limits != nil || len(c.StandingCodes()) != 5 {
		t.Errorf("deductions %s, limits %+v", c.Deductions, c.Limits)
	}
}

// The shipped definition end to end: four agreed 05 deductions and the head
// judge's own in a taiji routine take 0.3 off the A score, and the
// explanation says what was not taken (10.7).
func TestTaijiLimitInTheShippedDefinition(t *testing.T) {
	def := iwufDefinition(t)
	in := Inputs{Style: "taijiquan", Declared: []string{"", "", "", ""},
		Marks:       map[string][]Mark{"A": fourTimes("05")},
		Scores:      map[string][]Score{"B": {{Position: Pos(1), Value: d("2.50")}}},
		Adjustments: []Adjustment{{ID: "h", Code: "05", Value: d("0.1"), Reason: "05"}},
	}
	res, err := Compute(def, in)
	if err != nil {
		t.Fatal(err)
	}
	if a := res.Components["A"]; a.Value.String() != "4.7" || res.Final.String() != "7.2" {
		t.Errorf("A %s, final %s", a.Value, res.Final)
	}
	lines := strings.Join(res.Explain(def), "\n")
	for _, want := range []string{
		"code 05 −0.1: positions 1, 2 agreed, not taken: the code's limit was reached",
		"code 05 −0.1: head judge, not taken: the code's limit was reached",
		"code 05: at most 0.3 in one routine; 0.2 of the 0.5 above not taken",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("the explanation lacks %q:\n%s", want, lines)
		}
	}
	// The limit is the taiji family's.
	in.Style = "changquan"
	if res, err = Compute(def, in); err != nil || res.Components["A"].Value.String() != "4.5" {
		t.Errorf("changquan: %v %v", res, err)
	}
}
