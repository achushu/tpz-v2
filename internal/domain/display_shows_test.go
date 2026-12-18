package domain

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// TestDisplayShowsARoutinesInputsOnlyAsTheOptionsSay (22.2, 14.3, 14.10,
// 14.11; display-refresh-design.md §3): the rule by which a ring's display is
// passed over, kind by kind and under every setting of the options. A
// routine's inputs are shown by their option; a score, a Done and a reopened
// position never; and every other kind always: the kinds the package handles,
// and one it does not know. The result screen's options decide nothing.
func TestDisplayShowsARoutinesInputsOnlyAsTheOptionsSay(t *testing.T) {
	timer := []string{"timer.start", "timer.stop", "timer.reset"}
	deductions := []string{"mark.add", "mark.code", "mark.remove", "adjustment.add", "adjustment.remove"}
	difficulty := []string{"checklist.mark", "checklist.submit"}
	cleared := []string{"panel.clear"}
	never := []string{"score.submit", "marks.done", "panel.reopen"}
	inputs := slices.Concat(timer, deductions, difficulty, cleared, never)
	for _, kind := range inputs {
		if kinds[kind] == nil {
			t.Errorf("%s is in the rule and is no kind of command: was it renamed?", kind)
		}
	}
	if len(inputs) != 14 {
		t.Fatalf("%d kinds of input, and the rule's table has 14", len(inputs))
	}
	others := []string{"a.kind.added.later"}
	for _, kind := range Kinds() {
		if !slices.Contains(inputs, kind) {
			others = append(others, kind)
		}
	}
	for _, kind := range []string{"publish", "reopen", "ring.next", "pair.form", "display.mode", "competition.update", "entry.update"} {
		if !slices.Contains(others, kind) {
			t.Errorf("%s is not among the kinds that are always shown", kind)
		}
	}
	for i := range 16 {
		o := DisplayOptions{ShowTimer: i&1 != 0, LiveDeductions: i&2 != 0, LiveDifficulty: i&4 != 0}
		if i&8 != 0 {
			// The result screen's options, turned the other way.
			o.Language, o.ResultTime, o.ShowScores, o.RandomizeScores, o.ShowRank = "zh", 45*time.Second, true, true, true
		}
		when := fmt.Sprintf("timer=%t, deductions=%t, difficulty=%t", o.ShowTimer, o.LiveDeductions, o.LiveDifficulty)
		want := map[string]bool{}
		for _, kind := range never {
			want[kind] = false
		}
		for _, kind := range timer {
			want[kind] = o.ShowTimer
		}
		for _, kind := range deductions {
			want[kind] = o.LiveDeductions
		}
		for _, kind := range difficulty {
			want[kind] = o.LiveDifficulty
		}
		for _, kind := range cleared {
			want[kind] = o.LiveDeductions || o.LiveDifficulty
		}
		for _, kind := range others {
			want[kind] = true
		}
		for kind, shown := range want {
			if got := DisplayShows(kind, o); got != shown {
				t.Errorf("%s: %s shown %t, want %t", when, kind, got, shown)
			}
		}
	}
	// With the options as they are when nothing was set, no input is shown.
	for _, kind := range inputs {
		if DisplayShows(kind, DisplayOptionsOf(nil)) {
			t.Errorf("%s is shown with the options as they are when nothing was set", kind)
		}
	}
}
