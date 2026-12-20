package catalog

import (
	"reflect"
	"testing"

	"tpz/internal/ruleset"
)

// The short names of the IWUF 2024 codes (3.11), read from both shipped
// definitions: a deduction code's hint, with a family's own where it has one;
// the head judge's codes under their heading; a technique's name for the
// checklist; what a connection ends in. They are English so far, so the
// Chinese of a deduction or a technique stays the longer name's.
func TestIWUFShortNames(t *testing.T) {
	for _, id := range []string{"iwuf-2024", "iwuf-2024-ab"} {
		def := shipped(t, id)
		for _, c := range []struct{ table, code, group, want string }{
			{"a-deductions", "10", "changquan", "Standing Leg-Hold Balance"},
			{"a-deductions", "14", "changquan", "Rear / Front Cross-Legged Balance"},
			{"a-deductions", "26", "taiji", "Raised-Knee Stance"},
			{"a-deductions", "59", "taiji", "Taiji Steps"},
			{"a-deductions", "63", "changquan", "Spear Block and Thrust"},
			{"a-deductions", "63", "taiji", "Fan Thrust and Chop"},
			{"a-deductions", "63", "group", "Spear Block and Thrust; Fan Thrust and Chop"},
			{"a-deductions", "65", "changquan", "Spear / Cudgel Vertical Figure “8” / Uppercutting"},
			{"a-deductions", "73", "", "Weapon touches the floor / body, deforms; Loss of grip"},
			{"a-deductions", "77", "nanquan", "Balance not completed or maintained"},
			// 90 to 92 mean one thing in Duilian and another in Jiti; the family
			// that is shown every code reads the two, Duilian's first.
			{"a-deductions", "90", "duilian", "Attack off target"},
			{"a-deductions", "90", "jiti", "Stance or leg technique incorrect"},
			{"a-deductions", "90", "group", "Attack off target; Stance or leg technique incorrect"},
			{"a-deductions", "93", "jiti", "Misses in attack or defense"},
			{"a-deductions", "96", "jiti", "Technique not in unison"},
			// A code whose technique is short already has none.
			{"a-deductions", "50", "changquan", ""},
			{"a-deductions", "70A", "", ""},
			{"choreography", "80", "", "Compulsory technique missing, altered, or added"},
			{"choreography", "86", "taiji", "No music, or music with vocals"},
		} {
			table := def.CodeTables[c.table]
			e := table.Find(ruleset.Code(c.code))
			if e == nil {
				t.Fatalf("%s: no code %s in %s", id, c.code, c.table)
			}
			got := e.ShortFor(c.group)
			if got["en"] != c.want || got["zh"] != "" {
				t.Errorf("%s: code %s for %q: short %v, want %q in English alone", id, c.code, c.group, got, c.want)
			}
		}
		// The head judge's table is one section, so that a chart heads it (3.10).
		choreo := def.CodeTables["choreography"]
		if len(choreo.Sections) != 1 || choreo.Sections[0].Names["en"] != "Choreography" || len(choreo.Sections[0].Codes) != len(choreo.Codes) {
			t.Errorf("%s: the choreography table's sections: %+v", id, choreo.Sections)
		}
	}

	iwuf := shipped(t, "iwuf-2024")
	difficulty, connections := iwuf.CodeTables["difficulty"], iwuf.CodeTables["connections"]
	for code, want := range map[ruleset.Code]string{
		"111A": "Front Leg-Hold Balance", "112A": "Side Kick Leg-Hold Balance",
		"143A": "Low Balance, Leg Forward", "143B": "Low Balance, Leg Behind", "312A": "",
	} {
		e := difficulty.Find(code)
		if e == nil || e.ShortFor("taiji")["en"] != want || e.Short["zh"] != "" {
			t.Errorf("technique %s short %v, want %q in English alone", code, e, want)
		}
	}
	// A connection's ending, shortened in English; its Chinese is the tables'.
	for code, want := range map[ruleset.Code]map[string]string{
		"142A+3": {"en": "180° Turn to Raised-Knee Stance", "zh": "转体 180°成提膝独立"},
		"143A+3": {"en": "180° Turn to Raised-Knee Stance", "zh": "转体 180°成提膝独立"},
		"143B+3": {"en": "Lotus Kick, 180° Turn to Raised-Knee Stance", "zh": "摆莲脚转体 180°成提膝独立"},
		"323A+3": {"en": "Raised-Knee Stance", "zh": "提膝独立"},
		"324B+5": {"en": "Hurdler's Split", "zh": "跌叉"},
	} {
		e := connections.Find(code)
		if e == nil || !reflect.DeepEqual(e.Short, want) {
			t.Errorf("connection %s short %v, want %v", code, e, want)
		}
	}
}
