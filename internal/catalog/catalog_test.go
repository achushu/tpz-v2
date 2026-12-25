package catalog

import (
	"reflect"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
)

// Every shipped definition loads and its worked examples produce their
// expected results (3.2, 3.4). This is the build-time run design §13 asks for.
func TestShippedDefinitionsLoad(t *testing.T) {
	defs, err := Shipped()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"uswu-ten-point": false, "iwuf-2024": false, "iwuf-2024-ab": false}
	for _, d := range defs {
		if _, ok := want[d.ID]; !ok {
			t.Errorf("unexpected shipped definition %q", d.ID)
		}
		want[d.ID] = true
		if len(d.Examples) == 0 {
			t.Errorf("%s ships no worked examples", d.ID)
		}
	}
	for id, seen := range want {
		if !seen {
			t.Errorf("%s is not shipped", id)
		}
	}
}

func shipped(t *testing.T, id string) *ruleset.Definition {
	t.Helper()
	defs, err := Shipped()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range defs {
		if d.ID == id {
			return d
		}
	}
	t.Fatalf("no shipped definition %q", id)
	return nil
}

// The two IWUF definitions take their tables from one source (design §4.4);
// this catches drift between them.
func TestIWUFTablesDoNotDrift(t *testing.T) {
	a, b := shipped(t, "iwuf-2024"), shipped(t, "iwuf-2024-ab")
	if !reflect.DeepEqual(a.CodeTables["a-deductions"], b.CodeTables["a-deductions"]) {
		t.Error("a-deductions differ between iwuf-2024 and iwuf-2024-ab")
	}
	if !reflect.DeepEqual(a.CodeTables["choreography"], b.CodeTables["choreography"]) {
		t.Error("choreography tables differ between iwuf-2024 and iwuf-2024-ab")
	}
	if !reflect.DeepEqual(a.StyleGroups, b.StyleGroups) {
		t.Error("style groups differ between iwuf-2024 and iwuf-2024-ab")
	}
}

// The hint for a deduction code is the technique it belongs to, per style
// family where the tables name one (8.2).
func TestIWUFTechniques(t *testing.T) {
	table := shipped(t, "iwuf-2024").CodeTables["a-deductions"]
	want := map[string]map[string]string{
		"23": {"changquan": "Snap/Spring Kick; Heel Push Kick; Side Kick", "nanquan": "Horizontal Stamping Kick; Heel Push Kick; Tiger Tail Kick", "taiji": "Parting Kick; Heel Kick"},
		"02": {"changquan": "Palm", "nanquan": "Tiger’s Claw", "": "Palm; Tiger’s Claw"},
		"71": {"changquan": ""},
	}
	for i := range table.Codes {
		e := &table.Codes[i]
		for group, text := range want[string(e.Code)] {
			got := e.Technique["en"]
			if v := e.ByStyle[group]; len(v.Technique) > 0 {
				got = v.Technique["en"]
			}
			if got != text {
				t.Errorf("code %s for %q: technique %q, want %q", e.Code, group, got, text)
			}
		}
		delete(want, string(e.Code))
	}
	if len(want) != 0 {
		t.Errorf("codes not in the table: %v", want)
	}
}

// Design §4.4 values, checked as data: panel minimums and sizes (D23), head
// judge panels (D9), pairing (23.13), tie-break orders (D7), A-judge codes (8.2).
func TestShippedValues(t *testing.T) {
	uswu := shipped(t, "uswu-ten-point")
	if !uswu.Pairing || uswu.HeadJudgePanel != "score" || uswu.Panel("score").MinimumPositions != 4 || uswu.Panel("score").DefaultSize != 5 {
		t.Errorf("uswu: pairing %v head %q panel %+v", uswu.Pairing, uswu.HeadJudgePanel, uswu.Panel("score"))
	}
	// The rulebook's General Method of Scoring (D8): the mean is cut off at two places, and the
	// final score is what the deductions leave of it.
	if mean, result := uswu.Panel("score").Aggregation[0].Rounding, uswu.Result.Rounding; uswu.Version != 2 || mean == nil || mean.Places != 2 || mean.Mode != "down" || result.Places != 2 || result.Mode != "down" {
		t.Errorf("uswu v%d: mean rounding %+v, result rounding %+v", uswu.Version, mean, result)
	}
	if got := tieBreakSummary(uswu); got != "result↑ spread(score)↓" {
		t.Errorf("uswu tie-breaks %s", got)
	}

	iwuf := shipped(t, "iwuf-2024")
	if iwuf.Pairing || iwuf.HeadJudgePanel != "B" {
		t.Errorf("iwuf: pairing %v head %q", iwuf.Pairing, iwuf.HeadJudgePanel)
	}
	for _, id := range []string{"A", "C"} {
		p := iwuf.Panel(id)
		if p.MinimumPositions != 3 || p.Sizes.String() != "3" || p.DefaultSize != 3 {
			t.Errorf("iwuf %s: minimum %d sizes %s default %d", id, p.MinimumPositions, p.Sizes, p.DefaultSize)
		}
	}
	if b := iwuf.Panel("B"); b.MinimumPositions != 1 || b.DefaultSize != 5 || b.Sizes.String() != "1+" {
		t.Errorf("iwuf B: %+v", b)
	}
	if got := tieBreakSummary(iwuf); got != "result↑ component(C)↑ grade-profile↑ component(B)↑ lowest-discarded(B)↑" {
		t.Errorf("iwuf tie-breaks %s (Article 14 §5.1)", got)
	}
	if a := iwuf.Panel("A").Aggregation[0]; a.Base.String() != "5" || a.Window.String() != "3s" || a.Minimum[0].Judges != 2 {
		t.Errorf("iwuf A agreement %+v", a)
	}
	if c := iwuf.Panel("C").Aggregation[1]; c.Caps["technique"].String() != "1.4" || c.Caps["connection"].String() != "0.6" || !*c.Positional || !*c.ConnectionDependsOnTechniques || !*c.MismatchVoidsTechnique {
		t.Errorf("iwuf C capped-sum %+v", c)
	}

	ab := shipped(t, "iwuf-2024-ab")
	if ab.Pairing || ab.HeadJudgePanel != "B" || ab.Panel("C") != nil || ab.Declared != nil {
		t.Errorf("iwuf-ab: %+v", ab)
	}
	if got := tieBreakSummary(ab); got != "result↑ component(B)↑ lowest-discarded(B)↑" {
		t.Errorf("iwuf-ab tie-breaks %s (Article 14 §5.2)", got)
	}
	if a := ab.Panel("A").Aggregation[0]; a.Base.String() != "7" {
		t.Errorf("iwuf-ab A base %s", a.Base)
	}
	if ab.Result.Formula != "A + B - adjustments" || iwuf.Result.Formula != "A + B + C - adjustments" {
		t.Errorf("formulas %q %q", ab.Result.Formula, iwuf.Result.Formula)
	}

	// Tables 10-1-1 to 10-1-6: 50 technique codes plus 70A, 70B and 71–79, and
	// the 8 codes of Duilian and Jiti, 90–97 (Tables 10-1-4 and 10-1-5; D13).
	ded := iwuf.CodeTables["a-deductions"]
	var technique, other, group int
	for _, c := range ded.Codes {
		switch {
		case c.Code == "70A" || c.Code == "70B" || (len(c.Code) == 2 && c.Code >= "71" && c.Code <= "79"):
			other++
		case len(c.Code) == 2 && c.Code >= "90" && c.Code <= "97":
			group++
		default:
			technique++
		}
		if len(c.Names["en"]) == 0 || len(c.Names["zh"]) == 0 {
			t.Errorf("code %s lacks an English or Chinese name", c.Code)
		}
	}
	if technique != 50 || other != 11 || group != 8 {
		t.Errorf("a-deductions has %d technique, %d other-error and %d Duilian and Jiti codes, want 50, 11 and 8", technique, other, group)
	}
	// Per-style wording where the rules word a code differently (8.2).
	if e := ded.Find("02"); e == nil || e.ByStyle["nanquan"].Names["en"] == "" || e.ByStyle["taiji"].Names["en"] == "" {
		t.Errorf("code 02 lacks per-style wording: %+v", e)
	}
	choreo := iwuf.CodeTables["choreography"]
	if len(choreo.Codes) != 7 || choreo.Find("86") == nil || choreo.Find("86").Value.String() != "0.5" {
		t.Errorf("choreography table %+v", choreo)
	}
	// A connection valued differently per style family (Tables 10-3-7 to 10-3-9).
	connections := iwuf.CodeTables["connections"]
	conn := connections.Find("323A+3")
	if conn == nil {
		t.Fatal("no connection 323A+3")
	}
	// What a connection adds, for the checklist (9.1): the landing, or the
	// step limit between two techniques; nothing where the rules give none.
	for code, want := range map[ruleset.Code]string{
		"323B+6": "Cross-Legged Sitting", "353B+323B": "(within 4 steps)", "312A+335A": "(within 1 step)",
		"312A+9": "Throw + Catch", "312A+324B": "",
	} {
		e := connections.Find(code)
		if e == nil || e.Short["en"] != want || (want != "") != (e.Short["zh"] != "") {
			t.Errorf("connection %s short %v, want %q", code, e, want)
		}
	}
	difficulty := iwuf.CodeTables["difficulty"]
	if _, _, names := difficulty.Find("312A").For("changquan"); names["en"] != "Jumping Front Slap Kick" {
		t.Errorf("312A is named %q", names["en"])
	}
	if v, g, _ := conn.For("changquan"); v.String() != "0.15" || g != "B" {
		t.Errorf("323A+3 changquan %s %s", v, g)
	}
	if v, g, _ := conn.For("nanquan"); v.String() != "0.2" || g != "C" {
		t.Errorf("323A+3 nanquan %s %s", v, g)
	}
	if v, g, _ := conn.For("taiji"); v.String() != "0.1" || g != "A" {
		t.Errorf("323A+3 taiji %s %s", v, g)
	}
	// Every connection starts with a difficulty technique, except the one the
	// 2024 tables build on a non-difficulty movement: throw + dive roll + catch.
	diff := iwuf.CodeTables["difficulty"]
	standalone := map[string]bool{"445A+9": true}
	for _, c := range connections.Codes {
		tech, _, _ := strings.Cut(string(c.Code), "+")
		if diff.Find(ruleset.Code(tech)) == nil && !standalone[string(c.Code)] {
			t.Errorf("connection %s starts with %s, which is not a difficulty code", c.Code, tech)
		}
	}
	// A standalone connection can be declared and valued (Table 10-3-7).
	res, err := engine.Compute(iwuf, engine.Inputs{Style: "changquan", Declared: []string{"445A+9", "", "", ""},
		Scores:     map[string][]engine.Score{"B": {{Position: engine.Pos(1), Value: mustDec("2.5")}}},
		Checklists: map[string][]engine.Checklist{"C": {{Position: engine.Pos(1), Outcomes: []engine.Outcome{engine.Confirmed}}, {Position: engine.Pos(2), Outcomes: []engine.Outcome{engine.Confirmed}}}}})
	if err != nil || res.Components["C"].Value.StringFixed(2) != "0.10" {
		t.Errorf("445A+9: %v %v", res, err)
	}
}

func tieBreakSummary(def *ruleset.Definition) string {
	var parts []string
	for _, tb := range def.TieBreaks {
		s := tb.Value
		if tb.Panel != "" {
			s += "(" + tb.Panel + ")"
		}
		if tb.Direction == "higher" {
			s += "↑"
		} else {
			s += "↓"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

// D7 end to end: the IWUF tie-break order falls through each step.
func TestIWUFTieBreaksFallThrough(t *testing.T) {
	def := shipped(t, "iwuf-2024")
	run := func(declared []string, b []string, checklist string) *engine.Result {
		in := engine.Inputs{Style: "changquan", Declared: declared, Scores: map[string][]engine.Score{}, Checklists: map[string][]engine.Checklist{}}
		for i, v := range b {
			in.Scores["B"] = append(in.Scores["B"], engine.Score{Position: engine.Pos(i + 1), Value: mustDec(v)})
		}
		for p := 1; p <= 3; p++ {
			cl := engine.Checklist{Position: engine.Pos(p)}
			for _, r := range checklist {
				if r == 'c' {
					cl.Outcomes = append(cl.Outcomes, engine.Confirmed)
				} else {
					cl.Outcomes = append(cl.Outcomes, engine.Failed)
				}
			}
			in.Checklists["C"] = append(in.Checklists["C"], cl)
		}
		res, err := engine.Compute(def, in)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	// Same final 8.20: A 5.0 + B 2.60 + C 0.60 vs A 5.0 + B 2.80 + C 0.40 → C decides.
	a := run([]string{"323B 324B", "", "", ""}, []string{"2.60", "2.60", "2.60", "2.60", "2.60"}, "cc")
	b := run([]string{"324C", "", "", ""}, []string{"2.80", "2.80", "2.80", "2.80", "2.80"}, "c")
	if !a.Final.Equal(*b.Final) {
		t.Fatalf("finals differ: %s %s", a.Final, b.Final)
	}
	if cmp := engine.Compare(def, a, b); cmp.Order >= 0 || cmp.DecidedBy != 1 {
		t.Errorf("C should decide: %+v", cmp)
	}
	// Same final and C: a C-grade technique outranks two B-grade ones (0.4 vs 0.3+0.3 would differ, so use 324C vs 312A+323A... keep C equal at 0.4 vs 0.2+0.2).
	c := run([]string{"324C", "", "", ""}, []string{"2.60", "2.60", "2.60", "2.60", "2.60"}, "c")
	d := run([]string{"312A 323A", "", "", ""}, []string{"2.60", "2.60", "2.60", "2.60", "2.60"}, "cc")
	if !c.Final.Equal(*d.Final) || !c.Components["C"].Value.Equal(d.Components["C"].Value) {
		t.Fatalf("test needs equal final and C")
	}
	if cmp := engine.Compare(def, c, d); cmp.Order >= 0 || cmp.DecidedBy != 2 {
		t.Errorf("grade profile should decide: %+v", cmp)
	}
	// Same final, C and profile; B decides via rounding? Equal B too → lowest discarded.
	e := run([]string{"324C", "", "", ""}, []string{"2.50", "2.60", "2.60", "2.60", "2.70"}, "c") // 2.600, lowest discarded 2.50
	f := run([]string{"324C", "", "", ""}, []string{"2.40", "2.60", "2.60", "2.60", "2.80"}, "c") // 2.600, lowest discarded 2.40
	if cmp := engine.Compare(def, e, f); cmp.Order >= 0 || cmp.DecidedBy != 4 {
		t.Errorf("lowest discarded should decide: %+v", cmp)
	}
	if cmp := engine.Compare(def, e, e); cmp.Order != 0 || cmp.DecidedBy != -1 {
		t.Errorf("identical should tie: %+v", cmp)
	}
}

func mustDec(s string) decimal.Decimal {
	return decimal.RequireFromString(s)
}
