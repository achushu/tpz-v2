package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"pgregory.net/rapid"

	"tpz/internal/ruleset"
)

// iwufDef is a small IWUF-shaped definition: techniques 312A 0.2, 312B 0.3,
// 323B 0.3, 323C 0.4; connections in the IWUF notation; caps 1.4 and 0.6.
func iwufDef() *ruleset.Definition {
	quarter := d("0.25")
	return &ruleset.Definition{
		StyleGroups: map[string][]string{"changquan": {"changquan", "daoshu"}, "nanquan": {"nanquan"}},
		CodeTables: map[string]ruleset.CodeTable{
			"difficulty": {Kind: ruleset.TableDifficulty, Grades: []string{"A", "B", "C"}, Codes: []ruleset.CodeEntry{
				{Code: "312A", Value: d("0.2"), Grade: "A"},
				{Code: "312B", Value: d("0.3"), Grade: "B"},
				{Code: "323B", Value: d("0.3"), Grade: "B"},
				{Code: "323C", Value: d("0.4"), Grade: "C"},
			}},
			"connections": {Kind: ruleset.TableConnection, Grades: []string{"A", "B", "C", "D"}, Codes: []ruleset.CodeEntry{
				{Code: "312A+1", Value: d("0.1"), Grade: "A"},
				{Code: "312B+1", Value: d("0.15"), Grade: "B"},
				{Code: "323C+1", Value: d("0.2"), Grade: "C", ByStyle: map[string]ruleset.StyleVariant{"nanquan": {Value: &quarter, Grade: "D"}}},
				{Code: "312A+6", Value: d("0.2"), Grade: "C"},
				{Code: "312A+312B", Value: d("0.15"), Grade: "B"},
				{Code: "312B+323C", Value: d("0.2"), Grade: "C"},
				{Code: "312A+323B", Value: d("0.15"), Grade: "B"},
				{Code: "323B+1", Value: d("0.15"), Grade: "B"},
				{Code: "323C+312A", Value: d("0.1"), Grade: "A"},
				{Code: "445A+9", Value: d("0.1"), Grade: "A"}, // throw + dive roll + catch: no technique
			}},
		},
		Declared: &ruleset.DeclaredContent{Sections: 2, Elements: []string{"difficulty"}, Connections: []string{"connections"}},
	}
}

func agreementStep() *ruleset.Aggregation {
	return &ruleset.Aggregation{
		Kind:    ruleset.AggElementAgreement,
		Minimum: []ruleset.MinimumRule{{Sizes: ruleset.SizeSet{{Lo: 3, Hi: 3}}, Judges: 2}},
	}
}

func cappedStep(positional, depends, mismatchVoids bool) *ruleset.Aggregation {
	return &ruleset.Aggregation{
		Kind:                          ruleset.AggCappedSum,
		Caps:                          map[string]decimal.Decimal{"technique": d("1.4"), "connection": d("0.6")},
		Positional:                    &positional,
		ConnectionDependsOnTechniques: &depends,
		MismatchVoidsTechnique:        &mismatchVoids,
		Rounding:                      &ruleset.Rounding{Places: 2, Mode: ModeHalfUp},
	}
}

func declare(t *testing.T, sections ...string) *Declaration {
	t.Helper()
	decl, err := ParseDeclaration(iwufDef(), "changquan", sections)
	if err != nil {
		t.Fatal(err)
	}
	return decl
}

// list builds a checklist from a compact string: c confirmed, f failed,
// m mismatch, . untouched.
func list(pos int, s string) Checklist {
	cl := Checklist{Position: Pos(pos)}
	for _, r := range s {
		switch r {
		case 'c':
			cl.Outcomes = append(cl.Outcomes, Confirmed)
		case 'f':
			cl.Outcomes = append(cl.Outcomes, Failed)
		case 'm':
			cl.Outcomes = append(cl.Outcomes, Mismatch)
		case '.':
			cl.Outcomes = append(cl.Outcomes, Untouched)
		}
	}
	return cl
}

// compact writes outcomes as list reads them.
func compact(outcomes []Outcome) string {
	var sb strings.Builder
	for _, o := range outcomes {
		switch o {
		case Confirmed:
			sb.WriteByte('c')
		case Failed:
			sb.WriteByte('f')
		case Mismatch:
			sb.WriteByte('m')
		default:
			sb.WriteByte('.')
		}
	}
	return sb.String()
}

func mustAgree(t *testing.T, decl *Declaration, lists ...string) *AgreementResult {
	t.Helper()
	cls := make([]Checklist, len(lists))
	for i, s := range lists {
		cls[i] = list(i+1, s)
	}
	agreed, err := ElementAgreement(agreementStep(), decl, 3, cls)
	if err != nil {
		t.Fatal(err)
	}
	return agreed
}

// score runs agreement (2 of 3) and the shipped capped sum over the checklists.
func score(t *testing.T, decl *Declaration, lists ...string) *ElementsComponent {
	t.Helper()
	c, err := CappedSum(cappedStep(true, true, true), decl, mustAgree(t, decl, lists...))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func statuses(c *ElementsComponent) string {
	var sb strings.Builder
	for i, e := range c.Elements {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(string(e.Status))
	}
	return sb.String()
}

func codes(decl *Declaration) string {
	var parts []string
	for _, e := range decl.Elements {
		parts = append(parts, string(e.Code))
	}
	return strings.Join(parts, " ")
}

func TestParseDeclaration(t *testing.T) {
	decl := declare(t, "312A+1 312B", "323C+312A")
	if codes(decl) != "312A 312A+1 312B 323C 323C+312A 312A" || decl.Sections != 2 {
		t.Fatalf("%s", codes(decl))
	}
	want := []struct {
		class string
		sec   int
		comb  int
	}{{"technique", 0, 0}, {"connection", 0, 0}, {"technique", 0, 1}, {"technique", 1, 0}, {"connection", 1, 0}, {"technique", 1, 0}}
	for i, w := range want {
		e := decl.Elements[i]
		if e.Class != w.class || e.Section != w.sec || e.Combination != w.comb || e.Index != i {
			t.Errorf("element %d = %+v, want %+v", i, e, w)
		}
	}
	// "312A+1" is attached to 312A; "323C+312A" joins 323C and 312A and is attached to 323C.
	if a := decl.AttachedTechnique(decl.Elements[1]); a == nil || a.Index != 0 {
		t.Errorf("312A+1 attached to %v", a)
	}
	prev, next := decl.Neighbours(decl.Elements[4])
	if prev == nil || prev.Code != "323C" || next == nil || next.Code != "312A" {
		t.Errorf("323C+312A neighbours %v %v", prev, next)
	}
	if prev, next := decl.Neighbours(decl.Elements[2]); prev != nil || next != nil {
		t.Errorf("312B neighbours %v %v", prev, next)
	}
	// Three techniques chained, then a landing.
	chain := declare(t, "312A+312B+323C+1", "")
	if codes(chain) != "312A 312A+312B 312B 312B+323C 323C 323C+1" {
		t.Errorf("%s", codes(chain))
	}
	// A connection standing alone has no attached technique.
	alone := declare(t, "445A+9 312A", "")
	if codes(alone) != "445A+9 312A" || alone.Elements[0].Class != "connection" || alone.AttachedTechnique(alone.Elements[0]) != nil {
		t.Errorf("standalone connection: %s %+v", codes(alone), alone.Elements[0])
	}
	// Values follow the style group.
	decl = declare(t, "323C+1", "")
	if decl.Elements[1].Value.String() != "0.2" || decl.Elements[1].Grade != "C" || decl.StyleGroup != "changquan" {
		t.Errorf("changquan 323C+1 = %s %s", decl.Elements[1].Value, decl.Elements[1].Grade)
	}
	nq, err := ParseDeclaration(iwufDef(), "nanquan", []string{"323C+1", ""})
	if err != nil || nq.Elements[1].Value.String() != "0.25" || nq.Elements[1].Grade != "D" {
		t.Errorf("nanquan 323C+1 = %+v %v", nq, err)
	}
}

func TestParseDeclarationErrors(t *testing.T) {
	cases := map[string][]string{
		"wrong section count":            {"312A"},
		"unknown code":                   {"312A+9Z", ""},
		"starts with a connection":       {"1", ""},
		"two techniques not connected":   {"312B+312A", ""},
		"token after a landing":          {"312A+1+312B", ""},
		"token after a lone connection":  {"445A+9+312A", ""},
		"lone connection head alone":     {"445A", ""},
		"empty code":                     {"312A++1", ""},
		"trailing plus":                  {"312A+", ""},
		"deduction code is not declared": {"10", ""},
	}
	for name, sections := range cases {
		_, err := ParseDeclaration(iwufDef(), "", sections)
		var de *DeclarationError
		if !errors.As(err, &de) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	_, err := ParseDeclaration(iwufDef(), "", []string{"312A+9Z", ""})
	if err == nil || err.Error() != `section 1, "9Z": neither a technique nor, as "312A+9Z", a connection in the ruleset's tables` {
		t.Errorf("message %v", err)
	}
	_, err = ParseDeclaration(iwufDef(), "", []string{"", "312B+312A"})
	if err == nil || !strings.Contains(err.Error(), `section 2, "312B+312A": "312B+312A" is not in the connection tables`) {
		t.Errorf("message %v", err)
	}
	def := iwufDef()
	def.Declared = nil
	if _, err := ParseDeclaration(def, "", nil); err == nil {
		t.Error("ruleset without declared content accepted")
	}
	// Empty sections are allowed.
	if _, err := ParseDeclaration(iwufDef(), "", []string{"", ""}); err != nil {
		t.Errorf("empty declaration: %v", err)
	}
}

func TestValidateChecklist(t *testing.T) {
	decl := declare(t, "312A+1", "")
	if err := ValidateChecklist(decl, list(1, "cm")); err != nil {
		t.Errorf("mismatch on a connection rejected: %v", err)
	}
	if err := ValidateChecklist(decl, list(1, "mc")); err == nil {
		t.Error("mismatch on a technique accepted")
	}
	if err := ValidateChecklist(decl, list(1, "c")); err == nil {
		t.Error("short checklist accepted")
	}
	if err := ValidateChecklist(decl, Checklist{Position: Pos(1), Outcomes: []Outcome{"maybe", Confirmed}}); err == nil {
		t.Error("unknown outcome accepted")
	}
}

func TestAllConfirmedEarnsAll(t *testing.T) {
	// The fixture example: 312A+1 312B | 323C | 312A | 312B+1 → techniques
	// 0.2+0.3+0.4+0.2+0.3 = 1.4, connections 0.1+0.15 = 0.25 → 1.65.
	def := iwufDef()
	def.Declared.Sections = 4
	decl, err := ParseDeclaration(def, "", []string{"312A+1 312B", "323C", "312A", "312B+1"})
	if err != nil {
		t.Fatal(err)
	}
	c := score(t, decl, "ccccccc", "ccccccc", "ccccccc")
	if c.Value.StringFixed(2) != "1.65" {
		t.Errorf("value %s", c.Value)
	}
	if c.ByClass["technique"].Earned.String() != "1.4" || c.ByClass["connection"].Earned.String() != "0.25" {
		t.Errorf("by class %+v %+v", c.ByClass["technique"], c.ByClass["connection"])
	}
	if g := c.ConfirmedGrades(); strings.Join(g, "") != "AABCABB" {
		t.Errorf("grades %v", g)
	}
}

// D6: nobody confirms an element without marking it, and an element nobody can
// yet call is undecided: it earns nothing and has not failed (10.7).
func TestUnmarkedConfirmsNothing(t *testing.T) {
	decl := declare(t, "312A", "")
	for _, c := range []struct {
		lists []string
		want  string
		value string
	}{
		{nil, "undecided", "0.00"},
		{[]string{".", ".", "."}, "undecided", "0.00"},
		{[]string{"c"}, "undecided", "0.00"},
		{[]string{"c", ".", "."}, "undecided", "0.00"},
		{[]string{"c", "f", "."}, "undecided", "0.00"},
		{[]string{"c", "f"}, "undecided", "0.00"},
		{[]string{"c", "c", "."}, "confirmed", "0.20"},
		{[]string{"c", "c"}, "confirmed", "0.20"},
		{[]string{"f", ".", "."}, "undecided", "0.00"},
		{[]string{"f", "f", "."}, "failed", "0.00"},
		{[]string{"f", "f"}, "failed", "0.00"},
		{[]string{"c", "f", "f"}, "failed", "0.00"},
	} {
		if got := score(t, decl, c.lists...); statuses(got) != c.want || got.Value.StringFixed(2) != c.value {
			t.Errorf("%q: %s %s, want %s %s", c.lists, statuses(got), got.Value, c.want, c.value)
		}
	}
}

// D3: a connection the panel confirmed waits for the techniques it joins. It
// is undecided while one of them is, and voided once one has failed.
func TestConfirmedConnectionWaitsForItsTechniques(t *testing.T) {
	decl := declare(t, "312A+323B", "") // 312A, 312A+323B, 323B
	for _, c := range []struct{ a, b, want, value string }{
		{"cc.", "cc.", "confirmed undecided undecided", "0.20"},
		{".c.", ".c.", "undecided undecided undecided", "0.00"},
		{"ccc", "ccc", "confirmed confirmed confirmed", "0.65"},
		{"cc.", "ccf", "confirmed undecided undecided", "0.20"},
		{"ccf", "ccf", "confirmed voided-by-technique failed", "0.20"},
		{".cf", ".cf", "undecided voided-by-technique failed", "0.00"},
	} {
		if got := score(t, decl, c.a, c.b); statuses(got) != c.want || got.Value.StringFixed(2) != c.value {
			t.Errorf("%s %s: %s %s, want %s %s", c.a, c.b, statuses(got), got.Value, c.want, c.value)
		}
	}
}

// 10.7: the explanation says of an undecided element what it waits for.
func TestExplainUndecided(t *testing.T) {
	def := loadFixture(t, "iwuf-like.yaml")
	res, err := Compute(def, Inputs{Style: "changquan", Declared: []string{"312B+1", "323C", "", ""},
		Checklists: map[string][]Checklist{"C": {list(1, ".cf"), list(2, "cc.")}}})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(res.Explain(def), "\n")
	for _, want := range []string{"C: 0 from the declared sheet", "312B (0.3) undecided: 1 of 2 confirmations", "312B+1 (0.15) undecided: waits for a technique it joins", "323C (0.4) undecided: 0 of 2 confirmations"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

func TestTwoOfThreeAgreement(t *testing.T) {
	decl := declare(t, "312A 312B 323C", "")
	c := score(t, decl, "ccf", "cff", "ffc")
	// 312A: 2 confirm → stands; 312B: 1 confirm → fails; 323C: 1 → fails.
	if statuses(c) != "confirmed failed failed" || c.Value.StringFixed(2) != "0.20" {
		t.Errorf("%s %s", statuses(c), c.Value)
	}
	if e := c.Elements[1]; e.Confirmations != 1 || e.Failures != 2 || len(e.Findings) != 3 {
		t.Errorf("%+v", e)
	}
}

func TestMissingChecklistConfirmsNothing(t *testing.T) {
	decl := declare(t, "312A", "")
	agreed, err := ElementAgreement(agreementStep(), decl, 3, []Checklist{list(1, "c")})
	if err != nil {
		t.Fatal(err)
	}
	if agreed.Elements[0].Agreed != Untouched || agreed.Elements[0].Confirmations != 1 || len(agreed.Elements[0].Findings) != 1 {
		t.Errorf("one checklist of three should not confirm: %+v", agreed.Elements[0])
	}
}

// D3: a failed technique voids its adjacent connections but not later techniques.
func TestFailedTechniqueVoidsAdjacentConnections(t *testing.T) {
	decl := declare(t, "312A+312B+323C", "")
	// Judges confirm everything except 312B.
	c := score(t, decl, "ccfcc", "ccfcc", "ccfcc")
	if got := statuses(c); got != "confirmed voided-by-technique failed voided-by-technique confirmed" {
		t.Errorf("%s", got)
	}
	if c.Elements[1].VoidedBy == nil || c.Elements[1].VoidedBy.Code != "312B" || c.Elements[3].VoidedBy.Code != "312B" {
		t.Errorf("voided by %v %v", c.Elements[1].VoidedBy, c.Elements[3].VoidedBy)
	}
	// 0.2 + 0.4 techniques, no connections.
	if c.Value.StringFixed(2) != "0.60" {
		t.Errorf("value %s", c.Value)
	}
	// A failed technique in another combination voids nothing.
	decl2 := declare(t, "312A+1 312B", "")
	c2 := score(t, decl2, "ccf", "ccf", "ccf")
	if statuses(c2) != "confirmed confirmed failed" || c2.Value.StringFixed(2) != "0.30" {
		t.Errorf("%s %s", statuses(c2), c2.Value)
	}
}

// 9.2, D3: the techniques whose failure fails an element are, for a
// connection, the techniques immediately before and after it in its
// combination; for a technique, none.
func TestFailsWith(t *testing.T) {
	failsWith := func(decl *Declaration) string {
		var parts []string
		for i := range decl.Elements {
			var codes []string
			for _, j := range decl.FailsWith(i) {
				codes = append(codes, string(decl.Elements[j].Code))
			}
			parts = append(parts, "["+strings.Join(codes, ",")+"]")
		}
		return strings.Join(parts, " ")
	}
	for sheet, want := range map[string]string{
		// 312A, 312A+323B, 323B, 323B+1
		"312A+323B+1": "[] [312A,323B] [] [323B]",
		// 312A, 312A+312B, 312B, 312B+323C, 323C, 323C+1
		"312A+312B+323C+1": "[] [312A,312B] [] [312B,323C] [] [323C]",
		// Another combination's technique is not beside the connection.
		"312A+1 312B": "[] [312A] []",
		// A connection standing alone has no technique.
		"445A+9 312A": "[] []",
	} {
		if got := failsWith(declare(t, sheet, "")); got != want {
			t.Errorf("%s: %s, want %s", sheet, got, want)
		}
	}
	decl := declare(t, "312A+1", "")
	if decl.FailsWith(-1) != nil || decl.FailsWith(2) != nil {
		t.Error("an index off the sheet depends on something")
	}
}

// 9.2, D3: in one judge's checklist a failed technique fails the connection
// into it and the connection out of it, whatever the judge set on them, and
// nothing else: no technique is changed, and a failed connection fails nothing.
func TestForceFailed(t *testing.T) {
	for _, c := range []struct{ sheet, given, want, why string }{
		// 312A, 312A+323B, 323B, 323B+1
		{"312A+323B+1", "..f.", ".fff", "323B failed: both connections beside it, and 312A as it was"},
		{"312A+323B+1", "ccfc", "cfff", "confirmed connections beside a failed technique"},
		{"312A+323B+1", "cmfm", "cfff", "mismatched connections beside a failed technique"},
		{"312A+323B+1", "f...", "ff..", "the first technique: its connection, not the second technique or what follows it"},
		{"312A+323B+1", "fcc.", "ffc.", "the second technique confirmed stays confirmed"},
		{"312A+323B+1", ".f..", ".f..", "a failed connection changes nothing else"},
		{"312A+323B+1", "c.cf", "c.cf", "a failed landing does not fail its technique"},
		{"312A+323B+1", "cmc.", "cmc.", "a mismatch without a failed technique stays"},
		{"312A+323B+1", "....", "....", "nothing failed"},
		// 312A, 312A+312B, 312B, 312B+323C, 323C, 323C+1
		{"312A+312B+323C+1", "..f...", ".fff..", "no cascade: 323C and its landing are not beside 312B"},
		{"312A+312B+323C+1", "f...f.", "ff.fff", "two failed techniques"},
		// 312A, 312A+1, 312B
		{"312A+1 312B", "ccf", "ccf", "a failed technique of another combination"},
		// 445A+9, 312A
		{"445A+9 312A", "cf", "cf", "a connection standing alone has no technique to fail it"},
		{"445A+9 312A", ".f", ".f", "nor when it is untouched"},
	} {
		decl := declare(t, c.sheet, "")
		given := list(1, c.given).Outcomes
		got := ForceFailed(decl, given)
		if compact(got) != c.want {
			t.Errorf("%s %s: %s, want %s (%s)", c.sheet, c.given, compact(got), c.want, c.why)
		}
		if compact(given) != c.given {
			t.Errorf("%s %s: the judge's outcomes were changed to %s", c.sheet, c.given, compact(given))
		}
		if again := ForceFailed(decl, got); compact(again) != c.want {
			t.Errorf("%s %s: forced twice gives %s", c.sheet, c.given, compact(again))
		}
	}
	// Outcomes that do not fit the sheet come back as they are, to be refused.
	decl := declare(t, "312A+323B+1", "")
	if got := ForceFailed(decl, list(1, "f.").Outcomes); compact(got) != "f." {
		t.Errorf("short checklist: %s", compact(got))
	}
	if err := ValidateChecklist(decl, Checklist{Position: Pos(1), Outcomes: ForceFailed(decl, list(1, "cmfm").Outcomes)}); err != nil {
		t.Errorf("forced checklist refused: %v", err)
	}
}

// The per-judge dependency changes what a split panel agrees on: a judge who
// failed the technique does not confirm its landing, whatever the judge set on it.
func TestForceFailedBeforeAgreement(t *testing.T) {
	decl := declare(t, "323B+1", "") // 323B, 323B+1
	given := []string{"fc", "cf", "cc"}
	// As given: 323B is confirmed by two, and so is the landing, once by the judge who failed 323B.
	if c := score(t, decl, given...); statuses(c) != "confirmed confirmed" || c.Value.StringFixed(2) != "0.45" {
		t.Errorf("as given: %s %s", statuses(c), c.Value)
	}
	forced := make([]string, len(given))
	for i, g := range given {
		forced[i] = compact(ForceFailed(decl, list(i+1, g).Outcomes))
	}
	if c := score(t, decl, forced...); strings.Join(forced, " ") != "ff cf cc" || statuses(c) != "confirmed failed" || c.Value.StringFixed(2) != "0.30" || c.Elements[1].Confirmations != 1 {
		t.Errorf("forced %v: %s %s", forced, statuses(c), c.Value)
	}
}

// D3: a mismatched connection voids the technique it is attached to.
func TestMismatchedConnectionVoidsItsTechnique(t *testing.T) {
	decl := declare(t, "312A+1 312B+323C", "")
	// "312A+1" mismatched by two judges: 312A voided. "312B+323C" joins 312B
	// and 323C; a mismatch there voids 312B, the technique before it; 323C stands.
	c := score(t, decl, "cmccc", "cmccc", "ccccc")
	if statuses(c) != "voided-by-mismatch mismatched confirmed confirmed confirmed" {
		t.Errorf("%s", statuses(c))
	}
	if c.Elements[0].VoidedBy == nil || c.Elements[0].VoidedBy.Code != "312A+1" {
		t.Errorf("voided by %v", c.Elements[0].VoidedBy)
	}
	c = score(t, decl, "cccmc", "cccmc", "ccccc")
	if statuses(c) != "confirmed confirmed voided-by-mismatch mismatched confirmed" || c.Value.StringFixed(2) != "0.70" {
		t.Errorf("%s %s", statuses(c), c.Value)
	}
	// One mismatch of three does not reach the minimum: the connection is confirmed.
	c = score(t, decl, "cmccc", "ccccc", "ccccc")
	if statuses(c) != "confirmed confirmed confirmed confirmed confirmed" {
		t.Errorf("%s", statuses(c))
	}
	// A failed technique with a mismatched connection: both reported on their own account.
	c = score(t, decl, "fmccc", "fmccc", "fmccc")
	if statuses(c) != "failed mismatched confirmed confirmed confirmed" {
		t.Errorf("%s", statuses(c))
	}
}

// A connection standing alone earns its value when confirmed and, mismatched,
// voids nothing, since it has no technique.
func TestStandaloneConnection(t *testing.T) {
	decl := declare(t, "445A+9 312A", "")
	c := score(t, decl, "cc", "cc", "cc")
	if statuses(c) != "confirmed confirmed" || c.Value.StringFixed(2) != "0.30" {
		t.Errorf("%s %s", statuses(c), c.Value)
	}
	c = score(t, decl, "mc", "mc", "cc")
	if statuses(c) != "mismatched confirmed" || c.Value.StringFixed(2) != "0.20" {
		t.Errorf("%s %s", statuses(c), c.Value)
	}
}

func TestDependencyFlagsOff(t *testing.T) {
	decl := declare(t, "312A+312B", "")
	// Flags off: the mismatched connection earns nothing but voids nothing.
	c, err := CappedSum(cappedStep(true, false, false), decl, mustAgree(t, decl, "fmc", "fmc", "fmc"))
	if err != nil || statuses(c) != "failed mismatched confirmed" || c.Value.StringFixed(2) != "0.30" {
		t.Errorf("%v %s %v", c, statuses(c), err)
	}
	c, _ = CappedSum(cappedStep(true, false, true), decl, mustAgree(t, decl, "ccf", "ccf", "ccf"))
	if statuses(c) != "confirmed confirmed failed" || c.Value.StringFixed(2) != "0.35" {
		t.Errorf("connection should stand with dependency off: %s %s", statuses(c), c.Value)
	}
}

// D4: caps are positional, so a sheet declared beyond the cap loses value at
// its end, and declared value beyond the cap never stands in for a failed element.
func TestPositionalCaps(t *testing.T) {
	// Techniques 0.4 ×4 = 1.6 declared against a 1.4 cap.
	decl := declare(t, "323C 323C 323C 323C", "")
	c := score(t, decl, "cccc", "cccc", "cccc")
	if c.Value.StringFixed(2) != "1.40" {
		t.Errorf("value %s", c.Value)
	}
	last := c.Elements[3]
	if last.Status != StatusConfirmed || last.Earned.String() != "0.2" || last.LostToCap.String() != "0.2" {
		t.Errorf("last element %+v", last)
	}
	if c.Elements[0].LostToCap.Sign() != 0 || c.ByClass["technique"].Declared.String() != "1.6" {
		t.Errorf("first %+v total %+v", c.Elements[0], c.ByClass["technique"])
	}
	// The first fails: its declared 0.4 still counts toward the cap, so the
	// last still earns only 0.2 and the total is 1.0, not 1.2.
	c = score(t, decl, "fccc", "fccc", "fccc")
	if c.Value.StringFixed(2) != "1.00" || c.Elements[3].Earned.String() != "0.2" {
		t.Errorf("value %s last %+v", c.Value, c.Elements[3])
	}
	// Non-positional: the cap applies to the sum of what stood, so 1.2 stands.
	np, err := CappedSum(cappedStep(false, true, true), decl, mustAgree(t, decl, "fccc", "fccc", "fccc"))
	if err != nil || np.Value.StringFixed(2) != "1.20" || np.Positional {
		t.Errorf("non-positional %v %v", np, err)
	}
	np, _ = CappedSum(cappedStep(false, true, true), decl, mustAgree(t, decl, "cccc", "cccc", "cccc"))
	if np.Value.StringFixed(2) != "1.40" || np.Elements[3].LostToCap.String() != "0.2" || np.Elements[3].Earned.String() != "0.2" {
		t.Errorf("non-positional over cap %+v", np.Elements[3])
	}
	// An element entirely beyond the cap earns nothing but stays confirmed.
	decl = declare(t, "323C 323C 323C 323C 312A", "")
	c = score(t, decl, "ccccc", "ccccc", "ccccc")
	if e := c.Elements[4]; e.Status != StatusConfirmed || e.Earned.Sign() != 0 || e.LostToCap.String() != "0.2" {
		t.Errorf("beyond cap %+v", e)
	}
	// Connections have their own cap: "312A+6" 0.2 ×4 = 0.8 against 0.6.
	decl = declare(t, "312A+6 312A+6 312A+6 312A+6", "")
	c = score(t, decl, "cccccccc", "cccccccc", "cccccccc")
	if c.Value.StringFixed(2) != "1.40" || c.ByClass["connection"].Earned.String() != "0.6" || c.ByClass["technique"].Earned.String() != "0.8" {
		t.Errorf("%s %+v", c.Value, c.ByClass)
	}
}

func TestRoundingAtTheEnd(t *testing.T) {
	decl := declare(t, "312B+1", "")
	c := score(t, decl, "cc", "cc", "cc")
	if c.Value.StringFixed(2) != "0.45" || c.Value.Exponent() != -2 {
		t.Errorf("%s exp %d", c.Value, c.Value.Exponent())
	}
}

func TestChecklistErrors(t *testing.T) {
	decl := declare(t, "312A", "")
	step := agreementStep()
	if _, err := ElementAgreement(step, decl, 4, nil); err == nil {
		t.Error("size without a minimum rule accepted")
	}
	if _, err := ElementAgreement(step, decl, 3, []Checklist{list(4, "c")}); err == nil {
		t.Error("position beyond the panel accepted")
	}
	if _, err := ElementAgreement(step, decl, 3, []Checklist{list(1, "c"), list(1, "f")}); err == nil {
		t.Error("two checklists from one position accepted")
	}
	if _, err := ElementAgreement(step, decl, 3, []Checklist{list(1, "cc")}); err == nil {
		t.Error("checklist of the wrong length accepted")
	}
	if _, err := ElementAgreement(step, decl, 3, []Checklist{{Position: HeadPosition, Outcomes: []Outcome{Confirmed}}}); err == nil {
		t.Error("head judge checklist accepted")
	}
	agreed := mustAgree(t, decl, "c", "c", "c")
	noFlag := cappedStep(true, true, true)
	noFlag.Positional = nil
	if _, err := CappedSum(noFlag, decl, agreed); err == nil {
		t.Error("missing flag accepted")
	}
	wrong := cappedStep(true, true, true)
	wrong.Kind = ruleset.AggTrimmedMean
	if _, err := CappedSum(wrong, decl, agreed); err == nil {
		t.Error("wrong kind accepted")
	}
}

// 10.2: the component does not depend on the order checklists arrive in.
func TestChecklistPermutationInvariant(t *testing.T) {
	findings := []Outcome{Confirmed, Failed, Untouched}
	rapid.Check(t, func(rt *rapid.T) {
		decl := declare(t, "312A+312B 323C+1", "312A+6")
		n := rapid.IntRange(0, 3).Draw(rt, "lists")
		positions := rapid.Permutation([]int{1, 2, 3}).Draw(rt, "positions")[:n]
		var cls []Checklist
		for _, p := range positions {
			cl := Checklist{Position: Pos(p)}
			for _, e := range decl.Elements {
				opts := findings
				if !e.IsTechnique() {
					opts = append(opts, Mismatch)
				}
				cl.Outcomes = append(cl.Outcomes, rapid.SampledFrom(opts).Draw(rt, "outcome"))
			}
			cls = append(cls, cl)
		}
		run := func(cls []Checklist) *ElementsComponent {
			agreed, err := ElementAgreement(agreementStep(), decl, 3, cls)
			if err != nil {
				rt.Fatal(err)
			}
			c, err := CappedSum(cappedStep(true, true, true), decl, agreed)
			if err != nil {
				rt.Fatal(err)
			}
			return c
		}
		want := run(cls)
		got := run(rapid.Permutation(cls).Draw(rt, "perm"))
		if !got.Value.Equal(want.Value) || statuses(got) != statuses(want) {
			rt.Fatalf("permutation changed the outcome: %s %s vs %s %s", got.Value, statuses(got), want.Value, statuses(want))
		}
		// Caps hold, and nothing earns more than it declared.
		for class, tot := range want.ByClass {
			if tot.Earned.Cmp(tot.Cap) > 0 {
				rt.Fatalf("%s earned %s over cap %s", class, tot.Earned, tot.Cap)
			}
		}
		for _, e := range want.Elements {
			if e.Earned.Cmp(e.Declared) > 0 || e.Earned.Sign() < 0 || (e.Status != StatusConfirmed && e.Earned.Sign() != 0) {
				rt.Fatalf("element %+v", e)
			}
		}
	})
}

// 14.11: where each element stands while the panel is still marking. An
// element is confirmed or failed only once nothing left to set can change it.
func TestLiveElements(t *testing.T) {
	panel := &ruleset.Panel{ID: "C", Input: ruleset.InputChecklist,
		Aggregation: []ruleset.Aggregation{*agreementStep(), *cappedStep(true, true, true)}}
	// 312A, 312A+312B, 312B, 312B+323C, 323C
	decl := declare(t, "312A+312B+323C", "")
	live := func(submitted, drafts []Checklist) string {
		t.Helper()
		outcomes, err := LiveElements(panel, decl, 3, submitted, drafts)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, o := range outcomes {
			switch o {
			case Confirmed:
				b.WriteByte('c')
			case Failed:
				b.WriteByte('f')
			case Untouched:
				b.WriteByte('.')
			default:
				t.Fatalf("outcome %q", o)
			}
		}
		return b.String()
	}
	for _, c := range []struct {
		name              string
		submitted, drafts []Checklist
		want              string
	}{
		{"nothing marked", nil, nil, "....."},
		{"one judge is not agreement", nil, []Checklist{list(1, "ccccc")}, "....."},
		// 312A stands once two judges have also said its connection was as
		// registered; the connection waits for 312B, the other technique it joins.
		{"two confirm the first technique and its connection", nil, []Checklist{list(1, "cc..."), list(2, "cc...")}, "c...."},
		{"and the second technique", nil, []Checklist{list(1, "ccc.."), list(2, "ccc..")}, "cc..."},
		// A technique two judges failed has failed, and the connections beside it with it (D3).
		{"two fail a technique", nil, []Checklist{list(2, "..f.."), list(3, "..f..")}, ".fff."},
		// Two failures leave one judge, who cannot confirm alone; one failure leaves two.
		{"one failure decides nothing", nil, []Checklist{list(1, "f....")}, "....."},
		{"a submitted checklist and a draft", []Checklist{list(1, "ccccc")}, []Checklist{list(3, "ccccc")}, "ccccc"},
		// What a submitted checklist leaves unmarked confirms nothing (D6), and is not still to come.
		{"a submitted checklist with nothing marked", []Checklist{list(1, "....."), list(2, ".....")}, []Checklist{list(3, "ccccc")}, "fffff"},
		{"a submitted checklist outranks the position's draft", []Checklist{list(1, "fffff"), list(2, "fffff")}, []Checklist{list(1, "ccccc"), list(3, "ccccc")}, "fffff"},
		{"a draft against another declaration is left out", nil, []Checklist{list(1, "cc"), list(2, "cc...")}, "....."},
		// A mismatch two judges gave voids the technique the connection is attached to.
		{"a mismatched connection", nil, []Checklist{list(1, "cmccc"), list(2, "cmccc")}, "ffccc"},
	} {
		if got := live(c.submitted, c.drafts); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// With every position submitted it is the result's own account.
	lists := []Checklist{list(1, "ccfcc"), list(2, "ccfcc"), list(3, "ccccc")}
	if got := live(lists, nil); got != "cfffc" {
		t.Errorf("all submitted: %s", got)
	}
	if _, err := LiveElements(&ruleset.Panel{ID: "B", Input: ruleset.InputScore}, decl, 3, nil, nil); err == nil {
		t.Error("a score panel has no elements to follow")
	}
}
