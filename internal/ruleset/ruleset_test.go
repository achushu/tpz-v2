package ruleset

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "valid", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustLoad(t *testing.T, src string) *Definition {
	t.Helper()
	def, err := Load([]byte(src))
	if err != nil {
		t.Fatalf("expected a valid definition, got:\n%v", err)
	}
	return def
}

func TestValidFixturesLoad(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "valid", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			if _, err := LoadFile(f); err != nil {
				t.Errorf("%s should load:\n%v", f, err)
			}
		})
	}
}

// 3.1: the definition carries panels with minimum positions and defined sizes,
// the head judge panel, pairing and tie-breaks with direction.
func TestDecodedContents(t *testing.T) {
	uswu := mustLoad(t, readFixture(t, "uswu-like.yaml"))
	if !uswu.Pairing {
		t.Error("USWU fixture should allow pairing")
	}
	score := uswu.Panel("score")
	if score == nil {
		t.Fatal("no score panel")
	}
	if score.MinimumPositions != 4 || score.DefaultSize != 5 {
		t.Errorf("minimum %d default %d", score.MinimumPositions, score.DefaultSize)
	}
	if score.Sizes.Contains(3) || !score.Sizes.Contains(4) || !score.Sizes.Contains(50) || score.Sizes.Max() != Unbounded {
		t.Errorf("sizes %s should be 4 and up", score.Sizes)
	}
	if score.Range == nil || score.Range.Max.String() != "10" || score.Range.Increment.String() != "0.01" {
		t.Errorf("range %+v", score.Range)
	}
	if uswu.HeadJudgePanel != "score" {
		t.Errorf("head judge panel %q", uswu.HeadJudgePanel)
	}
	if len(uswu.TieBreaks) != 2 || uswu.TieBreaks[1].Value != TieSpread || uswu.TieBreaks[1].Direction != "lower" {
		t.Errorf("tie-breaks %+v", uswu.TieBreaks)
	}
	if got := uswu.CodeTables["head-judge"].Codes[0].Code; got != "1" {
		t.Errorf("numeric code should be kept as text, got %q", got)
	}

	iwuf := mustLoad(t, readFixture(t, "iwuf-like.yaml"))
	if iwuf.Pairing {
		t.Error("IWUF fixture should not allow pairing")
	}
	a := iwuf.Panel("A")
	if a.Sizes.String() != "3" || a.Aggregation[0].Window.String() != "3s" {
		t.Errorf("panel A %+v", a)
	}
	if iwuf.Declared == nil || iwuf.Declared.Sections != 4 {
		t.Errorf("declared content %+v", iwuf.Declared)
	}
	if got := iwuf.CodeTables["a-deductions"].Codes[0].ByStyle["changquan"].Names["zh"]; got == "" {
		t.Error("per-style-group wording lost")
	}
	if v, g, _ := iwuf.CodeTables["connections"].Codes[2].For("nanquan"); v.String() != "0.25" || g != "D" {
		t.Errorf("by-style value/grade: %s %s", v, g)
	}
	if v, g, n := iwuf.CodeTables["connections"].Codes[2].For("taiji"); v.String() != "0.2" || g != "C" || n["en"] == "" {
		t.Errorf("fallback to general entry: %s %s %v", v, g, n)
	}
	if iwuf.StyleGroupOf("nandao") != "nanquan" || iwuf.StyleGroupOf("karate") != "" {
		t.Error("StyleGroupOf wrong")
	}
	if iwuf.Result.TimeLimits[0].Minimum.String() != "1m20s" {
		t.Errorf("time limit %v", iwuf.Result.TimeLimits[0].Minimum)
	}
}

func TestSizeSets(t *testing.T) {
	parse := func(items ...string) SizeSet {
		var s SizeSet
		for _, it := range items {
			r, err := ParseSizeItem(it)
			if err != nil {
				t.Fatal(err)
			}
			s = append(s, r)
		}
		return s
	}
	all := parse("1+")
	if got := all.Minus(parse("1-4", "5+")); len(got) != 0 {
		t.Errorf("1+ minus 1-4,5+ = %s, want nothing", got)
	}
	if got := all.Minus(parse("1-4", "6+")).String(); got != "5" {
		t.Errorf("gap = %q, want 5", got)
	}
	if got := parse("1-5").Intersect(parse("5+")).String(); got != "5" {
		t.Errorf("overlap = %q, want 5", got)
	}
	if got := parse("3", "5", "4", "8+").String(); got != "3-5, 8+" {
		t.Errorf("normalized = %q", got)
	}
	if got := parse("1-6").Minus(parse("1+")); len(got) != 0 {
		t.Errorf("bounded minus unbounded = %s", got)
	}
	if _, err := ParseSizeItem("5-3"); err == nil {
		t.Error("backwards range accepted")
	}
}

func TestFormula(t *testing.T) {
	terms, err := ParseFormula("A + B + C - adjustments")
	if err != nil || len(terms) != 4 || terms[3].Name != "adjustments" || !terms[3].Negative || terms[0].Negative {
		t.Fatalf("terms %+v err %v", terms, err)
	}
	terms, err = ParseFormula("-adjustments + score")
	if err != nil || !terms[0].Negative || terms[1].Negative {
		t.Fatalf("leading sign: %+v %v", terms, err)
	}
	for _, bad := range []string{"", "A +", "A B", "A * B", "+ - A", "A - - B"} {
		if _, err := ParseFormula(bad); err == nil {
			t.Errorf("%q should not parse", bad)
		}
	}
}

// rejection is one way to break a valid fixture, with the problem expected.
type rejection struct {
	name     string
	fixture  string
	old, new string // first occurrence of old is replaced by new; "" old means append
	path     string // expected Problem.Path
	message  string // substring expected in Problem.Message
	lineText string // substring expected on the reported line; defaults to new
}

var rejections = []rejection{
	// 3.9 / 10.5 — building blocks and sizes
	{name: "unknown input kind", fixture: "uswu-like.yaml",
		old: "input: score", new: "input: median",
		path: "panels[0].input", message: "must be one of"},
	{name: "unknown aggregation", fixture: "uswu-like.yaml",
		old: "kind: trimmed-mean", new: "kind: median",
		path: "panels[0].aggregation[0].kind", message: "must be one of"},
	{name: "aggregation of the wrong kind for the input", fixture: "iwuf-like.yaml",
		old: "kind: timed-agreement", new: "kind: trimmed-mean",
		path: "panels[0].aggregation[0].kind", message: "takes scores, but this step receives timed marks"},
	{name: "aggregation chain does not end in a value", fixture: "iwuf-like.yaml",
		old: "      - kind: capped-sum\n        caps: { technique: \"1.4\", connection: \"0.6\" }\n        positional: true\n        connection-depends-on-techniques: true\n        mismatch-voids-technique: true\n        rounding: { places: 2, mode: half-up }\n", new: "",
		path: "panels[2].aggregation", message: "must end with a component value", lineText: "kind: element-agreement"},
	{name: "score count without a drop rule", fixture: "uswu-like.yaml",
		old: `- { sizes: ["5+"], count: 1 }`, new: `- { sizes: ["6+"], count: 1 }`,
		path: "panels[0].aggregation[0].drop", message: "no drop rule for 5 scores", lineText: `["1-4"]`},
	{name: "overlapping drop rules", fixture: "uswu-like.yaml",
		old: `- { sizes: ["1-4"], count: 0 }`, new: `- { sizes: ["1-5"], count: 0 }`,
		path: "panels[0].aggregation[0].drop[1]", message: "sizes 5 have more than one drop rule", lineText: `["5+"]`},
	{name: "head judge score count without a rule", fixture: "iwuf-like.yaml",
		old:  "    sizes: [\"1+\"]\n    aggregation:\n      - kind: trimmed-mean\n        drop:\n          - { sizes: [\"1-4\"], count: 0 }\n          - { sizes: [\"5+\"], count: 1 }",
		new:  "    sizes: [\"1-5\"]\n    aggregation:\n      - kind: trimmed-mean\n        drop:\n          - { sizes: [\"1-4\"], count: 0 }\n          - { sizes: [5], count: 1 }",
		path: "panels[1].aggregation[0].drop", message: "no drop rule for 6 scores (the panel can have 1-6)", lineText: `["1-4"]`},
	{name: "drop count leaves nothing", fixture: "uswu-like.yaml",
		old: `- { sizes: ["5+"], count: 1 }`, new: `- { sizes: ["5+"], count: 3 }`,
		path: "panels[0].aggregation[0].drop[1]", message: "leaves nothing from 5 scores"},
	{name: "panel size without a minimum rule", fixture: "iwuf-like.yaml",
		old: "    sizes: [3]\n    aggregation:\n      - kind: timed-agreement", new: "    sizes: [3, 5]\n    aggregation:\n      - kind: timed-agreement",
		path: "panels[0].aggregation[0].minimum", message: "no minimum rule for 5 positions", lineText: "sizes: [3], judges: 2"},
	{name: "minimum judges above panel size", fixture: "iwuf-like.yaml",
		old: "- { sizes: [3], judges: 2 }", new: "- { sizes: [3], judges: 4 }",
		path: "panels[0].aggregation[0].minimum[0]", message: "4 agreeing judges cannot be reached on a panel of 3"},
	{name: "default size not defined", fixture: "uswu-like.yaml",
		old: "default-size: 5", new: "default-size: 3",
		path: "panels[0].default-size", message: "default-size 3 is not one of the defined sizes (4+)"},
	{name: "defined size below minimum positions", fixture: "uswu-like.yaml",
		old: `sizes: ["4+"]`, new: `sizes: ["3+"]`,
		path: "panels[0].sizes", message: "sizes include 3, below minimum-positions 4"},
	{name: "parameter of another aggregation", fixture: "uswu-like.yaml",
		old: "        rounding: { places: 3, mode: half-up }", new: "        rounding: { places: 3, mode: half-up }\n        window: 3s",
		path: "panels[0].aggregation[0].window", message: "window is not a parameter of trimmed-mean", lineText: "window: 3s"},
	{name: "capped-sum missing a dependency flag", fixture: "iwuf-like.yaml",
		old: "        mismatch-voids-technique: true\n", new: "",
		path: "panels[2].aggregation[1]", message: "capped-sum needs mismatch-voids-technique", lineText: "kind: capped-sum"},

	// Panels by kind
	{name: "score panel without range", fixture: "uswu-like.yaml",
		old: "    range: { min: \"0.00\", max: \"10.00\", increment: \"0.01\" }\n", new: "",
		path: "panels[0]", message: "a score panel needs a range", lineText: "id: score"},
	{name: "range not reachable by increment", fixture: "uswu-like.yaml",
		old: `increment: "0.01"`, new: `increment: "0.03"`,
		path: "panels[0].range", message: "max 10.00 is not reachable from min 0.00 in steps of 0.03", lineText: "range:"},
	{name: "timed-marks panel with unknown code table", fixture: "iwuf-like.yaml",
		old: "codes: a-deductions\n    minimum-positions: 3", new: "codes: nope\n    minimum-positions: 3",
		path: "panels[0].codes", message: `unknown code table "nope"`},
	{name: "timed-marks panel coded from a difficulty table", fixture: "iwuf-like.yaml",
		old: "codes: a-deductions\n    minimum-positions: 3", new: "codes: difficulty\n    minimum-positions: 3",
		path: "panels[0].codes", message: "is a difficulty table; a deduction table is needed here"},
	{name: "checklist panel without declared content", fixture: "iwuf-like.yaml",
		old: "declared-content: { sections: 4, elements: [difficulty], connections: [connections] }\n", new: "",
		path: "panels[2]", message: "a checklist panel needs declared-content", lineText: "id: C"},
	{name: "by-style grade not in the table's grades", fixture: "iwuf-like.yaml",
		old: "nanquan: { value: \"0.25\", grade: D }", new: "nanquan: { value: \"0.25\", grade: E }",
		path: "code-tables.connections.codes[2].by-style.nanquan.grade", message: `grade "E" is not one of the table's grades (A, B, C, D)`},
	{name: "declared tables disagree on grade order", fixture: "iwuf-like.yaml",
		old: "grades: [A, B, C, D]", new: "grades: [A, C, B, D]",
		path: "declared-content", message: "order their grades differently", lineText: "declared-content:"},
	{name: "duplicate panel id", fixture: "iwuf-like.yaml",
		old: "  - id: C\n", new: "  - id: A\n",
		path: "panels[2].id", message: `panel id "A" is already used by panels[0]`},

	// Head judge panel (11.11)
	{name: "head judge panel not a score panel", fixture: "iwuf-like.yaml",
		old: "head-judge-panel: B", new: "head-judge-panel: A",
		path: "head-judge-panel", message: `panel "A" must be a score panel`},
	{name: "head judge panel unknown", fixture: "iwuf-like.yaml",
		old: "head-judge-panel: B", new: "head-judge-panel: Z",
		path: "head-judge-panel", message: `no panel is called "Z"`},

	// Code tables and style groups
	{name: "duplicate code", fixture: "iwuf-like.yaml",
		old: `code: 312B, value: "0.3"`, new: `code: 312A, value: "0.3"`,
		path: "code-tables.difficulty.codes[1].code", message: `code "312A" is already defined at codes[0]`},
	{name: "grade not in the table's grades", fixture: "iwuf-like.yaml",
		old: "grade: C\n        names: { en: \"Tornado kick 720°\"", new: "grade: D\n        names: { en: \"Tornado kick 720°\"",
		path: "code-tables.difficulty.codes[2].grade", message: `grade "D" is not one of the table's grades (A, B, C)`, lineText: "grade: D"},
	{name: "description for an unknown style group", fixture: "iwuf-like.yaml",
		old: "          nanquan: { names: { en: \"Fist not clenched, fingers apart\"", new: "          shaolin: { names: { en: \"Fist not clenched, fingers apart\"",
		path: "code-tables.a-deductions.codes[0].by-style.shaolin", message: `unknown style group "shaolin"`},
	{name: "style in two groups", fixture: "iwuf-like.yaml",
		old: "nanquan: [nanquan, nandao, nangun]", new: "nanquan: [nanquan, nandao, nangun, daoshu]",
		path: "style-groups.nanquan[3]", message: `style "daoshu" is already in group "changquan"`},
	{name: "declared code in two tables", fixture: "iwuf-like.yaml",
		old: `code: 312A+1, value: "0.1"`, new: `code: 312A, value: "0.1"`,
		path: "declared-content.connections[0]", message: `code "312A" is in both "difficulty" and "connections"`, lineText: "declared-content:"},

	// Result formula and adjustments
	{name: "formula names an unknown panel", fixture: "uswu-like.yaml",
		old: `formula: "score - adjustments"`, new: `formula: "total - adjustments"`,
		path: "result.formula", message: `unknown panel "total"`},
	{name: "panel left out of the formula", fixture: "uswu-like.yaml",
		old: `formula: "score - adjustments"`, new: `formula: "total - adjustments"`,
		path: "result.formula", message: `panel "score" is not in the formula`},
	{name: "formula syntax", fixture: "uswu-like.yaml",
		old: `formula: "score - adjustments"`, new: `formula: "score - - adjustments"`,
		path: "result.formula", message: `unexpected "-"`},
	{name: "predefined adjustments from a non-deduction table", fixture: "iwuf-like.yaml",
		old: "predefined: [choreography, a-deductions]", new: "predefined: [choreography, difficulty]",
		path: "result.adjustments.predefined[1]", message: "is a difficulty table; a deduction table is needed here"},
	{name: "head-judge-codes on a score panel", fixture: "iwuf-like.yaml",
		old: `range: { min: "0.00", max: "3.00", increment: "0.01" }`, new: "range: { min: \"0.00\", max: \"3.00\", increment: \"0.01\" }\n    head-judge-codes: [choreography]",
		path: "panels[1].head-judge-codes", message: "head-judge-codes applies to timed-marks panels only", lineText: "head-judge-codes:"},
	{name: "head-judge-codes from a non-deduction table", fixture: "iwuf-like.yaml",
		old: "codes: a-deductions\n", new: "codes: a-deductions\n    head-judge-codes: [difficulty]\n",
		path: "panels[0].head-judge-codes[0]", message: "is a difficulty table; a deduction table is needed here", lineText: "head-judge-codes:"},
	{name: "head-judge-codes naming a table that already counts on a panel", fixture: "iwuf-like.yaml",
		old: "codes: a-deductions\n", new: "codes: a-deductions\n    head-judge-codes: [a-deductions]\n",
		path: "panels[0].head-judge-codes[0]", message: `code table "a-deductions" already counts on a panel (panels[0].codes)`, lineText: "head-judge-codes:"},
	{name: "time deduction covering a style group twice", fixture: "iwuf-like.yaml",
		old: "- { style-groups: [taiji], per: 5s, value: \"0.1\" }", new: "- { style-groups: [taiji, nanquan], per: 5s, value: \"0.1\" }",
		path: "result.adjustments.time[1].style-groups", message: `style group "nanquan" is already covered by entry [0]`},
	{name: "time limit minimum above maximum", fixture: "iwuf-like.yaml",
		old: "minimum: 3m, maximum: 4m", new: "minimum: 5m, maximum: 4m",
		path: "result.time-limits[1]", message: "minimum 5m0s must be below maximum 4m0s"},

	// Tie-breaks (15.1)
	{name: "lowest-discarded on a timed-marks panel", fixture: "iwuf-like.yaml",
		old: "{ value: lowest-discarded, panel: B, direction: higher }", new: "{ value: lowest-discarded, panel: A, direction: higher }",
		path: "tie-breaks[4].panel", message: `lowest-discarded applies to a score panel; "A" is a timed-marks panel`},
	{name: "component tie-break without a panel", fixture: "iwuf-like.yaml",
		old: "{ value: component, panel: C, direction: higher }", new: "{ value: component, direction: higher }",
		path: "tie-breaks[1]", message: "component needs a panel"},
	{name: "result tie-break with a panel", fixture: "uswu-like.yaml",
		old: "{ value: result, direction: higher }", new: "{ value: result, panel: score, direction: higher }",
		path: "tie-breaks[0].panel", message: "result does not take a panel"},
	{name: "grade-profile without a checklist panel", fixture: "uswu-like.yaml",
		old: "  - { value: spread, panel: score, direction: lower }", new: "  - { value: grade-profile, direction: higher }",
		path: "tie-breaks[1]", message: "grade-profile needs a checklist panel"},
	{name: "repeated tie-break", fixture: "uswu-like.yaml",
		old: "  - { value: spread, panel: score, direction: lower }", new: "  - { value: result, direction: lower }",
		path: "tie-breaks[1]", message: "repeats tie-breaks[0]"},
	{name: "tie-break direction missing", fixture: "uswu-like.yaml",
		old: "{ value: result, direction: higher }", new: "{ value: result }",
		path: "tie-breaks[0]", message: "direction"},

	// Presentation (7.7, 14.3)
	{name: "hint outside the panel range", fixture: "uswu-like.yaml",
		old: `range: { min: "8.0", max: "10.0" }`, new: `range: { min: "8.0", max: "11.0" }`,
		path: "presentation.hints[2].range", message: `8.0–11.0 is outside panel "score"'s range 0.00–10.00`},
	{name: "label hinted twice", fixture: "uswu-like.yaml",
		old: "labels: [Intermediate]", new: "labels: [Intermediate, Novice]",
		path: "presentation.hints[1].labels[1]", message: `label "Novice" in category "experience" already has a hint at hints[0]`},
	{name: "display detail for the wrong panel kind", fixture: "iwuf-like.yaml",
		old: "{ panel: A, detail: codes }", new: "{ panel: A, detail: inputs }",
		path: "presentation.display.panels[0].detail", message: `inputs is shown for score panels; "A" is a timed-marks panel`},

	// Examples (3.4): references only; the values are checked when they run.
	{name: "example input for an unknown panel", fixture: "uswu-like.yaml",
		old: `score: { "1": "8.5", "2": "8.7", "3": "8.6", "4": "9.0", "5": "8.2" }`, new: `total: { "1": "8.5", "2": "8.7", "3": "8.6", "4": "9.0", "5": "8.2" }`,
		path: "examples[0].inputs.total", message: `no panel is called "total"`},
	{name: "example head score on another panel", fixture: "iwuf-like.yaml",
		old: `"3": []`, new: "\"3\": []\n        head: []",
		path: "examples[0].inputs.A.head", message: `only the head judge panel ("B") takes a head score`, lineText: "head: []"},
	{name: "example declares the wrong number of sections", fixture: "iwuf-like.yaml",
		old: "      - \"312B+1\"\n", new: "",
		path: "examples[0].declared", message: "3 sections declared; declared-content has 4", lineText: "312A+1"},

	// Schema-level shape problems
	{name: "unknown key", fixture: "uswu-like.yaml",
		old: "pairing: true", new: "pairing: true\ncolour: red",
		path: "", message: "colour", lineText: "format: 1"},
	{name: "wrong type", fixture: "uswu-like.yaml",
		old: "version: 1", new: "version: one",
		path: "version", message: "got string, want integer"},
	{name: "unsupported format", fixture: "uswu-like.yaml",
		old: "format: 1", new: "format: 2",
		path: "format", message: "1"},
	{name: "bad duration", fixture: "iwuf-like.yaml",
		old: "window: 3s", new: "window: 3 seconds",
		path: "panels[0].aggregation[0].window", message: "does not match pattern"},
	{name: "bad size item", fixture: "uswu-like.yaml",
		old: `sizes: ["4+"]`, new: `sizes: ["four"]`,
		path: "panels[0].sizes[0]", message: "does not match pattern"},
	{name: "id with capitals", fixture: "uswu-like.yaml",
		old: "id: uswu-ten-point-test", new: "id: USWU",
		path: "id", message: "does not match pattern"},
}

func TestRejections(t *testing.T) {
	for _, rj := range rejections {
		t.Run(rj.name, func(t *testing.T) {
			src := readFixture(t, rj.fixture)
			if rj.old != "" {
				if !strings.Contains(src, rj.old) {
					t.Fatalf("fixture does not contain %q", rj.old)
				}
				src = strings.Replace(src, rj.old, rj.new, 1)
			} else {
				src += "\n" + rj.new
			}
			_, err := Load([]byte(src))
			if err == nil {
				t.Fatal("definition was accepted")
			}
			var ps Problems
			if !errors.As(err, &ps) {
				t.Fatalf("error is %T, want Problems", err)
			}
			var found *Problem
			for i := range ps {
				if ps[i].Path == rj.path && strings.Contains(ps[i].Message, rj.message) {
					found = &ps[i]
					break
				}
			}
			if found == nil {
				t.Fatalf("no problem at %q containing %q; got:\n%v", rj.path, rj.message, err)
			}
			if found.Line == 0 {
				t.Fatalf("problem has no line: %v", found)
			}
			lines := strings.Split(src, "\n")
			if found.Line > len(lines) {
				t.Fatalf("line %d beyond the %d-line document", found.Line, len(lines))
			}
			want := rj.lineText
			if want == "" {
				want = rj.new
			}
			if want = strings.Split(want, "\n")[0]; !strings.Contains(lines[found.Line-1], want) {
				t.Errorf("problem reported at line %d %q, which does not contain %q", found.Line, lines[found.Line-1], want)
			}
		})
	}
}

func TestWholeDocumentProblems(t *testing.T) {
	cases := map[string]string{
		"empty":           "",
		"not a mapping":   "- a\n- b\n",
		"syntax error":    "panels: [\n",
		"duplicate key":   "format: 1\nformat: 1\n",
		"non-string keys": "1: a\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte(src))
			var ps Problems
			if !errors.As(err, &ps) || len(ps) == 0 {
				t.Fatalf("got %v, want problems", err)
			}
		})
	}
	// A syntax error carries its line.
	_, err := Load([]byte("format: 1\npanels: [\n"))
	var ps Problems
	if !errors.As(err, &ps) || ps[0].Line == 0 {
		t.Errorf("syntax error without a line: %v", err)
	}
}

// Validate on a Definition built in code reports the engine's building blocks
// (3.9) without needing a document.
func TestValidateUnknownBlocksInCode(t *testing.T) {
	def := &Definition{Format: 1, ID: "x", Version: 1, HeadJudgePanel: "p",
		Panels: []Panel{{ID: "p", Input: "guesswork", MinimumPositions: 1, DefaultSize: 1,
			Sizes: SizeSet{{1, Unbounded}}, Aggregation: []Aggregation{{Kind: "magic"}}}},
		Result: Result{Formula: "p"}}
	ps := Validate(def)
	var sawInput, sawAgg bool
	for _, p := range ps {
		if p.Path == "panels[0].input" && strings.Contains(p.Message, "the engine has: checklist, score, timed-marks") {
			sawInput = true
		}
		if p.Path == "panels[0].aggregation[0].kind" && strings.Contains(p.Message, "the engine has: capped-sum, element-agreement, timed-agreement, trimmed-mean") {
			sawAgg = true
		}
	}
	if !sawInput || !sawAgg {
		t.Errorf("unknown blocks not both reported:\n%v", ps)
	}
}

func TestProblemFormatting(t *testing.T) {
	p := Problem{Path: "panels[0].sizes", Line: 12, Column: 5, Message: "boom"}
	if got := p.Error(); got != "line 12:5 panels[0].sizes: boom" {
		t.Errorf("got %q", got)
	}
	if got := (Problem{Message: "whole"}).Error(); got != "whole" {
		t.Errorf("got %q", got)
	}
	if got := splitPath("code-tables.a-deductions.codes[0].descriptions.shaolin"); strings.Join(got, "|") != "code-tables|a-deductions|codes|0|descriptions|shaolin" {
		t.Errorf("splitPath = %v", got)
	}
}
