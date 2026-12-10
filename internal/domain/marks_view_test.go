package domain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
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

// The judge's own time graph (8.10): a judge of a timed-marks panel is sent
// that panel's time line with its own marks alone. Nothing of it depends on
// another position's marks: not the marks, not where the line begins while
// the routine is untimed, and not the deductions, which stand by agreement.
func TestOwnMarkTimeline(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	sec := func(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }
	// own is what the judge's ring view carries for the current routine.
	own := func(n int) []MarkTimeline {
		t.Helper()
		var tls []MarkTimeline
		seat := r.seats[fmt.Sprintf("Judge %d", n)]
		r.read(func(tx *sql.Tx) error {
			view, err := r.m.BuildRingView(tx, r.ring, Viewer{Seat: &seat})
			if err != nil {
				return err
			}
			if len(view.Current) != 1 {
				t.Fatalf("judge %d sees %d current routines", n, len(view.Current))
			}
			tls = view.Current[0].MarkTimelines
			return nil
		})
		return tls
	}
	// check compares a judge's one time line with the marks wanted, each as
	// "id@seconds" with ":code" when it has one, in order.
	check := func(n int, timed bool, want ...string) MarkTimeline {
		t.Helper()
		tls := own(n)
		if len(tls) != 1 || tls[0].Panel != "A" || tls[0].Positions != 3 || tls[0].Timed != timed {
			t.Fatalf("judge %d's timelines %+v", n, tls)
		}
		tl := tls[0]
		var got []string
		for _, m := range tl.Marks {
			if m.Position != itoa(n) {
				t.Errorf("judge %d is sent position %s's mark %+v", n, m.Position, m)
			}
			s := fmt.Sprintf("%s@%v", strings.TrimPrefix(m.ID, a+"/"+m.Position+"/"), m.Offset.Seconds())
			if m.Code != "" {
				s += ":" + m.Code
			}
			got = append(got, s)
		}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("judge %d's marks %v, want %v", n, got, want)
		}
		if tl.Marks == nil || tl.Deductions == nil || len(tl.Deductions) != 0 || tl.HeadJudge != nil {
			t.Errorf("judge %d's time line carries more than its marks: %+v", n, tl)
		}
		return tl
	}

	// Layout: judges 1-3 are A1-A3. Before any mark each has its empty line.
	check(1, false)
	// A2 marks first, alone; then A1 and A2 agree on code 10 within the window,
	// and A1 makes a mark without a code. The head judge codes a deduction of
	// the A score too (11.3).
	r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "early", At: at(5), Code: "20"}))
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m1", At: at(12), Code: "10"}))
	r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "m1", At: at(12.5), Code: "10"}))
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m2", At: at(20)}))
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "80"}))
	// The head judge's graph has all four marks from the panel's earliest, the
	// agreement that stands and the head judge's own deduction (11.14).
	hj := markTimelines(r.calc(a))
	if len(hj) != 1 || len(hj[0].Marks) != 4 || hj[0].Marks[1].Offset != sec(7) || len(hj[0].Deductions) != 1 || hj[0].Deductions[0].Code != "10" || len(hj[0].HeadJudge) != 1 || hj[0].HeadJudge[0].ID == "" {
		t.Fatalf("head judge's timelines %+v", hj)
	}
	// Untimed, each judge's line begins at its own earliest mark: A1's at 12 s
	// is at zero, though the panel's earliest mark, A2's, is 7 s before it.
	check(1, false, "m1@0:10", "m2@8")
	check(2, false, "early@0:20", "m1@7.5:10")
	check(3, false)

	// Timed: from the timer's start, a mark made before it negative, and the
	// stop on the same line, as on the head judge's graph.
	r.must(r.as(r.tk, "", &TimerStart{Entry: a, At: at(12.5)}))
	check(1, true, "m1@-0.5:10", "m2@7.5")
	check(2, true, "early@-7.5:20", "m1@0:10")
	r.must(r.as(r.tk, "", &TimerStop{Entry: a, At: at(100)}))
	if tl := check(1, true, "m1@-0.5:10", "m2@7.5"); tl.Stop == nil || *tl.Stop != sec(87.5) {
		t.Errorf("stop %v", tl.Stop)
	}
	if tl := check(3, true); tl.Stop == nil || *tl.Stop != sec(87.5) {
		t.Errorf("stop on a line without marks %v", tl.Stop)
	}

	// As it is sent: an empty list of deductions, and no head judge's.
	sent, err := json.Marshal(own(1))
	r.must(err)
	want := `[{"panel":"A","positions":3,"timed":true,"stop":87500000000,"marks":[` +
		`{"id":"` + a + `/1/m1","position":"1","offset":-500000000,"code":"10"},` +
		`{"id":"` + a + `/1/m2","position":"1","offset":7500000000}],"deductions":[]}]`
	if string(sent) != want {
		t.Errorf("judge 1 is sent %s, want %s", sent, want)
	}

	// A judge of a score panel (B1) or a checklist panel (C1) gets none.
	for _, n := range []int{4, 8} {
		if tls := own(n); tls != nil {
			t.Errorf("judge %d, not on a timed-marks panel, is sent %+v", n, tls)
		}
	}
	// Nor does a judge of an event without a timed-marks panel, scoring
	// (judge 1) or standing by (judge 6).
	r.goTo(r.entries["d"])
	for _, n := range []int{1, 6} {
		if tls := own(n); tls != nil {
			t.Errorf("judge %d in a USWU event is sent %+v", n, tls)
		}
	}
}
