package domain

import (
	"database/sql"
	"testing"

	"tpz/internal/engine"
)

// A deduction the head judge makes by code is given its reason by the server:
// the code and its name as the rules word it, never its short name, since the
// reason is kept with the result (3.11, 11.3). A declared technique carries
// its short name to the checklist (9.1).
func TestShortNamesInAReasonAndADeclaration(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "86"}))
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "72"}))
	var reasons []string
	r.read(func(tx *sql.Tx) error {
		in, err := GetInputs(tx, a)
		if err != nil {
			return err
		}
		for _, adj := range in.Adjustments {
			reasons = append(reasons, adj.Reason)
		}
		return nil
	})
	if len(reasons) != 2 || reasons[0] != "86 Events Requiring Musical Accompaniment: No music or music which includes vocals/lyrics" || reasons[1] != "72 Fall" {
		t.Errorf("the reasons written: %q", reasons)
	}

	def := r.calc(a).Def
	decl, err := engine.ParseDeclaration(def, "taiji", []string{"143A+3", "312A", "", ""})
	if err != nil {
		t.Fatal(err)
	}
	els := decl.Elements
	if len(els) != 3 || els[0].Short["en"] != "Low Balance, Leg Forward" || els[0].Names["en"] != "Low Balance with Leg Stretched Forward" ||
		els[1].Short["en"] != "180° Turn to Raised-Knee Stance" || len(els[2].Short) != 0 {
		t.Errorf("the declared elements: %+v", els)
	}
}
