package domain

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"tpz/internal/engine"
	"tpz/internal/store"
)

// ringFixture is a ring with ten seats, an IWUF event (entries a, b, c) and
// a USWU event (entries d, e), each with head judge and timekeeper seats.
type ringFixture struct {
	*fixture
	seats   map[string]Seat
	iw, us  string
	entries map[string]string // letter -> entry id
	head    store.Actor
	tk      store.Actor
}

func newRing(t *testing.T) *ringFixture {
	t.Helper()
	f, seats, iw, us := seated(t, 10)
	r := &ringFixture{fixture: f, seats: seats, iw: iw, us: us, entries: map[string]string{}}
	r.head = seatActor(seats["Head judge"])
	r.tk = seatActor(seats["Timekeeper"])
	for i, letter := range []string{"a", "b", "c"} {
		c := f.competitor("c"+letter, "Competitor "+strings.ToUpper(letter))
		r.entries[letter] = f.do(&EntryCreate{Key: "iw/" + letter, Event: iw, Competitor: c, Declared: []string{"312A+324B", "", "", ""}})
		_ = i
	}
	for _, letter := range []string{"d", "e"} {
		c := f.competitor("c"+letter, "Competitor "+strings.ToUpper(letter))
		r.entries[letter] = f.do(&EntryCreate{Key: "us/" + letter, Event: us, Competitor: c})
	}
	return r
}

// at is a server-time instant n seconds into the run "r1".
func at(sec float64) Instant {
	d := time.Duration(sec * float64(time.Second))
	return Instant{Run: "r1", Mono: d, Wall: time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC).Add(d)}
}

func (r *ringFixture) cursor() *Cursor {
	r.t.Helper()
	var c *Cursor
	r.read(func(tx *sql.Tx) error {
		var err error
		c, err = GetCursor(tx, r.ring)
		return err
	})
	return c
}

func (r *ringFixture) letterOf(entryID string) string {
	for l, id := range r.entries {
		if id == entryID {
			return l
		}
	}
	return "?"
}

// publishDirect stands in for the publish command of task 17 where a test
// only needs a routine to be published.
func (r *ringFixture) setState(entry, state string) {
	r.t.Helper()
	if _, err := r.s.Transact(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec("UPDATE routines SET state=? WHERE entry_id=?", state, entry)
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
}

func rejectedWith(t *testing.T, err error, code, text string) {
	t.Helper()
	r, ok := IsRejection(err)
	if !ok {
		t.Fatalf("not rejected: %v", err)
	}
	if r.Code != code || !strings.Contains(r.Message, text) {
		t.Errorf("rejected with %q %q, want %q containing %q", r.Code, r.Message, code, text)
	}
}

func TestCursorNavigation(t *testing.T) {
	r := newRing(t)
	// Nothing current yet: next goes to the first entry; a stale expectation is refused.
	if err := r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: "x"}}); err == nil {
		t.Fatal("stale next accepted")
	}
	if err := r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring}}); err != nil {
		t.Fatal(err)
	}
	c := r.cursor()
	if r.letterOf(c.EntryID) != "a" {
		t.Fatalf("cursor at %s", r.letterOf(c.EntryID))
	}
	// Moving off an unpublished routine that has begun needs confirmation (5.4); a judge may not navigate.
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: c.EntryID, Mark: "m1", At: at(5)}))
	err := r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: c.EntryID}})
	rejectedWith(t, err, CodeConfirmation, "not published")
	if err := r.as(seatActor(r.seats["Judge 1"]), "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: c.EntryID, Confirm: Confirmed}}); err == nil {
		t.Error("a judge navigated")
	}
	// Pass over a: next goes to b; a stays unpublished in place (13.7).
	if err := r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: c.EntryID, Confirm: Confirmed}}); err != nil {
		t.Fatal(err)
	}
	if r.letterOf(r.cursor().EntryID) != "b" {
		t.Fatalf("cursor at %s", r.letterOf(r.cursor().EntryID))
	}
	// Publish b (stand-in) and c; next skips c and crosses into the USWU event
	// with position changes recorded (5.7).
	r.setState(r.entries["b"], RoutinePublished)
	r.setState(r.entries["c"], RoutinePublished)
	if err := r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: r.entries["b"]}}); err != nil {
		t.Fatal(err)
	}
	if r.letterOf(r.cursor().EntryID) != "d" {
		t.Fatalf("cursor at %s", r.letterOf(r.cursor().EntryID))
	}
	last := mustList(r.s.Entries(ctx, 0, 0))
	move := last[len(last)-1]
	var payload RingNext
	if err := jsonUnmarshal(move.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Move == nil || payload.Move.FromEvent != r.iw || payload.Move.ToEvent != r.us || len(payload.Move.PositionChanges) == 0 {
		t.Errorf("move %+v", payload.Move)
	}
	if !strings.Contains(strings.Join(payload.Move.PositionChanges, ";"), "Judge 6: B3 -> standing by") {
		t.Errorf("position changes %v", payload.Move.PositionChanges)
	}
	// Previous goes back to c even though it is published; goto reaches a; next from a skips b and c.
	if err := r.as(r.head, "", &RingPrevious{cursorCommon{Ring: r.ring, Expect: r.entries["d"], Confirm: Confirmed}}); err != nil {
		t.Fatal(err)
	}
	if r.letterOf(r.cursor().EntryID) != "c" {
		t.Fatalf("previous went to %s", r.letterOf(r.cursor().EntryID))
	}
	if err := r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring, Expect: r.entries["c"]}, Entry: r.entries["a"]}); err != nil {
		t.Fatal(err)
	}
	err = r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring, Expect: r.entries["a"], Confirm: Confirmed}, Entry: r.entries["a"]})
	rejectedWith(t, err, CodeWrongState, "already current")
	if err := r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: r.entries["a"], Confirm: Confirmed}}); err != nil {
		t.Fatal(err)
	}
	if r.letterOf(r.cursor().EntryID) != "d" {
		t.Fatalf("next from a went to %s", r.letterOf(r.cursor().EntryID))
	}
	// Withdrawn entries leave the running order (13.5): withdraw e, then
	// nothing is left after d; reinstating e brings it back.
	r.do(&EntryUpdate{ID: r.entries["e"], Status: ptr(StatusWithdrawn)})
	err = r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: r.entries["d"], Confirm: Confirmed}})
	rejectedWith(t, err, CodeWrongState, "no unpublished entries left")
	r.do(&EntryUpdate{ID: r.entries["e"], Status: ptr(StatusActive)})
	if err := r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: r.entries["d"], Confirm: Confirmed}}); err != nil {
		t.Fatal(err)
	}
	err = r.as(r.head, "", &RingPrevious{cursorCommon{Ring: r.ring, Expect: r.entries["e"], Confirm: Confirmed}})
	if err != nil {
		t.Fatal(err)
	}
	// Goto an entry outside the ring's order is refused.
	err = r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring, Expect: r.entries["d"], Confirm: Confirmed}, Entry: "nope"})
	rejectedWith(t, err, CodeNotFound, "not in this ring")
	// The routine states were never touched by navigation (5.1, 5.6).
	r.read(func(tx *sql.Tx) error {
		for l, id := range r.entries {
			rt, _ := GetRoutine(tx, id)
			want := RoutineScoring
			if l == "b" || l == "c" {
				want = RoutinePublished
			}
			if rt.State != want {
				t.Errorf("routine %s is %s", l, rt.State)
			}
		}
		return nil
	})
}

// TestLeavingARoutineAsksOnlyOnceItHasBegun (5.4): an unpublished routine with
// nothing given and no timing is left without a confirmation, and one with
// anything given, by a judge or by the head judge, or with its timer started,
// is not. What was taken back again leaves nothing to ask about.
func TestLeavingARoutineAsksOnlyOnceItHasBegun(t *testing.T) {
	r := newRing(t)
	a, b := r.entries["a"], r.entries["b"]
	leave := func() error {
		return r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: a}})
	}
	untouched := func(when string) {
		t.Helper()
		if err := leave(); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if at := r.cursor().EntryID; at != b {
			t.Fatalf("%s: next went to %s", when, r.letterOf(at))
		}
		r.goTo(a)
	}
	r.goTo(a)
	untouched("nothing given")

	// Each of these alone is asked about; undone, it is not.
	r.must(r.as(r.tk, "", &TimerStart{Entry: a, At: at(1)}))
	rejectedWith(t, leave(), CodeConfirmation, "not published")
	r.must(r.as(r.tk, "", &TimerReset{Entry: a, Confirm: Confirmed}))
	untouched("the timer reset")

	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m1", At: at(5)}))
	rejectedWith(t, leave(), CodeConfirmation, "not published")
	r.must(r.as(r.judge(1), "", &MarkRemove{Entry: a, Mark: "m1"}))
	untouched("the mark removed")

	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Value: "0.1", Reason: "uniform"}))
	rejectedWith(t, leave(), CodeConfirmation, "not published")
	r.must(r.as(r.head, "", &AdjustmentRemove{Entry: a, Adjustment: r.calc(a).Inputs.Adjustments[0].ID}))
	untouched("the adjustment removed")

	// Done with no marks: the judge saw nothing to deduct.
	r.must(r.as(r.judge(1), "", &MarksDone{Entry: a}))
	rejectedWith(t, leave(), CodeConfirmation, "not published")
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A", Position: "1"}))
	untouched("Done withdrawn")

	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 1, Outcome: engine.Failed}))
	rejectedWith(t, leave(), CodeConfirmation, "not published")

	// Of a pair, either routine's input is asked about.
	d, e := r.entries["d"], r.entries["e"]
	r.goTo(d)
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: e, Expect: d}))
	r.must(r.as(r.judge(1), "", &ScoreSubmit{Entry: e, Value: "8.5"}))
	err := r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring, Expect: d}, Entry: b})
	rejectedWith(t, err, CodeConfirmation, "not published")
}

// "Next" asks no more of the store however many published routines it passes:
// it is prepared with every ring waiting, and from an early routine of a ring
// nearly finished it passed some hundreds (22.2).
func TestNextDoesNotAskForEachEntryPassed(t *testing.T) {
	r := newRing(t)
	passed := []string{r.entries["e"]}
	for _, key := range []string{"g", "h", "i", "j"} {
		passed = append(passed, r.do(&EntryCreate{Key: "us/" + key, Event: r.us, Competitor: r.competitor("c"+key, "Competitor "+key)}))
	}
	last := r.do(&EntryCreate{Key: "us/k", Event: r.us, Competitor: r.competitor("ck", "Competitor k")})
	d := r.entries["d"]
	r.goTo(d)
	next := func() (to string, asked int) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			q := &countingDB{DB: tx}
			c := &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: d, Confirm: Confirmed}}
			if err := c.prepare(&prep{tx: q, model: r.m, req: Request{Actor: r.head}}); err != nil {
				return err
			}
			to, asked = c.Move.To, q.asked
			return nil
		})
		return to, asked
	}
	to, before := next()
	if to != passed[0] {
		t.Fatalf("next goes to %s, want the entry after the current one", to)
	}
	for _, id := range passed {
		r.setState(id, RoutinePublished)
	}
	to, after := next()
	if to != last {
		t.Fatalf("next goes to %s, want the one entry left unpublished", to)
	}
	if after != before {
		t.Errorf("%d queries passing %d published routines, %d passing none", after, len(passed), before)
	}
}

// TestNextEvent (19.11): the event a ring is at is that of its first entry
// that is current or unpublished, and finding it asks no more of a ring with
// more routines behind it. The readiness check, asked every few seconds,
// asked once for each of them: some two thousand queries by the evening. The
// ring is completed when every routine is published, whatever is current.
func TestNextEvent(t *testing.T) {
	r := newRing(t)
	next := func() (event string, completed bool, asked int) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			q := &countingDB{DB: tx}
			ev, done, err := NextEvent(q, r.ring)
			if err != nil {
				return err
			}
			if ev != nil {
				event = ev.ID
			}
			completed, asked = done, q.asked
			return nil
		})
		return event, completed, asked
	}
	event, completed, before := next()
	if event != r.iw || completed {
		t.Fatalf("a ring that has not begun is at %s (completed %v), want its first event", event, completed)
	}
	// An unpublished routine before the current one still names its event.
	r.goTo(r.entries["d"])
	r.setState(r.entries["a"], RoutinePublished)
	if event, _, _ := next(); event != r.iw {
		t.Errorf("with b and c to come the ring is at %s, want the first event", event)
	}
	for _, l := range []string{"b", "c"} {
		r.setState(r.entries[l], RoutinePublished)
	}
	event, _, after := next()
	if event != r.us {
		t.Errorf("with the first event published the ring is at %s, want the second", event)
	}
	if after != before {
		t.Errorf("%d queries with three routines published, %d with none", after, before)
	}
	// The current entry's event, though its routine is published; and none
	// when the ring has nothing current and nothing left.
	r.setState(r.entries["d"], RoutinePublished)
	if event, completed, _ := next(); event != r.us || completed {
		t.Errorf("with the current routine published and one to come the ring is at %s (completed %v), want the second event", event, completed)
	}
	r.setState(r.entries["e"], RoutinePublished)
	if event, completed, _ := next(); event != r.us || !completed {
		t.Errorf("with every routine published the ring is at %s (completed %v), want its current entry's event, completed", event, completed)
	}
	if _, err := r.s.Transact(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec("DELETE FROM cursors WHERE ring_id=?", r.ring)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if event, completed, _ := next(); event != "" || !completed {
		t.Errorf("a ring with nothing left is at %s (completed %v), want no event, completed", event, completed)
	}
}

func TestCursorRefusesAnEventTheRingCannotRun(t *testing.T) {
	r := newRing(t)
	r.do(&RingSeats{Ring: r.ring, Judges: 5, Timekeeper: true}) // IWUF needs 3+1+3
	err := r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring}})
	rejectedWith(t, err, CodeWrongState, `cannot run "IWUF": its layout for iwuf-2024 v2 is not valid`)
	// The USWU event runs fine with five seats.
	if err := r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring}, Entry: r.entries["d"]}); err != nil {
		t.Fatal(err)
	}
	r.verify()
}

func TestTimer(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	// Timing needs a current routine.
	err := r.as(r.tk, "", &TimerStart{Entry: a, At: at(10)})
	rejectedWith(t, err, CodeWrongState, "not the ring's current one")
	if err := r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring}, Entry: a}); err != nil {
		t.Fatal(err)
	}
	// An instant is required (6.6); a judge may not time.
	err = r.as(r.tk, "", &TimerStart{Entry: a})
	rejectedWith(t, err, CodeInvalid, "needs its instant")
	if err := r.as(seatActor(r.seats["Judge 2"]), "", &TimerStart{Entry: a, At: at(10)}); err == nil {
		t.Error("a judge started the timer")
	}
	// Timekeeper starts; the head judge's near-simultaneous start is stale and names who was first (6.3).
	if err := r.as(r.tk, "", &TimerStart{Entry: a, At: at(10)}); err != nil {
		t.Fatal(err)
	}
	err = r.as(r.head, "", &TimerStart{Entry: a, At: at(10.2)})
	rejectedWith(t, err, CodeStale, "already started by the seat "+r.seats["Timekeeper"].ID)
	// Stop before start is invalid; stop by the head judge works; a second stop is stale.
	err = r.as(r.head, "", &TimerStop{Entry: a, At: at(5)})
	rejectedWith(t, err, CodeInvalid, "before the start")
	if err := r.as(r.head, "", &TimerStop{Entry: a, At: at(95.5)}); err != nil {
		t.Fatal(err)
	}
	err = r.as(r.tk, "", &TimerStop{Entry: a, At: at(96)})
	rejectedWith(t, err, CodeStale, "already stopped by the seat "+r.seats["Head judge"].ID)
	timed := func(want time.Duration, stoppedBy string) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			tm, err := GetTimer(tx, a)
			if err != nil {
				return err
			}
			d, ok, spans := tm.Duration()
			if !ok || spans || d != want || tm.StartedBy.ID != r.seats["Timekeeper"].ID || tm.StoppedBy.ID != r.seats[stoppedBy].ID {
				t.Errorf("timer %+v: %v %v %v", tm, d, ok, spans)
			}
			if tm.Start.Wall.Format("15:04:05") != "09:00:10" {
				t.Errorf("start wall %v", tm.Start.Wall)
			}
			return nil
		})
	}
	timed(85500*time.Millisecond, "Head judge")
	// The views name who started and who stopped it by seat (6.1), for the timekeeper and the
	// head judge; a judge's view says nothing of it.
	timedBy := func(viewer string) *ViewTimedBy {
		var by *ViewTimedBy
		r.read(func(tx *sql.Tx) error {
			seat := r.seats[viewer]
			view, err := r.m.BuildRingView(tx, r.ring, Viewer{Seat: &seat})
			if err != nil {
				return err
			}
			by = view.Current[0].TimedBy
			return nil
		})
		return by
	}
	if by := timedBy("Timekeeper"); by == nil || by.Start == nil || by.Stop == nil || *by.Start != (ViewWho{Kind: SeatTimekeeper}) || *by.Stop != (ViewWho{Kind: SeatHead}) {
		t.Errorf("timed by, as the timekeeper sees it: %+v", by)
	}
	if by := timedBy("Judge 2"); by != nil {
		t.Errorf("a judge is told who timed: %+v", by)
	}
	// Stop pressed again on the stopped timer takes the time again from the same start (6.4):
	// the later instant stands, by whoever pressed it, and an earlier one arriving after it is stale.
	if err := r.as(r.head, "", &TimerStop{Entry: a, At: at(98), Again: true}); err != nil {
		t.Fatal(err)
	}
	timed(88*time.Second, "Head judge")
	if err := r.as(r.tk, "", &TimerStop{Entry: a, At: at(99.5), Again: true}); err != nil {
		t.Fatal(err)
	}
	timed(89500*time.Millisecond, "Timekeeper")
	if by := timedBy("Head judge"); by == nil || by.Stop == nil || *by.Stop != (ViewWho{Kind: SeatTimekeeper}) {
		t.Errorf("stopped by, after the timekeeper took the time again: %+v", by)
	}
	err = r.as(r.head, "", &TimerStop{Entry: a, At: at(99), Again: true})
	rejectedWith(t, err, CodeStale, "stopped later, by the seat "+r.seats["Timekeeper"].ID)
	timed(89500*time.Millisecond, "Timekeeper")
	// Reset needs confirmation, then the timer can start again.
	err = r.as(r.head, "", &TimerReset{Entry: a})
	rejectedWith(t, err, CodeConfirmation, "discards the routine's timing")
	if err := r.as(r.head, "", &TimerReset{Entry: a, Confirm: Confirmed}); err != nil {
		t.Fatal(err)
	}
	// A stop sent as taken again that finds nothing started is stale; one that finds the timer
	// running stops it.
	err = r.as(r.head, "", &TimerStop{Entry: a, At: at(119), Again: true})
	rejectedWith(t, err, CodeStale, "has not been started")
	if err := r.as(r.head, "", &TimerStart{Entry: a, At: at(120)}); err != nil {
		t.Fatal(err)
	}
	// The display carries the running time only when the organizer has
	// configured it to (6.1); by default it does not.
	displayTimer := func() *Timer {
		var tm *Timer
		r.read(func(tx *sql.Tx) error {
			v, err := r.m.BuildDisplayView(tx, r.ring)
			if err != nil {
				return err
			}
			if len(v.Current) != 1 {
				t.Fatalf("display current %+v", v.Current)
			}
			tm = v.Current[0].Timer
			return nil
		})
		return tm
	}
	if tm := displayTimer(); tm != nil {
		t.Errorf("display shows the timer by default: %+v", tm)
	}
	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayShowTimer: true}})
	if tm := displayTimer(); tm == nil || tm.Start == nil {
		t.Errorf("display timer when configured: %+v", tm)
	}
	// Timing across a server restart falls back to the wall clock and says so.
	stop := Instant{Run: "r2", Mono: 3 * time.Second, Wall: at(120).Wall.Add(80 * time.Second)}
	if err := r.as(r.tk, "", &TimerStop{Entry: a, At: stop}); err != nil {
		t.Fatal(err)
	}
	r.read(func(tx *sql.Tx) error {
		tm, _ := GetTimer(tx, a)
		d, ok, spans := tm.Duration()
		if !ok || !spans || d != 80*time.Second {
			t.Errorf("cross-run duration %v %v %v", d, ok, spans)
		}
		return nil
	})
	// A published routine takes no timer commands (5.2).
	r.setState(a, RoutinePublished)
	err = r.as(r.head, "", &TimerReset{Entry: a, Confirm: Confirmed})
	rejectedWith(t, err, CodeWrongState, "published")
}

func TestMovingAwayKeepsTiming(t *testing.T) {
	r := newRing(t)
	a, b := r.entries["a"], r.entries["b"]
	if err := r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring}, Entry: a}); err != nil {
		t.Fatal(err)
	}
	if err := r.as(r.tk, "", &TimerStart{Entry: a, At: at(1)}); err != nil {
		t.Fatal(err)
	}
	if err := r.as(r.tk, "", &TimerStop{Entry: a, At: at(61)}); err != nil {
		t.Fatal(err)
	}
	if err := r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring, Expect: a, Confirm: Confirmed}, Entry: b}); err != nil {
		t.Fatal(err)
	}
	// b has no timer; a's timing is there when it becomes current again (5.5).
	if err := r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring, Expect: b, Confirm: Confirmed}, Entry: a}); err != nil {
		t.Fatal(err)
	}
	r.read(func(tx *sql.Tx) error {
		tm, _ := GetTimer(tx, a)
		if d, ok, _ := tm.Duration(); !ok || d != time.Minute {
			t.Errorf("timing lost: %v %v", d, ok)
		}
		if tb, _ := GetTimer(tx, b); tb != nil {
			t.Errorf("b has a timer %+v", tb)
		}
		return nil
	})
}

// The ring view reads the states and names of its running order for the
// whole ring at once (22.2): every place must read as the entry's own
// routine and competitor do, published or not yet begun, and the other
// views that count published routines must count the same.
func TestRunningOrderStatesAndNamesMatchTheRecords(t *testing.T) {
	r := newRing(t)
	d := r.entries["d"]
	r.goTo(d)
	r.scoreAll(d, "8.5")
	r.publish(d)
	head := r.seats["Head judge"]
	r.read(func(tx *sql.Tx) error {
		view, err := r.m.BuildRingView(tx, r.ring, Viewer{Seat: &head})
		if err != nil {
			return err
		}
		if len(view.RunningOrder) != len(r.entries) {
			t.Fatalf("%d places for %d entries", len(view.RunningOrder), len(r.entries))
		}
		published := 0
		for _, o := range view.RunningOrder {
			want := RoutineScoring
			if rt, _ := GetRoutine(tx, o.Entry); rt != nil {
				want = rt.State
			}
			en, _ := GetEntry(tx, o.Entry)
			comp, _ := GetCompetitor(tx, en.CompetitorID)
			if o.State != want || o.Competitor != comp.Name || comp.Name == "" {
				t.Errorf("entry %s: state %q name %q, the records say %q %q", r.letterOf(o.Entry), o.State, o.Competitor, want, comp.Name)
			}
			if o.State == RoutinePublished {
				published++
			}
		}
		if published != 1 {
			t.Errorf("%d places published, want the one", published)
		}
		ops, err := r.m.BuildOpsView(tx)
		if err != nil {
			return err
		}
		if ops.Rings[0].DisplayMode != DisplayLive {
			t.Errorf("a display never set reads %q", ops.Rings[0].DisplayMode)
		}
		venue, err := r.m.BuildVenueView(tx)
		if err != nil {
			return err
		}
		if ops.Rings[0].Published != 1 || ops.Rings[0].Total != len(r.entries) || venue.Rings[0].Published != 1 || venue.Rings[0].Total != len(r.entries) {
			t.Errorf("operations %d of %d, venue %d of %d", ops.Rings[0].Published, ops.Rings[0].Total, venue.Rings[0].Published, venue.Rings[0].Total)
		}
		return nil
	})
}

// A withdrawn entry stays in the order the head judge sees, in its place and
// marked, so that the order still reads as one printed before (5.13). It cannot
// be called or paired, and "next", "previous" and auto-advance pass it.
func TestWithdrawnEntriesStayInTheOrderShown(t *testing.T) {
	r := newRing(t)
	r.goTo(r.entries["a"])
	head := r.seats["Head judge"]
	shown := func() (string, *RingView) {
		var view *RingView
		r.read(func(tx *sql.Tx) (err error) {
			view, err = r.m.BuildRingView(tx, r.ring, Viewer{Seat: &head})
			return err
		})
		s := ""
		for _, o := range view.RunningOrder {
			s += r.letterOf(o.Entry)
			if o.Withdrawn {
				s += "-"
			}
			if o.Current {
				s += "*"
			}
			if o.Withdrawn && (o.Current || o.Pairable) {
				t.Errorf("the withdrawn %s reads current %v, pairable %v", r.letterOf(o.Entry), o.Current, o.Pairable)
			}
		}
		return s, view
	}
	is := func(want string, hasNext bool) {
		t.Helper()
		if got, view := shown(); got != want || view.HasNext != hasNext {
			t.Errorf("the order reads %s with next %v, want %s with next %v", got, view.HasNext, want, hasNext)
		}
	}
	at := func(letter string) cursorCommon {
		return cursorCommon{Ring: r.ring, Expect: r.entries[letter], Confirm: Confirmed}
	}
	is("a*bcde", true)
	r.do(&EntryUpdate{ID: r.entries["b"], Status: ptr(StatusWithdrawn)})
	is("a*b-cde", true)
	rejectedWith(t, r.as(r.head, "", &RingGoto{cursorCommon: at("a"), Entry: r.entries["b"]}), CodeNotFound, "not in this ring")
	if err := r.as(r.head, "", &RingNext{cursorCommon: at("a"), Auto: true}); err != nil {
		t.Fatal(err)
	}
	is("ab-c*de", true)
	if err := r.as(r.head, "", &RingPrevious{at("c")}); err != nil {
		t.Fatal(err)
	}
	is("a*b-cde", true)

	// In the event that takes pairs, a partner is offered until withdrawn.
	r.goTo(r.entries["d"])
	pairable := func() (out string) {
		_, view := shown()
		for _, o := range view.RunningOrder {
			if o.Pairable {
				out += r.letterOf(o.Entry)
			}
		}
		return out
	}
	if got := pairable(); got != "e" {
		t.Errorf("offered as a partner of d: %q, want e", got)
	}
	r.do(&EntryUpdate{ID: r.entries["e"], Status: ptr(StatusWithdrawn)})
	if got := pairable(); got != "" {
		t.Errorf("offered as a partner of d with e withdrawn: %q", got)
	}
	is("ab-cd*e-", false)

	// The one on the floor withdrawn is marked and no longer current; reinstated, it is as it was.
	r.do(&EntryUpdate{ID: r.entries["d"], Status: ptr(StatusWithdrawn), Confirm: Confirmed})
	is("ab-cd-e-", false)
	r.do(&EntryUpdate{ID: r.entries["d"], Status: ptr(StatusActive)})
	r.do(&EntryUpdate{ID: r.entries["b"], Status: ptr(StatusActive)})
	is("abcd*e-", false)
}

// An entry that leaves the ring's order while it is current leaves the ring
// where it stood: "next" goes on from there and does not go back to an entry
// passed before it, and "previous" goes to the one before (5.3).
func TestNavigationAfterTheCurrentEntryLeft(t *testing.T) {
	type step func(r *ringFixture)
	withdraw := func(letter string) step {
		return func(r *ringFixture) {
			r.do(&EntryUpdate{ID: r.entries[letter], Status: ptr(StatusWithdrawn), Confirm: Confirmed})
		}
	}
	toRing := func(event func(r *ringFixture) string, ring int, place func(r *ringFixture) *Place) step {
		return func(r *ringFixture) {
			r.do(&EventUpdate{ID: event(r), Ring: &r.rings[ring], Place: place(r), Confirm: Confirmed})
		}
	}
	iw, us := func(r *ringFixture) string { return r.iw }, func(r *ringFixture) string { return r.us }
	last := func(r *ringFixture) *Place { return nil }
	for _, c := range []struct {
		name           string
		at             string
		steps          []step
		next, previous string // "" when there is none
	}{
		{"withdrawn", "b", []step{withdraw("b")}, "c", "a"},
		{"the first of the ring withdrawn", "a", []step{withdraw("a")}, "b", ""},
		{"the last of its event withdrawn", "c", []step{withdraw("c")}, "d", "b"},
		{"the last of the ring withdrawn", "e", []step{withdraw("e")}, "", "d"},
		{"withdrawn, and its event placed after the next one", "b", []step{withdraw("b"), func(r *ringFixture) {
			r.do(&EventUpdate{ID: r.iw, Place: &Place{After: r.us}, Confirm: Confirmed})
		}}, "c", "a"},
		{"moved to an event of another ring", "b", []step{func(r *ringFixture) {
			other := r.do(&EventCreate{Key: "other", Name: "Other", Ring: r.rings[1], Ruleset: iwuf, Style: "changquan"})
			r.do(&EntryUpdate{ID: r.entries["b"], Event: &other, Confirm: Confirmed})
		}}, "c", "a"},
		{"its event moved to another ring", "b", []step{toRing(iw, 1, last)}, "d", ""},
		{"the last event moved to another ring", "d", []step{toRing(us, 1, last)}, "", "c"},
		{"withdrawn, and its event moved to another ring", "b", []step{withdraw("b"), toRing(iw, 1, last)}, "d", ""},
		{"its event moved to another ring and back", "b", []step{toRing(iw, 1, last),
			toRing(iw, 0, func(r *ringFixture) *Place { return &Place{Before: r.us} })}, "c", "a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, way := range []struct{ name, want string }{{"next", c.next}, {"previous", c.previous}} {
				r := newRing(t)
				r.goTo(r.entries[c.at])
				for _, s := range c.steps {
					s(r)
				}
				// The ring view offers Next where the command would take it.
				if way.name == "next" {
					r.read(func(tx *sql.Tx) error {
						s, err := r.m.ReadRing(tx, r.ring)
						if err == nil && s.hasNext != (c.next != "") {
							t.Errorf("the view offers next: %v", s.hasNext)
						}
						return err
					})
				}
				common := cursorCommon{Ring: r.ring, Expect: r.entries[c.at]}
				var cmd Command = &RingNext{cursorCommon: common}
				if way.name == "previous" {
					cmd = &RingPrevious{common}
				}
				err := r.as(r.head, "", cmd)
				if way.want == "" {
					rejectedWith(t, err, CodeWrongState, "no")
				} else if err != nil {
					t.Fatalf("%s: %v", way.name, err)
				} else if got := r.letterOf(r.cursor().EntryID); got != way.want {
					t.Errorf("%s went to %s, want %s", way.name, got, way.want)
				}
				r.verify()
			}
		})
	}
}

// The entries a ring has passed without a published result, which "next" does
// not come to again (5.3), in the operations view and flagged in the manage view.
func TestEntriesLeftBehind(t *testing.T) {
	type step func(r *ringFixture)
	goTo := func(letter string) step { return func(r *ringFixture) { r.goTo(r.entries[letter]) } }
	published := func(letters ...string) step {
		return func(r *ringFixture) {
			for _, l := range letters {
				r.setState(r.entries[l], RoutinePublished)
			}
		}
	}
	withdraw := func(letter string) step {
		return func(r *ringFixture) {
			r.do(&EntryUpdate{ID: r.entries[letter], Status: ptr(StatusWithdrawn), Confirm: Confirmed})
		}
	}
	add := func(r *ringFixture) {
		r.entries["n"] = r.do(&EntryCreate{Key: "iw/n", Event: r.iw, Competitor: r.competitor("cn", "Competitor N"), Declared: []string{"312A+324B", "", "", ""}})
	}
	for _, c := range []struct {
		name  string
		steps []step
		want  string
	}{
		{"not started", nil, ""},
		{"at the first", []step{goTo("a")}, ""},
		{"one passed", []step{published("a"), goTo("c")}, "b"},
		{"all before published", []step{published("a", "b"), goTo("c")}, ""},
		{"the one on the floor published", []step{published("a", "b", "c"), goTo("c")}, ""},
		{"the current one withdrawn", []step{published("a"), goTo("c"), withdraw("c")}, "b"},
		{"the first withdrawn while current", []step{goTo("a"), withdraw("a")}, ""},
		{"one passed withdrawn", []step{published("a"), goTo("c"), withdraw("b")}, ""},
		{"one added to an earlier event", []step{published("a", "b", "c"), goTo("d"), add}, "n"},
		{"one added to the event on the floor", []step{published("a", "b"), goTo("c"), add}, ""},
		{"an event moved in front of the current one", []step{published("a"), goTo("b"), func(r *ringFixture) {
			r.do(&EventUpdate{ID: r.us, Place: &Place{Before: r.iw}, Confirm: Confirmed})
		}}, "de"},
		{"all published", []step{published("a", "b", "c", "d", "e"), goTo("e")}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRing(t)
			for _, s := range c.steps {
				s(r)
			}
			r.read(func(tx *sql.Tx) error {
				ops, err := r.m.BuildOpsView(tx)
				if err != nil {
					return err
				}
				listed := ""
				for _, o := range ops.Rings[0].Behind {
					listed += r.letterOf(o.Entry)
				}
				if listed != c.want {
					t.Errorf("the operations view lists %q, want %q", listed, c.want)
				}
				manage, err := r.m.BuildManageView(tx)
				if err != nil {
					return err
				}
				flagged := ""
				for _, ev := range manage.Events {
					for _, e := range ev.Entries {
						if e.Behind {
							flagged += r.letterOf(e.ID)
						}
					}
				}
				if flagged != c.want {
					t.Errorf("the manage view flags %q, want %q", flagged, c.want)
				}
				return nil
			})
		})
	}
}
