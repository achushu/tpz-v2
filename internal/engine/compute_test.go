package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"pgregory.net/rapid"

	"tpz/internal/ruleset"
)

func loadFixture(t *testing.T, name string) *ruleset.Definition {
	t.Helper()
	def, err := ruleset.LoadFile(filepath.Join("..", "ruleset", "testdata", "valid", name))
	if err != nil {
		t.Fatal(err)
	}
	return def
}

func uswuScores(values ...string) map[string][]Score {
	return map[string][]Score{"score": scores(values...)}
}

func TestComputeUSWU(t *testing.T) {
	def := loadFixture(t, "uswu-like.yaml")
	res, err := Compute(def, Inputs{Scores: uswuScores("8.5", "8.7", "8.6", "9.0", "8.2")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Final == nil || res.Final.StringFixed(2) != "8.60" || res.Components["score"].Value.StringFixed(3) != "8.600" {
		t.Errorf("%+v", res)
	}
	if res.RulesetID != "uswu-ten-point-test" || res.RulesetVersion != 1 {
		t.Errorf("ruleset %s v%d", res.RulesetID, res.RulesetVersion)
	}

	// Four judges and the head judge's own score, with an adjustment.
	in := Inputs{
		Scores:      map[string][]Score{"score": append(scores("8.5", "8.7", "8.6", "9.0"), Score{Position: HeadPosition, Value: d("8.2")})},
		Adjustments: []Adjustment{{Code: "1", Value: d("0.1"), Reason: "Stepped out"}},
	}
	res, err = Compute(def, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Final.StringFixed(2) != "8.50" || res.Components["score"].Scores.Count != 5 || res.AdjustmentTotal.String() != "0.1" {
		t.Errorf("%+v", res)
	}
	lines := res.Explain(def)
	if !strings.Contains(strings.Join(lines, "\n"), "dropped low 8.2@head") || !strings.Contains(lines[len(lines)-1], "result: 8.50") {
		t.Errorf("explanation:\n%s", strings.Join(lines, "\n"))
	}
}

func TestComputeNoScoresIsNoResult(t *testing.T) {
	def := loadFixture(t, "uswu-like.yaml")
	res, err := Compute(def, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Final != nil || len(res.Missing) != 1 || res.Missing[0] != "score" {
		t.Errorf("%+v", res)
	}
	if lines := res.Explain(def); !strings.Contains(lines[len(lines)-1], "no result") {
		t.Errorf("%v", lines)
	}
	// A result of zero is a result (10.8).
	res, err = Compute(def, Inputs{Scores: uswuScores("0.00", "0.00", "0.00", "0.00")})
	if err != nil || res.Final == nil || !res.Final.IsZero() {
		t.Errorf("%+v %v", res, err)
	}
}

func TestComputeRejectsBadInputs(t *testing.T) {
	def := loadFixture(t, "uswu-like.yaml")
	if _, err := Compute(def, Inputs{Scores: uswuScores("10.01")}); err == nil {
		t.Error("score above the range accepted")
	}
	if _, err := Compute(def, Inputs{Scores: uswuScores("8.555")}); err == nil {
		t.Error("score off the increment accepted")
	}
	if _, err := Compute(def, Inputs{Scores: uswuScores("8.5"), Adjustments: []Adjustment{{Value: d("0.015")}}}); err == nil {
		t.Error("adjustment off the increment accepted")
	}
	// Adjustments are unlimited otherwise (11.4): large and negative are fine.
	res, err := Compute(def, Inputs{Scores: uswuScores("8.5"), Adjustments: []Adjustment{{Value: d("5.00")}, {Value: d("-0.50")}}})
	if err != nil || res.Final.StringFixed(2) != "4.00" {
		t.Errorf("%v %v", res, err)
	}
	iwuf := loadFixture(t, "iwuf-like.yaml")
	in := Inputs{Scores: map[string][]Score{"B": {{Position: HeadPosition, Value: d("2.5")}}, "A": {{Position: HeadPosition, Value: d("1")}}}}
	if _, err := Compute(iwuf, in); err == nil {
		t.Error("head judge score on a non-head panel accepted")
	}
}

func iwufInputs() Inputs {
	return Inputs{
		Style:    "changquan",
		Declared: []string{"312A+1 312B", "323C", "312A", "312B+1"},
		Marks: map[string][]Mark{"A": {
			{ID: "a", Position: Pos(1), At: origin.Add(12 * time.Second), Code: "10"},
			{ID: "b", Position: Pos(2), At: origin.Add(13500 * time.Millisecond), Code: "10"},
		}},
		Scores: map[string][]Score{"B": append(scores("2.60", "2.70", "2.65", "2.80", "2.50"), Score{Position: HeadPosition, Value: d("2.70")})},
		Checklists: map[string][]Checklist{"C": {
			list(1, "ccccccc"), list(2, "ccccccc"), list(3, "ccccccc"),
		}},
		Adjustments: []Adjustment{{Code: "86", Value: d("0.5"), Reason: "No music"}},
	}
}

func TestComputeIWUF(t *testing.T) {
	def := loadFixture(t, "iwuf-like.yaml")
	res, err := Compute(def, iwufInputs())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "4.9", "B": "2.663", "C": "1.65"}
	for id, w := range want {
		if got := res.Components[id].Value; got.String() != d(w).String() {
			t.Errorf("%s = %s, want %s", id, got, w)
		}
	}
	if res.Final == nil || res.Final.StringFixed(2) != "8.71" || res.StyleGroup != "changquan" {
		t.Errorf("final %v style %q", res.Final, res.StyleGroup)
	}
	text := strings.Join(res.Explain(def), "\n")
	for _, want := range []string{"code 10 −0.1: positions 1, 2 agreed", "312A+1 (0.1) confirmed: earned 0.1", "adjustment 86: 0.5 (No music)", "result: 8.71"} {
		if !strings.Contains(text, want) {
			t.Errorf("explanation lacks %q:\n%s", want, text)
		}
	}
}

// 11.3: a head judge's code from the A panel's table is a deduction of the A
// score, made without agreement; a choreography code stays an adjustment of
// the result. The result is the same either way; the component is not.
func TestHeadJudgeCodeCountsOnItsPanel(t *testing.T) {
	def := loadFixture(t, "iwuf-like.yaml")
	in := iwufInputs()
	in.Adjustments = append(in.Adjustments,
		Adjustment{Code: "72", Value: d("0.3"), Reason: "72 Fall"},
		Adjustment{Value: d("0.1"), Reason: "Over time"})
	res, err := Compute(def, in)
	if err != nil {
		t.Fatal(err)
	}
	a := res.Components["A"]
	// Base 5.0, less code 10 agreed by positions 1 and 2 (0.1), less the head judge's 72 (0.3).
	if a.Value.String() != d("4.6").String() || a.Marks.Deductions.String() != d("0.4").String() {
		t.Errorf("A = %s with %s in deductions", a.Value, a.Marks.Deductions)
	}
	if hj := a.Marks.HeadJudge; len(hj) != 1 || hj[0].Code != "72" || hj[0].Value.String() != "0.3" {
		t.Errorf("head judge's deductions %+v", hj)
	}
	if codes := a.Marks.StandingCodes(); len(codes) != 2 || codes[0] != "10" || codes[1] != "72" {
		t.Errorf("standing codes %v", codes)
	}
	// Off the result: No music (0.5) and the time deduction (0.1), not the fall.
	if res.AdjustmentTotal.String() != d("0.6").String() {
		t.Errorf("adjustment total %s", res.AdjustmentTotal)
	}
	if got := []string{res.Adjustments[0].Panel, res.Adjustments[1].Panel, res.Adjustments[2].Panel}; got[0] != "" || got[1] != "A" || got[2] != "" {
		t.Errorf("adjustments count on %q", got)
	}
	// 8.71 less 0.3 and 0.1, wherever each is taken off.
	if res.Final == nil || res.Final.StringFixed(2) != "8.31" {
		t.Errorf("final %v", res.Final)
	}
	text := strings.Join(res.Explain(def), "\n")
	for _, want := range []string{"A: 4.6 = base 5 less 0.4 in deductions", "code 72 −0.3: head judge", "adjustment 86: 0.5 (No music)", "adjustment: 0.1 (Over time)"} {
		if !strings.Contains(text, want) {
			t.Errorf("explanation lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "adjustment 72") {
		t.Errorf("the head judge's panel deduction is listed as an adjustment:\n%s", text)
	}
	// A code typed in the other case is the same code (8.2).
	in.Adjustments = []Adjustment{{Code: "70a", Value: d("0.05")}}
	if res, err = Compute(def, in); err != nil || res.Components["A"].Value.String() != d("4.85").String() || !res.AdjustmentTotal.IsZero() {
		t.Errorf("70a: A %v total %v err %v", res.Components["A"].Value, res.AdjustmentTotal, err)
	}

	// Where the A panel names the head judge's choreography table in its
	// head-judge-codes, as the shipped IWUF definitions do, those codes come
	// off the A score too; an amount with a reason still comes off the result.
	src, err := os.ReadFile(filepath.Join("..", "ruleset", "testdata", "valid", "iwuf-like.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	named, err := ruleset.Load([]byte(strings.Replace(string(src), "codes: a-deductions\n", "codes: a-deductions\n    head-judge-codes: [choreography]\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	in = iwufInputs() // code 10 agreed (0.1) and the head judge's 86, No music (0.5)
	in.Adjustments = append(in.Adjustments, Adjustment{Value: d("0.1"), Reason: "Over time"})
	if res, err = Compute(named, in); err != nil {
		t.Fatal(err)
	}
	a = res.Components["A"]
	if a.Value.String() != d("4.4").String() || len(a.Marks.HeadJudge) != 1 || a.Marks.HeadJudge[0].Code != "86" || res.AdjustmentTotal.String() != "0.1" {
		t.Errorf("A = %s, head judge's %+v, adjustment total %s", a.Value, a.Marks.HeadJudge, res.AdjustmentTotal)
	}
	if res.Final == nil || res.Final.StringFixed(2) != "8.61" { // 8.71 less the 0.1
		t.Errorf("final %v", res.Final)
	}
	text = strings.Join(res.Explain(named), "\n")
	if !strings.Contains(text, "code 86 −0.5: head judge") || strings.Contains(text, "adjustment 86") {
		t.Errorf("explanation:\n%s", text)
	}
}

// 9.4: no valid declaration → difficulty zero, and the problem is carried.
func TestComputeInvalidDeclaration(t *testing.T) {
	def := loadFixture(t, "iwuf-like.yaml")
	in := iwufInputs()
	in.Declared = []string{"312A+9Z", "", "", ""}
	in.Checklists = nil
	res, err := Compute(def, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.DeclarationProblem == nil || res.Declaration != nil {
		t.Fatalf("problem %v declaration %v", res.DeclarationProblem, res.Declaration)
	}
	c := res.Components["C"]
	if !c.Value.IsZero() || c.Elements != nil {
		t.Errorf("C = %+v", c)
	}
	// A 4.9 + B 2.663 + C 0 − 0.5 = 7.063 → 7.06.
	if res.Final == nil || res.Final.StringFixed(2) != "7.06" {
		t.Errorf("final %v", res.Final)
	}
	if lines := res.Explain(def); !strings.Contains(lines[0], "No valid declaration") || !strings.Contains(lines[0], "9Z") {
		t.Errorf("%v", lines)
	}
	// Nothing declared at all is also invalid for a ruleset with declared content.
	in.Declared = nil
	res, err = Compute(def, in)
	if err != nil || res.DeclarationProblem == nil {
		t.Errorf("%v %v", res, err)
	}
	// A valid declaration with no checklists yet confirms nothing: zero, but valid.
	in = iwufInputs()
	in.Checklists = nil
	res, err = Compute(def, in)
	if err != nil || res.DeclarationProblem != nil || !res.Components["C"].Value.IsZero() || res.Components["C"].Elements == nil {
		t.Errorf("%+v %v", res, err)
	}
}

func TestCompareUSWU(t *testing.T) {
	def := loadFixture(t, "uswu-like.yaml")
	a, _ := Compute(def, Inputs{Scores: uswuScores("8.5", "8.6", "8.6", "8.7")}) // 8.600, spread 0.2
	b, _ := Compute(def, Inputs{Scores: uswuScores("8.4", "8.6", "8.6", "8.8")}) // 8.600, spread 0.4
	c, _ := Compute(def, Inputs{Scores: uswuScores("8.5", "8.6", "8.7", "8.7")}) // 8.625 → 8.63
	if cmp := Compare(def, c, a); cmp.Order >= 0 || cmp.DecidedBy != 0 {
		t.Errorf("higher result should rank first: %+v", cmp)
	}
	if cmp := Compare(def, a, b); cmp.Order >= 0 || cmp.DecidedBy != 1 {
		t.Errorf("lower spread should rank first: %+v", cmp)
	}
	if cmp := Compare(def, b, a); cmp.Order <= 0 {
		t.Errorf("comparison not antisymmetric: %+v", cmp)
	}
	if cmp := Compare(def, a, a); cmp.Order != 0 || cmp.DecidedBy != -1 {
		t.Errorf("identical results should tie: %+v", cmp)
	}
}

func TestCompareIWUF(t *testing.T) {
	def := loadFixture(t, "iwuf-like.yaml")
	base := iwufInputs()
	a, err := Compute(def, base)
	if err != nil {
		t.Fatal(err)
	}
	// Same final, lower C (a connection failed) but higher B: C decides first.
	in := iwufInputs()
	in.Checklists["C"] = []Checklist{list(1, "cfccccc"), list(2, "cfccccc"), list(3, "cfccccc")}
	in.Scores["B"] = append(scores("2.70", "2.80", "2.75", "2.90", "2.60"), Score{Position: HeadPosition, Value: d("2.80")})
	b, err := Compute(def, in)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Final.Equal(*b.Final) {
		t.Fatalf("test needs equal finals: %s vs %s", a.Final, b.Final)
	}
	if cmp := Compare(def, a, b); cmp.Order >= 0 || cmp.DecidedBy != 1 {
		t.Errorf("higher C should rank first: %+v", cmp)
	}
	// Same final and C, different grade profile: more C-grade elements wins.
	in = iwufInputs()
	in.Declared = []string{"323C 323C", "312A+1", "", "312B+1 312A"} // techniques 0.4+0.4+0.2+0.3+0.2 = 1.5 → 1.4 capped; connections 0.25
	hi, err := Compute(def, in)
	if err != nil {
		t.Fatal(err)
	}
	if !hi.Final.Equal(*a.Final) || !hi.Components["C"].Value.Equal(a.Components["C"].Value) {
		t.Fatalf("test needs equal final and C: %s/%s vs %s/%s", hi.Final, hi.Components["C"].Value, a.Final, a.Components["C"].Value)
	}
	if cmp := Compare(def, hi, a); cmp.Order >= 0 || cmp.DecidedBy != 2 {
		t.Errorf("higher grade profile should rank first: %+v", cmp)
	}
	// Identical: tied after every step.
	if cmp := Compare(def, a, a); cmp.Order != 0 || cmp.DecidedBy != -1 {
		t.Errorf("%+v", cmp)
	}
}

func TestCompareGradeProfiles(t *testing.T) {
	order := []string{"A", "B", "C", "D"}
	cases := []struct {
		a, b string
		want int
	}{
		{"CA", "BBB", 1},  // a C beats any number of Bs
		{"CC", "C", 1},    // more at the top grade
		{"BB", "BB", 0},   // equal
		{"", "A", -1},     // something beats nothing
		{"DA", "CCCC", 1}, // one D beats four Cs
		{"CB", "CA", 1},   // equal at C, then B beats A
	}
	for _, c := range cases {
		if got := CompareGradeProfiles(order, strings.Split(c.a, ""), strings.Split(c.b, "")); got != c.want {
			t.Errorf("%q vs %q = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// 10.2: the whole result is invariant under the order inputs arrived in.
func TestComputePermutationInvariant(t *testing.T) {
	def := loadFixture(t, "iwuf-like.yaml")
	codes := []string{"10", "70A", "72", ""}
	rapid.Check(t, func(rt *rapid.T) {
		in := Inputs{Style: "changquan", Declared: []string{"312A+1 312B", "323C", "312A", "312B+1"},
			Scores: map[string][]Score{}, Marks: map[string][]Mark{}, Checklists: map[string][]Checklist{}}
		nb := rapid.IntRange(1, 6).Draw(rt, "b")
		for i := 1; i <= nb; i++ {
			pos := Pos(i)
			if i == 6 {
				pos = HeadPosition
			}
			in.Scores["B"] = append(in.Scores["B"], Score{Position: pos, Value: decimal.New(rapid.Int64Range(0, 300).Draw(rt, "bv"), -2)})
		}
		for i := 0; i < rapid.IntRange(0, 8).Draw(rt, "marks"); i++ {
			in.Marks["A"] = append(in.Marks["A"], Mark{ID: rapid.StringMatching(`m[0-9]{3}`).Draw(rt, "id"), Position: Pos(rapid.IntRange(1, 3).Draw(rt, "ap")),
				At: origin.Add(time.Duration(rapid.IntRange(0, 600).Draw(rt, "tenths")) * 100 * time.Millisecond), Code: ruleset.Code(rapid.SampledFrom(codes).Draw(rt, "code"))})
		}
		for _, p := range rapid.Permutation([]int{1, 2, 3}).Draw(rt, "cpos")[:rapid.IntRange(0, 3).Draw(rt, "nc")] {
			cl := Checklist{Position: Pos(p)}
			for i := 0; i < 7; i++ {
				cl.Outcomes = append(cl.Outcomes, rapid.SampledFrom([]Outcome{Confirmed, Failed, Untouched}).Draw(rt, "o"))
			}
			in.Checklists["C"] = append(in.Checklists["C"], cl)
		}
		want, err := Compute(def, in)
		if err != nil {
			rt.Fatal(err)
		}
		shuffled := in
		shuffled.Scores = map[string][]Score{"B": rapid.Permutation(in.Scores["B"]).Draw(rt, "ps")}
		shuffled.Marks = map[string][]Mark{"A": rapid.Permutation(in.Marks["A"]).Draw(rt, "pm")}
		shuffled.Checklists = map[string][]Checklist{"C": rapid.Permutation(in.Checklists["C"]).Draw(rt, "pc")}
		got, err := Compute(def, shuffled)
		if err != nil {
			rt.Fatal(err)
		}
		if !got.Final.Equal(*want.Final) {
			rt.Fatalf("final %s vs %s", got.Final, want.Final)
		}
		for id := range want.Components {
			if !got.Components[id].Value.Equal(want.Components[id].Value) {
				rt.Fatalf("component %s changed", id)
			}
		}
		if strings.Join(got.Explain(def), "\n") != strings.Join(want.Explain(def), "\n") {
			rt.Fatalf("explanation changed with arrival order")
		}
	})
}
