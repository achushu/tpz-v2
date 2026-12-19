package engine

import (
	"strings"
	"testing"

	"tpz/internal/ruleset"
)

// onceStep is the shipped capped sum of version 2: positional caps, both
// dependencies, and each combination counted once.
func onceStep() *ruleset.Aggregation {
	a := cappedStep(true, true, true)
	once := true
	a.EachCombinationOnce = &once
	return a
}

func scoreOnce(t *testing.T, decl *Declaration, lists ...string) *ElementsComponent {
	t.Helper()
	c, err := CappedSum(onceStep(), decl, mustAgree(t, decl, lists...))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A combination is repeated when the same codes in the same order were
// declared earlier, in any section; one that shares a technique with another,
// or is part of a longer one, is not.
func TestRepeatedCombinations(t *testing.T) {
	marks := func(decl *Declaration) string {
		var sb strings.Builder
		for _, r := range decl.Repeated() {
			if r {
				sb.WriteByte('r')
			} else {
				sb.WriteByte('.')
			}
		}
		return sb.String()
	}
	// 323B+1 | 312A+1 | 323B+1 again, and once more in the second section.
	if got := marks(declare(t, "323B+1 312A+1 323B+1", "323B+1")); got != "....rrrr" {
		t.Errorf("repeats %s", got)
	}
	// 312A+323B+1 (four elements), then 323B+1, 323B and 312A, each a
	// combination of its own.
	if got := marks(declare(t, "312A+323B+1 323B+1 323B 312A", "")); got != "........" {
		t.Errorf("combinations that differ %s", got)
	}
	// A technique alone, declared twice.
	if got := marks(declare(t, "323C 312A", "323C")); got != "..r" {
		t.Errorf("a technique alone %s", got)
	}
}

// IWUF 2024, Article 22 §2.3: a repeated combination earns nothing, whether
// its first attempt stood or failed, and does not count in the grade profile.
func TestRepeatedCombinationCountsAtItsFirstAttempt(t *testing.T) {
	decl := declare(t, "323B+1 323B+1", "")
	// The first attempt fails, the second is confirmed: nothing is earned.
	c := scoreOnce(t, decl, "ffcc", "ffcc", "ffcc")
	if statuses(c) != "failed failed repeated repeated" || !c.Value.IsZero() {
		t.Errorf("first failed: %s = %s", statuses(c), c.Value)
	}
	// The first attempt stands: it earns once, 0.3 + 0.15.
	c = scoreOnce(t, decl, "cccc", "cccc", "cccc")
	if statuses(c) != "confirmed confirmed repeated repeated" || c.Value.String() != "0.45" {
		t.Errorf("first confirmed: %s = %s", statuses(c), c.Value)
	}
	if grades := strings.Join(c.ConfirmedGrades(), ""); grades != "BB" {
		t.Errorf("grades %s", grades)
	}
	for _, e := range c.Elements[2:] {
		if !e.Earned.IsZero() || !e.LostToCap.IsZero() || e.VoidedBy != nil {
			t.Errorf("a repeated element %+v", e)
		}
	}
	// The judges' findings on the repeat void nothing: a mismatch on its
	// connection leaves the first attempt's technique standing (D3).
	c = scoreOnce(t, decl, "cccm", "cccm", "cccm")
	if statuses(c) != "confirmed confirmed repeated repeated" || c.Value.String() != "0.45" {
		t.Errorf("a mismatch on the repeat: %s = %s", statuses(c), c.Value)
	}
	// Combinations that share a technique, or lie one inside another, all count.
	decl = declare(t, "312A+323B+1 323B+1 323B", "")
	c = scoreOnce(t, decl, "ccccccc", "ccccccc", "ccccccc")
	if strings.Contains(statuses(c), "repeated") || c.Value.String() != "1.55" { // 0.2+0.3+0.3+0.3, 0.15×3
		t.Errorf("combinations that differ: %s = %s", statuses(c), c.Value)
	}
}

// A repeated element adds nothing to its class's running total, so it never
// cuts the value of a later, different element (D4); without the flag the
// step values every declared element, as it always did.
func TestRepeatedCombinationLeavesTheCapAlone(t *testing.T) {
	decl := declare(t, "323C 323C 323C 323C 312B", "")
	c := scoreOnce(t, decl, "ccccc", "ccccc", "ccccc")
	if statuses(c) != "confirmed repeated repeated repeated confirmed" || c.Value.String() != "0.7" || c.ByClass["technique"].Declared.String() != "0.7" {
		t.Errorf("counted once: %s = %s, declared %s", statuses(c), c.Value, c.ByClass["technique"].Declared)
	}
	// Left out, the flag is false: four 0.4 techniques use the cap of 1.4 up
	// and 312B earns nothing.
	c = score(t, decl, "ccccc", "ccccc", "ccccc")
	if strings.Contains(statuses(c), "repeated") || c.Value.String() != "1.4" || !c.Elements[4].Earned.IsZero() {
		t.Errorf("without the flag: %s = %s", statuses(c), c.Value)
	}
	off := cappedStep(true, true, true)
	no := false
	off.EachCombinationOnce = &no
	if c, err := CappedSum(off, decl, mustAgree(t, decl, "ccccc", "ccccc", "ccccc")); err != nil || c.Value.String() != "1.4" {
		t.Errorf("with the flag false: %v %v", c, err)
	}
}

// The shipped definition end to end, with the explanation's line (10.7).
func TestRepeatedCombinationInTheShippedDefinition(t *testing.T) {
	def := iwufDefinition(t)
	all := Checklist{Outcomes: []Outcome{Confirmed, Confirmed, Confirmed, Confirmed}}
	in := Inputs{Style: "changquan", Declared: []string{"323B+1", "", "323B+1", ""},
		Scores: map[string][]Score{"B": {{Position: Pos(1), Value: d("2.50")}}},
	}
	for p := 1; p <= 3; p++ {
		cl := all
		cl.Position = Pos(p)
		in.Checklists = map[string][]Checklist{"C": append(in.Checklists["C"], cl)}
	}
	res, err := Compute(def, in)
	if err != nil {
		t.Fatal(err)
	}
	if c := res.Components["C"]; c.Value.String() != "0.45" || res.Final.String() != "7.95" {
		t.Errorf("C %s, final %s", c.Value, res.Final)
	}
	if lines := strings.Join(res.Explain(def), "\n"); !strings.Contains(lines, "323B+1 (0.15) repeated: the combination was declared before and counts once") {
		t.Errorf("the explanation:\n%s", lines)
	}
}
