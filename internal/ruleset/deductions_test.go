package ruleset

import (
	"strings"
	"testing"
)

// 11.3: a head judge's code is looked up across the deduction tables, the
// predefined ones first, and counts on the timed-marks panel that claims the
// table it is found in — as the codes its judges mark from, or among its
// head-judge-codes; a code from a table no panel claims does not.
func TestDeductionPanel(t *testing.T) {
	iwuf := mustLoad(t, readFixture(t, "iwuf-like.yaml"))
	if got := iwuf.DeductionTables(); len(got) != 2 || got[0] != "choreography" || got[1] != "a-deductions" {
		t.Errorf("deduction tables %v", got)
	}
	for _, c := range []struct{ code, table, panel string }{
		{"10", "a-deductions", "A"},
		{"70A", "a-deductions", "A"},
		{"70a", "a-deductions", "A"}, // letters in either case (8.2)
		{"86", "choreography", ""},   // the head judge's own table: an adjustment of the result
		{"99", "", ""},
		{"312A", "", ""}, // a difficulty code is no deduction
	} {
		e, table := iwuf.FindDeduction(Code(c.code))
		if table != c.table || (e == nil) != (c.table == "") {
			t.Errorf("FindDeduction(%s) = %v in %q, want table %q", c.code, e, table, c.table)
		}
		if got := iwuf.DeductionPanel(Code(c.code)); got != c.panel {
			t.Errorf("DeductionPanel(%s) = %q, want %q", c.code, got, c.panel)
		}
	}
	if got := iwuf.DeductionPanel(""); got != "" {
		t.Errorf("no code counts on panel %q", got)
	}
	// A panel may name the head judge's own tables as counting on it: then their codes do too.
	named := mustLoad(t, strings.Replace(readFixture(t, "iwuf-like.yaml"), "codes: a-deductions\n", "codes: a-deductions\n    head-judge-codes: [choreography]\n", 1))
	for code, panel := range map[string]string{"86": "A", "80": "A", "10": "A", "99": "", "312A": ""} {
		if got := named.DeductionPanel(Code(code)); got != panel {
			t.Errorf("with head-judge-codes, DeductionPanel(%s) = %q, want %q", code, got, panel)
		}
	}
	// A ruleset without a timed-marks panel has nowhere for a code to count.
	uswu := mustLoad(t, readFixture(t, "uswu-like.yaml"))
	for id, table := range uswu.CodeTables {
		for _, e := range table.Codes {
			if got := uswu.DeductionPanel(e.Code); got != "" {
				t.Errorf("uswu code %s of %s counts on panel %q", e.Code, id, got)
			}
		}
	}
}
