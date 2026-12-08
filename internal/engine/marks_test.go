package engine

import (
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"

	"tpz/internal/ruleset"
)

// iwufAStep is the shipped IWUF A-panel agreement: 3 s window, 2 of 3, base 5.0 (D2).
func iwufAStep() *ruleset.Aggregation {
	base := d("5.0")
	return &ruleset.Aggregation{
		Kind:    ruleset.AggTimedAgreement,
		Window:  ruleset.Duration(3 * time.Second),
		Minimum: []ruleset.MinimumRule{{Sizes: ruleset.SizeSet{{Lo: 3, Hi: 3}}, Judges: 2}},
		Base:    &base,
	}
}

func aTable() *ruleset.CodeTable {
	return &ruleset.CodeTable{Kind: ruleset.TableDeduction, Codes: []ruleset.CodeEntry{
		{Code: "10", Value: d("0.1")},
		{Code: "70A", Value: d("0.1")},
		{Code: "71", Value: d("0.3")},
	}}
}

var origin = time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)

// mk makes a mark: position, seconds into the routine, code ("" for uncoded).
func mk(pos int, seconds float64, code string) Mark {
	return Mark{
		ID:       fmt.Sprintf("%d@%g/%s", pos, seconds, code),
		Position: Pos(pos),
		At:       origin.Add(time.Duration(seconds * float64(time.Second))),
		Code:     ruleset.Code(code),
	}
}

func agree(t *testing.T, marks ...Mark) *MarksComponent {
	t.Helper()
	c, err := TimedAgreement(iwufAStep(), aTable(), 3, marks)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAgreementBasic(t *testing.T) {
	// The fixture example: two judges mark 10 within 1.5 s, the third nothing.
	c := agree(t, mk(1, 12.0, "10"), mk(2, 13.5, "10"))
	if c.Value.String() != "4.9" || c.Deductions.String() != "0.1" || c.Minimum != 2 || c.Size != 3 {
		t.Errorf("%+v", c)
	}
	if len(c.Groups) != 1 || !c.Groups[0].Stands || len(c.Groups[0].Marks) != 2 || c.Groups[0].Marks[0].Position != Pos(1) {
		t.Errorf("groups %+v", c.Groups)
	}
	if codes := c.StandingCodes(); len(codes) != 1 || codes[0] != "10" {
		t.Errorf("standing codes %v", codes)
	}
}

func TestAgreementNoMarks(t *testing.T) {
	c := agree(t)
	if c.Value.String() != "5" || len(c.Groups) != 0 || c.Deductions.Sign() != 0 {
		t.Errorf("%+v", c)
	}
}

func TestAgreementWindowIsInclusive(t *testing.T) {
	if c := agree(t, mk(1, 12.0, "10"), mk(2, 15.0, "10")); !c.Groups[0].Stands {
		t.Error("marks exactly 3 s apart should agree")
	}
	c := agree(t, mk(1, 12.0, "10"), mk(2, 15.001, "10"))
	if len(c.Groups) != 2 || c.Groups[0].Stands || c.Groups[1].Stands || c.Value.String() != "5" {
		t.Errorf("marks 3.001 s apart agreed: %+v", c.Groups)
	}
}

func TestAgreementNeedsSameCode(t *testing.T) {
	c := agree(t, mk(1, 12.0, "10"), mk(2, 12.5, "71"))
	if c.Deductions.Sign() != 0 || len(c.Groups) != 2 {
		t.Errorf("%+v", c)
	}
}

func TestAgreementOwnMarksNeverAgree(t *testing.T) {
	// Seat 1 marks 10 twice in quick succession; seat 2 once. The first pair
	// stands; seat 1's second mark can agree only with other seats.
	c := agree(t, mk(1, 12.0, "10"), mk(1, 12.5, "10"), mk(2, 12.2, "10"))
	if c.Deductions.String() != "0.1" || len(c.Groups) != 2 {
		t.Fatalf("%+v", c)
	}
	g := c.Groups[0]
	if !g.Stands || len(g.Marks) != 2 || g.Marks[0].Position != Pos(1) || g.Marks[1].Position != Pos(2) {
		t.Errorf("first group %+v", g)
	}
	if c.Groups[1].Stands || len(c.Groups[1].Marks) != 1 || c.Groups[1].Marks[0].At != mk(1, 12.5, "").At {
		t.Errorf("second group %+v", c.Groups[1])
	}
}

func TestAgreementSameCodeTwiceStandsTwice(t *testing.T) {
	// Two separate errors of the same code, both agreed: two deductions.
	c := agree(t, mk(1, 10.0, "10"), mk(2, 10.4, "10"), mk(1, 20.0, "10"), mk(3, 21.0, "10"))
	if c.Deductions.String() != "0.2" || len(c.StandingCodes()) != 2 {
		t.Errorf("%+v", c)
	}
}

// A failed group consumes only its earliest mark, so the others stay free to
// agree with later marks (design §4.3).
func TestAgreementFailedGroupKeepsOthersFree(t *testing.T) {
	step := iwufAStep()
	step.Minimum[0].Judges = 3
	marks := []Mark{mk(1, 10.0, "10"), mk(2, 12.9, "10"), mk(3, 14.0, "10"), mk(1, 14.5, "10")}
	c, err := TimedAgreement(step, aTable(), 3, marks)
	if err != nil {
		t.Fatal(err)
	}
	// 1@10.0 gathers only 2@12.9: two of three, fails, consumes itself alone.
	// 2@12.9 then gathers 3@14.0 and 1@14.5: three of three, stands.
	if len(c.Groups) != 2 || c.Groups[0].Stands || len(c.Groups[0].Marks) != 1 || !c.Groups[1].Stands || len(c.Groups[1].Marks) != 3 {
		t.Errorf("%+v", c.Groups)
	}
	if c.Value.String() != "4.9" {
		t.Errorf("value %s", c.Value)
	}
}

func TestAgreementIgnoresUncodedMarks(t *testing.T) {
	c := agree(t, mk(1, 12.0, "10"), mk(2, 12.5, ""), mk(3, 13.0, ""))
	if c.Deductions.Sign() != 0 || len(c.Uncoded) != 2 || len(c.Groups) != 1 || c.Groups[0].Stands {
		t.Errorf("%+v", c)
	}
	if c.Uncoded[0].Position != Pos(2) || c.Uncoded[1].Position != Pos(3) {
		t.Errorf("uncoded order %v", c.Uncoded)
	}
}

func TestAgreementTotalOrderTies(t *testing.T) {
	// Same instant: position orders them; same instant and position: id does.
	a, b := mk(2, 12.0, "10"), mk(1, 12.0, "10")
	if !b.Before(a) || a.Before(b) {
		t.Error("position should order equal instants")
	}
	x, y := Mark{ID: "a", Position: Pos(1), At: origin}, Mark{ID: "b", Position: Pos(1), At: origin}
	if !x.Before(y) || y.Before(x) {
		t.Error("id should order equal instants and positions")
	}
	c := agree(t, a, b)
	if c.Groups[0].Marks[0].Position != Pos(1) {
		t.Errorf("group should start from position 1: %+v", c.Groups[0])
	}
}

func TestAgreementErrors(t *testing.T) {
	step, table := iwufAStep(), aTable()
	if _, err := TimedAgreement(step, table, 3, []Mark{mk(1, 1, "99")}); err == nil {
		t.Error("unknown code accepted")
	}
	if _, err := TimedAgreement(step, table, 4, nil); err == nil {
		t.Error("panel size without a minimum rule accepted")
	}
	if _, err := TimedAgreement(step, table, 3, []Mark{mk(4, 1, "10")}); err == nil {
		t.Error("mark from position 4 on a panel of 3 accepted")
	}
	if _, err := TimedAgreement(step, table, 3, []Mark{{ID: "h", Position: HeadPosition, At: origin, Code: "10"}}); err == nil {
		t.Error("head judge mark accepted")
	}
	wrong := iwufAStep()
	wrong.Kind = ruleset.AggTrimmedMean
	if _, err := TimedAgreement(wrong, table, 3, nil); err == nil {
		t.Error("wrong step kind accepted")
	}
	noBase := iwufAStep()
	noBase.Base = nil
	if _, err := TimedAgreement(noBase, table, 3, nil); err == nil {
		t.Error("missing base accepted")
	}
	if _, err := TimedAgreement(step, table, 0, nil); err == nil {
		t.Error("panel of 0 accepted")
	}
}

func TestDoneRule(t *testing.T) {
	if !DoneEnabled(nil) {
		t.Error("Done should be enabled with no marks")
	}
	if !DoneEnabled([]Mark{mk(1, 1, "10"), mk(1, 2, "71")}) {
		t.Error("Done should be enabled when every mark is coded")
	}
	marks := []Mark{mk(1, 1, "10"), mk(1, 2, ""), mk(1, 3, "")}
	if DoneEnabled(marks) || Uncoded(marks) != 2 {
		t.Errorf("Done enabled with %d uncoded", Uncoded(marks))
	}
	if err := ValidateCode(aTable(), "70A"); err != nil {
		t.Errorf("70A rejected: %v", err)
	}
	if err := ValidateCode(aTable(), "70"); err == nil || err.Error() != "code 70 is not in the deduction table" {
		t.Errorf("70: %v", err)
	}
}

// 10.2: the component and its explanation do not depend on arrival order.
func TestAgreementPermutationInvariant(t *testing.T) {
	codes := []string{"10", "70A", "71", ""}
	rapid.Check(t, func(rt *rapid.T) {
		step := iwufAStep()
		step.Minimum[0].Judges = rapid.IntRange(1, 3).Draw(rt, "minimum")
		n := rapid.IntRange(0, 10).Draw(rt, "n")
		marks := make([]Mark, n)
		for i := range marks {
			marks[i] = mk(rapid.IntRange(1, 3).Draw(rt, "pos"), float64(rapid.IntRange(0, 200).Draw(rt, "tenths"))/10, rapid.SampledFrom(codes).Draw(rt, "code"))
			marks[i].ID = fmt.Sprintf("m%d", i)
		}
		want, err := TimedAgreement(step, aTable(), 3, marks)
		if err != nil {
			rt.Fatal(err)
		}
		got, err := TimedAgreement(step, aTable(), 3, rapid.Permutation(marks).Draw(rt, "perm"))
		if err != nil {
			rt.Fatal(err)
		}
		if !got.Value.Equal(want.Value) || len(got.Groups) != len(want.Groups) || len(got.Uncoded) != len(want.Uncoded) {
			rt.Fatalf("permutation changed the outcome: %+v vs %+v", got, want)
		}
		for i := range want.Groups {
			if got.Groups[i].Stands != want.Groups[i].Stands || len(got.Groups[i].Marks) != len(want.Groups[i].Marks) {
				rt.Fatalf("permutation changed group %d", i)
			}
			for j := range want.Groups[i].Marks {
				if got.Groups[i].Marks[j].ID != want.Groups[i].Marks[j].ID {
					rt.Fatalf("permutation changed group %d mark %d", i, j)
				}
			}
		}
		// Every coded mark is in exactly one group; standing groups have distinct positions.
		seen := map[string]int{}
		for _, g := range want.Groups {
			positions := map[Position]bool{}
			for _, m := range g.Marks {
				seen[m.ID]++
				if g.Stands && positions[m.Position] {
					rt.Fatalf("a position agreed with itself in %+v", g)
				}
				positions[m.Position] = true
			}
			if g.Stands && len(g.Marks) < step.Minimum[0].Judges {
				rt.Fatalf("group stood short of the minimum: %+v", g)
			}
		}
		coded := 0
		for _, m := range marks {
			if m.Coded() {
				coded++
				if seen[m.ID] != 1 {
					rt.Fatalf("mark %s in %d groups", m.ID, seen[m.ID])
				}
			}
		}
		if coded+len(want.Uncoded) != n {
			rt.Fatalf("marks lost: %d coded + %d uncoded of %d", coded, len(want.Uncoded), n)
		}
	})
}

// Codes are taken in either case of their letters: 70a and 70A are one code,
// agree with one another, and stand as the table writes them.
func TestAgreementCodesIgnoreCase(t *testing.T) {
	c := agree(t, mk(1, 12.0, "70a"), mk(2, 13.0, "70A"))
	if len(c.Groups) != 1 || !c.Groups[0].Stands || c.Deductions.String() != "0.1" {
		t.Fatalf("groups %+v deductions %s", c.Groups, c.Deductions)
	}
	if codes := c.StandingCodes(); len(codes) != 1 || codes[0] != "70A" {
		t.Errorf("standing codes %v", codes)
	}
	if got, err := CanonicalCode(aTable(), "70a"); err != nil || got != "70A" {
		t.Errorf("canonical 70a = %q, %v", got, err)
	}
	if err := ValidateCode(aTable(), "70c"); err == nil {
		t.Error("70c accepted")
	}
	// An exact match wins where a table really holds both spellings.
	both := &ruleset.CodeTable{Kind: ruleset.TableDeduction, Codes: []ruleset.CodeEntry{{Code: "x1", Value: d("0.1")}, {Code: "X1", Value: d("0.2")}}}
	if e := both.FindFold("X1"); e == nil || e.Value.String() != "0.2" {
		t.Errorf("exact match lost: %+v", e)
	}
}
