package domain

import (
	"testing"
	"time"
)

// The time graph (11.14): marks from the earliest one while the routine is
// untimed, from the timer's start once it is timed; a standing deduction
// spans its first and last matched marks.
func TestMarkTimeline(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	// Layout: judges 1-3 are A1-A3. Two agree on code 10 within the window; a third mark has no code.
	r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "m1", At: at(13.5), Code: "10"}))
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m1", At: at(12), Code: "10"}))
	r.must(r.as(r.judge(3), "", &MarkAdd{Entry: a, Mark: "m1", At: at(40)}))

	sec := func(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }
	check := func(timed bool, offsets ...float64) {
		t.Helper()
		tls := markTimelines(r.calc(a))
		if len(tls) != 1 || tls[0].Panel != "A" || tls[0].Positions != 3 || tls[0].Timed != timed {
			t.Fatalf("timelines %+v", tls)
		}
		tl := tls[0]
		if len(tl.Marks) != 3 {
			t.Fatalf("marks %+v", tl.Marks)
		}
		for i, want := range []struct{ position, code string }{{"1", "10"}, {"2", "10"}, {"3", ""}} {
			m := tl.Marks[i]
			if m.Position != want.position || m.Code != want.code || m.Offset != sec(offsets[i]) {
				t.Errorf("mark %d = %+v, want position %s code %q at %v", i, m, want.position, want.code, sec(offsets[i]))
			}
		}
		if len(tl.Deductions) != 1 {
			t.Fatalf("deductions %+v", tl.Deductions)
		}
		if d := tl.Deductions[0]; d.Code != "10" || d.Value != "0.1" || d.From != sec(offsets[0]) || d.To != sec(offsets[1]) {
			t.Errorf("deduction %+v", d)
		}
	}
	check(false, 0, 1.5, 28)

	// Timed: from the start, and a mark made before it is negative.
	r.must(r.as(r.tk, "", &TimerStart{Entry: a, At: at(12.5)}))
	check(true, -0.5, 1, 27.5)
	r.must(r.as(r.tk, "", &TimerStop{Entry: a, At: at(100)}))
	if tl := markTimelines(r.calc(a))[0]; tl.Stop == nil || *tl.Stop != sec(87.5) {
		t.Errorf("stop %v", tl.Stop)
	}
}
