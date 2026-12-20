package domain

import (
	"database/sql"
	"encoding/json"
	"testing"

	"tpz/internal/store"
)

// Marks lock at Done (8.3, 8.8): a position that has given Done has its marks
// refused any change until the head judge reopens it or its panel (7.5, 11.8).
func TestMarksAreRefusedAfterDone(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	// Layout: judges 1-3 are A1-A3.
	for n := 1; n <= 2; n++ {
		r.must(r.as(r.judge(n), "", &MarkAdd{Entry: a, Mark: "m1", At: at(float64(10 + n)), Code: "10"}))
		r.must(r.as(r.judge(n), "", &MarksDone{Entry: a}))
	}
	refused := func(step string, judge, dones int) {
		t.Helper()
		const text = "has given Done; the head judge must reopen it"
		err := r.as(r.judge(judge), "", &MarkAdd{Entry: a, Mark: "m2", At: at(20)})
		rejectedWith(t, err, CodeWrongState, text)
		err = r.as(r.judge(judge), "", &MarkCode{Entry: a, Mark: "m1", Code: "20"})
		rejectedWith(t, err, CodeWrongState, text)
		err = r.as(r.judge(judge), "", &MarkCode{Entry: a, Mark: "m1", Code: ""})
		rejectedWith(t, err, CodeWrongState, text)
		err = r.as(r.judge(judge), "", &MarkRemove{Entry: a, Mark: "m1"})
		rejectedWith(t, err, CodeWrongState, text)
		c := r.calc(a)
		for _, m := range c.Inputs.Marks {
			if m.Code != "10" {
				t.Errorf("%s: a mark changed: %+v", step, m)
			}
		}
		if len(c.Inputs.Marks) != 2 || len(c.Inputs.Dones) != dones {
			t.Errorf("%s: %d marks, %d Dones", step, len(c.Inputs.Marks), len(c.Inputs.Dones))
		}
	}
	refused("after Done", 1, 2)
	refused("after Done", 2, 2)
	// The refusal names the position.
	err := r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "m3", At: at(21)})
	rejectedWith(t, err, CodeWrongState, "position A2 has given Done")
	// A position that has not given Done is untouched by the others'.
	r.must(r.as(r.judge(3), "", &MarkAdd{Entry: a, Mark: "m1", At: at(13)}))
	r.must(r.as(r.judge(3), "", &MarkCode{Entry: a, Mark: "m1", Code: "10"}))
	r.must(r.as(r.judge(3), "", &MarkRemove{Entry: a, Mark: "m1"}))

	// One position reopened: its marks are the judge's again, the other's stay locked.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A", Position: "1"}))
	refused("A1 reopened", 2, 1)
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m2", At: at(20)}))
	r.must(r.as(r.judge(1), "", &MarkCode{Entry: a, Mark: "m2", Code: "20"}))
	r.must(r.as(r.judge(1), "", &MarkRemove{Entry: a, Mark: "m2"}))
	r.must(r.as(r.judge(1), "", &MarksDone{Entry: a}))
	refused("A1 Done again", 1, 2)

	// The whole panel reopened.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A"}))
	for n := 1; n <= 2; n++ {
		r.must(r.as(r.judge(n), "", &MarkCode{Entry: a, Mark: "m1", Code: "20"}))
		r.must(r.as(r.judge(n), "", &MarkCode{Entry: a, Mark: "m1", Code: "10"}))
		r.must(r.as(r.judge(n), "", &MarksDone{Entry: a}))
	}
	refused("the panel reopened and Done again", 1, 2)
	r.verify()
}

// Done is held back while the routine's timer runs (8.8): it locks the marks,
// and the judge is still marking.
func TestDoneIsRefusedWhileTheTimerRuns(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	const running = "still being timed"
	// Never timed: Done is the judge's to give (8.1).
	r.must(r.as(r.judge(1), "", &MarksDone{Entry: a}))

	r.must(r.as(r.tk, "", &TimerStart{Entry: a, At: at(10)}))
	// A Done given before the start stands (the judge's to avoid).
	if c := r.calc(a); len(c.Inputs.Dones) != 1 {
		t.Errorf("Dones after the start: %+v", c.Inputs.Dones)
	}
	// Running: refused, with or without marks, coded or not. Marks are taken as ever.
	err := r.as(r.judge(2), "", &MarksDone{Entry: a})
	rejectedWith(t, err, CodeWrongState, running)
	r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "m1", At: at(12)}))
	err = r.as(r.judge(2), "", &MarksDone{Entry: a})
	rejectedWith(t, err, CodeWrongState, running)
	r.must(r.as(r.judge(2), "", &MarkCode{Entry: a, Mark: "m1", Code: "10"}))
	err = r.as(r.judge(2), "", &MarksDone{Entry: a})
	rejectedWith(t, err, CodeWrongState, running)

	// Stopped: accepted. A stop taken again (6.4) leaves it stopped.
	r.must(r.as(r.tk, "", &TimerStop{Entry: a, At: at(70)}))
	r.must(r.as(r.judge(2), "", &MarksDone{Entry: a}))
	r.must(r.as(r.tk, "", &TimerStop{Entry: a, At: at(72), Again: true}))
	r.must(r.as(r.judge(3), "", &MarksDone{Entry: a}))

	// Reset: not running, so Done is taken; started again: refused again.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A"}))
	r.must(r.as(r.tk, "", &TimerReset{Entry: a, Confirm: Confirmed}))
	r.must(r.as(r.judge(1), "", &MarksDone{Entry: a}))
	r.must(r.as(r.tk, "", &TimerStart{Entry: a, At: at(100)}))
	err = r.as(r.judge(3), "", &MarksDone{Entry: a})
	rejectedWith(t, err, CodeWrongState, running)
	r.must(r.as(r.tk, "", &TimerStop{Entry: a, At: at(160)}))
	r.must(r.as(r.judge(3), "", &MarksDone{Entry: a}))
	r.verify()
}

// A log written before marks locked at Done can hold a mark changed after
// Done, and the Done went with the change. Such a log must replay to the
// state it made: the refusal is in prepare, and apply still withdraws.
func TestALogWithAMarkChangedAfterDoneReplays(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m1", At: at(11), Code: "10"}))
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m2", At: at(15), Code: "10"}))
	seat := r.seats["Judge 1"]
	// old logs an entry as the server accepted it then: the prepared payload, with no check of Done.
	old := func(c Command) {
		t.Helper()
		payload, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		r.n++
		if _, err := r.s.Transact(ctx, func(tx *store.Tx) error {
			_, err := tx.Append(store.Command{ID: "old" + string(rune('a'+r.n%26)) + c.Kind(), Actor: seatActor(seat), Kind: c.Kind(), Target: c.Target(), Payload: payload})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	dones := func() int {
		var n int
		r.read(func(tx *sql.Tx) error {
			return tx.QueryRow("SELECT count(*) FROM dones WHERE entry_id=?", a).Scan(&n)
		})
		return n
	}
	for _, change := range []Command{
		&MarkAdd{Entry: a, Panel: "A", Position: "1", Mark: "m3", At: at(20), Code: "20", SeatID: seat.ID},
		&MarkCode{Entry: a, Panel: "A", Position: "1", Mark: "m1", Code: "20"},
		&MarkRemove{Entry: a, Panel: "A", Position: "1", Mark: "m2"},
	} {
		r.must(r.as(r.judge(1), "", &MarksDone{Entry: a}))
		if dones() != 1 {
			t.Fatalf("before %s: %d Dones", change.Kind(), dones())
		}
		old(change)
		if dones() != 0 {
			t.Errorf("%s after Done in an old log left the Done", change.Kind())
		}
	}
	c := r.calc(a)
	if len(c.Inputs.Marks) != 2 {
		t.Errorf("marks %+v", c.Inputs.Marks)
	}
	r.verify()
}
