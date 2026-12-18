package domain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
)

// The views of a ring's seats are made from one read of the ring (22.2), and
// each is what the seat is shown when the ring is read for it alone. What is
// done to one view afterwards (the gateway fills in the seats' connections)
// reaches neither the next view nor what was read, and a judge is shown the
// judge's own inputs whoever's view was made before.
func TestRingViewsOfOneRead(t *testing.T) {
	r, _ := pairRing(t)
	a, d, e, f := r.entries["a"], r.entries["d"], r.entries["e"], r.entries["f"]
	viewers := []Viewer{{Organizer: true}, {}}
	names := []string{"the organizer", "nobody"}
	for _, label := range slices.Sorted(maps.Keys(r.seats)) {
		seat := r.seats[label]
		viewers, names = append(viewers, Viewer{Seat: &seat}), append(names, label)
	}
	marshal := func(v *RingView) string {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	agree := func(when string) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			state, err := r.m.ReadRing(tx, r.ring)
			if err != nil {
				return err
			}
			var first []string
			var views []*RingView
			for _, v := range viewers {
				view := state.View(v)
				views, first = append(views, view), append(first, marshal(view))
			}
			// Each view is written over where a view is its own.
			for _, view := range views {
				for i := range view.Seats {
					view.Seats[i].Connected, view.Seats[i].Position = true, "elsewhere"
				}
				for i := range view.RunningOrder {
					view.RunningOrder[i].Pairable, view.RunningOrder[i].State = true, "changed"
				}
				for i := range view.OrderEvents {
					view.OrderEvents[i].Name = "changed"
				}
				for i := range view.TimeLimits {
					view.TimeLimits[i] = "changed"
				}
				for i := range view.Current {
					view.Current[i].State = "changed"
				}
				if view.NextEvent != nil {
					view.NextEvent.Name = "changed"
				}
				if view.Seat != nil {
					view.Seat.Device = "changed"
				}
				view.Advance = &ViewAdvance{}
			}
			for i, v := range viewers {
				if again := marshal(state.View(v)); again != first[i] {
					t.Errorf("%s: the view of %s after the others were changed\n%s\nwas\n%s", when, names[i], again, first[i])
				}
				alone, err := r.m.BuildRingView(tx, r.ring, v)
				if err != nil {
					return err
				}
				if got := marshal(alone); got != first[i] {
					t.Errorf("%s: the view of %s from the ring's one read\n%s\nread for it alone\n%s", when, names[i], first[i], got)
				}
			}
			return nil
		})
	}
	// own is how many scores a judge's view shows of the current routines,
	// made after the head judge's view of the same read.
	own := func(judge int) (n int) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			state, err := r.m.ReadRing(tx, r.ring)
			if err != nil {
				return err
			}
			head, seat := r.seats["Head judge"], r.seats[fmt.Sprintf("Judge %d", judge)]
			all := 0
			for _, c := range state.View(Viewer{Seat: &head}).Current {
				all += len(c.Inputs.Scores)
			}
			if all < 2 {
				t.Fatalf("the head judge sees %d scores", all)
			}
			for _, c := range state.View(Viewer{Seat: &seat}).Current {
				if c.Inputs != nil {
					n += len(c.Inputs.Scores)
				}
				if c.Result != "" || c.Components != nil || c.Explanation != nil || c.Problems != nil || c.TimedBy != nil {
					t.Errorf("judge %d is shown what is the head judge's: %+v", judge, c)
				}
			}
			return nil
		})
		return n
	}
	agree("no routine on the floor")

	// An IWUF routine, timed.
	r.goTo(a)
	r.must(r.as(r.tk, "", &TimerStart{Entry: a, At: at(10)}))
	r.must(r.as(r.tk, "", &TimerStop{Entry: a, At: at(91)}))
	agree("an IWUF routine, timed")

	// A pair, scored in part: every judge sees the judge's own score and no other.
	r.goTo(d)
	agree("a routine that may take a partner")
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d}))
	r.scores(d, "8.0", "8.1", "8.2")
	r.scores(f, "9.0", "9.1")
	agree("a pair, scored in part")
	if got := fmt.Sprint(own(1), own(3), own(4), own(6)); got != "2 1 0 0" {
		t.Errorf("the scores judges 1, 3, 4 and 6 see of their own: %s, want 2 1 0 0", got)
	}

	// Published, with the comparison the judges are shown, and the next on.
	r.must(r.as(r.judge(4), "", &ScoreSubmit{Entry: d, Value: "8.3"}))
	r.must(r.as(r.judge(3), "", &ScoreSubmit{Entry: f, Value: "9.2"}))
	r.must(r.as(r.judge(4), "", &ScoreSubmit{Entry: f, Value: "9.3"}))
	r.must(r.as(r.head, "", &Publish{Entry: d, Result: r.calc(d).Final(), Both: &PublishPartner{Entry: f, Result: r.calc(f).Final()}, Confirm: Confirmed, At: at(100)}))
	agree("a pair published")
	r.goTo(e)
	r.scores(e, "8.5")
	agree("the next routine, with a result to compare")
	r.read(func(tx *sql.Tx) error {
		state, err := r.m.ReadRing(tx, r.ring)
		if err != nil {
			return err
		}
		one, six := r.seats["Judge 1"], r.seats["Judge 6"]
		// The pair's results have one instant, and either is the last.
		if c := state.View(Viewer{Seat: &one}).LastPublished; c == nil || len(c.Own) != 1 || (c.Own[0] != "8" && c.Own[0] != "9") {
			t.Errorf("judge 1 compares with %+v, want the judge's own score of the pair", c)
		}
		if c := state.View(Viewer{Seat: &six}).LastPublished; c != nil {
			t.Errorf("judge 6, who stood by, compares with %+v", c)
		}
		return nil
	})
}

// The running order goes to the screens that show it, the head judge's and
// the organizer's: a judge's and the timekeeper's views carry none of it,
// where it was nine tenths of what each was sent (22.2).
func TestTheOrderIsForTheScreensThatShowIt(t *testing.T) {
	r := newRing(t)
	r.goTo(r.entries["a"])
	r.read(func(tx *sql.Tx) error {
		state, err := r.m.ReadRing(tx, r.ring)
		if err != nil {
			return err
		}
		if v := state.View(Viewer{Organizer: true}); len(v.RunningOrder) != len(r.entries) || len(v.OrderEvents) != 2 {
			t.Errorf("the organizer is shown %d entries of %d in %d events", len(v.RunningOrder), len(r.entries), len(v.OrderEvents))
		}
		for label, seat := range r.seats {
			v := state.View(Viewer{Seat: &seat})
			switch {
			case seat.Kind == SeatHead:
				if len(v.RunningOrder) != len(r.entries) || len(v.OrderEvents) != 2 {
					t.Errorf("the head judge is shown %d entries of %d in %d events", len(v.RunningOrder), len(r.entries), len(v.OrderEvents))
				}
			case v.RunningOrder != nil || v.OrderEvents != nil:
				t.Errorf("%s is sent the running order: %d entries, %d events", label, len(v.RunningOrder), len(v.OrderEvents))
			}
			// What a seat is told of the order beside it is as it was.
			if !v.HasNext || len(v.Current) != 1 {
				t.Errorf("%s: an entry to call next %v, %d current routines", label, v.HasNext, len(v.Current))
			}
		}
		return nil
	})
}
