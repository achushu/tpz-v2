package ring

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
	"tpz/internal/store"
)

var ctx = context.Background()

// world is the Lakeside competition (domaintest): one ring of five judges
// and a USWU event of three entries, with scores given so that each routine
// can be published.
type world struct {
	*domaintest.World
	t       *testing.T
	ring    string
	entries []string
	head    store.Actor
	judges  []store.Actor
}

var organizer = domaintest.Organizer

func newWorld(t *testing.T, settings domain.Settings) *world {
	t.Helper()
	w := &world{World: domaintest.New(t, nil), t: t}
	l := w.Lakeside(settings)
	w.ring, w.entries, w.head, w.judges = l.Ring.ID, l.Entries, l.Ring.Head, l.Ring.Judges
	return w
}

func (w *world) cursor() string {
	var id string
	w.Store.Read(ctx, func(tx *sql.Tx) error {
		c, err := domain.GetCursor(tx, w.ring)
		id = c.EntryID
		return err
	})
	return id
}

func (w *world) publishCurrent() {
	w.t.Helper()
	entry := w.cursor()
	for i := 0; i < 4; i++ {
		w.Do(w.judges[i], &domain.ScoreSubmit{Entry: entry, Value: "8.0"})
	}
	w.Do(w.head, &domain.Publish{Entry: entry, Result: "8.00", Confirm: domain.Confirmed, At: domain.Instant{Run: "r", Wall: time.Now()}})
}

// fakeTimers captures scheduled functions so that tests fire them by hand.
type fakeTimers struct {
	mu     sync.Mutex
	fns    []func()
	delays []time.Duration
}

func (f *fakeTimers) afterFunc(d time.Duration, fn func()) *time.Timer {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fns = append(f.fns, fn)
	f.delays = append(f.delays, d)
	// A real timer far in the future stands in for the handle; Stop works on it.
	return time.AfterFunc(time.Hour, func() {})
}

func (f *fakeTimers) fireLast() {
	f.mu.Lock()
	fn := f.fns[len(f.fns)-1]
	f.mu.Unlock()
	fn()
}

func TestAutoAdvanceMovesOnAfterPublish(t *testing.T) {
	w := newWorld(t, domain.Settings{SettingAutoAdvance: true, SettingAutoAdvanceSeconds: 3.0})
	ft := &fakeTimers{}
	a := New(w.Store, w.Model, nil)
	a.afterFunc = ft.afterFunc
	w.Do(w.head, func() domain.Command { c := &domain.RingNext{}; c.Ring = w.ring; return c }())
	if w.cursor() != w.entries[0] {
		t.Fatalf("cursor %s", w.cursor())
	}
	w.publishCurrent()
	if !a.Pending(w.ring) || len(ft.delays) != 1 || ft.delays[0] != 3*time.Second {
		t.Fatalf("not scheduled: pending=%v delays=%v", a.Pending(w.ring), ft.delays)
	}
	ft.fireLast()
	if w.cursor() != w.entries[1] || a.Pending(w.ring) {
		t.Errorf("after firing: cursor %s pending %v", w.cursor(), a.Pending(w.ring))
	}
	// The move is the server's and marked auto.
	entries, _ := w.Store.Entries(ctx, 0, 0)
	last := entries[len(entries)-1]
	if last.Kind != "ring.next" || last.Actor.Kind != store.ActorSystem {
		t.Errorf("auto move %+v", last)
	}
	// Head judge navigation cancels a pending advance; a fired stale advance does nothing.
	w.publishCurrent()
	if !a.Pending(w.ring) {
		t.Fatal("not scheduled after second publish")
	}
	c := &domain.RingNext{}
	c.Ring, c.Expect = w.ring, w.entries[1]
	w.Do(w.head, c)
	if a.Pending(w.ring) {
		t.Error("head judge navigation did not cancel the advance")
	}
	ft.fireLast() // stale: the cursor is already at entry 2
	if w.cursor() != w.entries[2] {
		t.Errorf("stale advance moved the ring: %s", w.cursor())
	}
	// With the last entry published there is nowhere to go; nothing is logged.
	w.publishCurrent()
	before, _ := w.Store.LastSeq(ctx)
	ft.fireLast()
	after, _ := w.Store.LastSeq(ctx)
	if before != after {
		t.Errorf("advance at the end logged something")
	}
}

// A competition whose settings were never touched advances: the organizer
// turns auto-advance off, not on.
func TestAutoAdvanceOnByDefault(t *testing.T) {
	for _, tc := range []struct {
		settings domain.Settings
		want     bool
	}{
		{nil, true},
		{domain.Settings{}, true},
		{domain.Settings{SettingAutoAdvanceSeconds: 3.0}, true},
		{domain.Settings{SettingAutoAdvance: true}, true},
		{domain.Settings{SettingAutoAdvance: false}, false},
	} {
		if got := Enabled(tc.settings); got != tc.want {
			t.Errorf("Enabled(%v) = %v, want %v", tc.settings, got, tc.want)
		}
	}
	w := newWorld(t, nil)
	ft := &fakeTimers{}
	a := New(w.Store, w.Model, nil)
	a.afterFunc = ft.afterFunc
	c := &domain.RingNext{}
	c.Ring = w.ring
	w.Do(w.head, c)
	w.publishCurrent()
	if !a.Pending(w.ring) || len(ft.delays) != 1 || ft.delays[0] != DefaultAdvanceDelay {
		t.Fatalf("not scheduled with untouched settings: pending=%v delays=%v", a.Pending(w.ring), ft.delays)
	}
	ft.fireLast()
	if w.cursor() != w.entries[1] {
		t.Errorf("after firing: cursor %s", w.cursor())
	}
}

func TestAutoAdvanceOffWhenTurnedOffAndSurvivesRestart(t *testing.T) {
	w := newWorld(t, domain.Settings{SettingAutoAdvance: false})
	ft := &fakeTimers{}
	a := New(w.Store, w.Model, nil)
	a.afterFunc = ft.afterFunc
	c := &domain.RingNext{}
	c.Ring = w.ring
	w.Do(w.head, c)
	w.publishCurrent()
	if a.Pending(w.ring) || len(ft.fns) != 0 {
		t.Fatal("auto-advance scheduled while off")
	}
	// Turn it on, then "restart": a new advancer over the reopened store
	// finds the published current routine and arms the advance (17.2).
	w.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{SettingAutoAdvance: true}})
	w.Store.Close()
	s2, err := store.Open(w.Dir, w.Model, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	w.Store = s2
	ft2 := &fakeTimers{}
	a2 := New(s2, w.Model, nil)
	a2.afterFunc = ft2.afterFunc
	if err := a2.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if !a2.Pending(w.ring) || ft2.delays[0] != DefaultAdvanceDelay {
		t.Fatalf("restart did not arm the advance: %v %v", a2.Pending(w.ring), ft2.delays)
	}
	ft2.fireLast()
	if w.cursor() != w.entries[1] {
		t.Errorf("after restart advance: %s", w.cursor())
	}
}

// device registers a device as the gateway would and returns its actor.
func (w *world) device(label string) store.Actor {
	w.t.Helper()
	reg := &domain.DeviceRegister{Label: label}
	w.Do(store.Actor{Kind: store.ActorDevice}, reg)
	return store.Actor{Kind: store.ActorDevice, ID: reg.ID}
}

func (w *world) lastEntry() store.Entry {
	w.t.Helper()
	entries, err := w.Store.Entries(ctx, 0, 0)
	if err != nil || len(entries) == 0 {
		w.t.Fatalf("reading the log: %v", err)
	}
	return entries[len(entries)-1]
}

// A head judge sitting down in a ring that has no current entry calls its
// first one (5.10). A judge sitting down calls nothing, and a ring under way
// stays where it is when the head judge seat changes hands.
func TestHeadJudgeJoiningCallsTheFirstEntry(t *testing.T) {
	w := newWorld(t, nil)
	New(w.Store, w.Model, nil)
	tablet := w.device("Tablet")
	w.Do(tablet, &domain.SeatClaim{Seat: w.judges[0].ID, Device: tablet.ID})
	if got := w.cursor(); got != "" {
		t.Fatalf("a judge joining moved the ring to %s", got)
	}
	laptop := w.device("Laptop")
	w.Do(laptop, &domain.SeatClaim{Seat: w.head.ID, Device: laptop.ID})
	if got := w.cursor(); got != w.entries[0] {
		t.Fatalf("after the head judge joined the cursor is %q, want the first entry %s", got, w.entries[0])
	}
	// The move is an ordinary next, the server's own, in the log like any other.
	if last := w.lastEntry(); last.Kind != "ring.next" || last.Actor.Kind != store.ActorSystem || last.Actor.ID != "ring-start" {
		t.Errorf("the first call is logged as %+v", last)
	}

	c := &domain.RingNext{}
	c.Ring, c.Expect, c.Confirm = w.ring, w.entries[0], domain.Confirmed
	w.Do(w.head, c)
	spare := w.device("Spare")
	w.Do(organizer, &domain.SeatAssign{Seat: w.head.ID, Device: spare.ID})
	if got := w.cursor(); got != w.entries[1] {
		t.Errorf("a handover moved a ring under way to %s", got)
	}
	if last := w.lastEntry(); last.Kind != "seat.assign" {
		t.Errorf("a handover of a ring under way logged %s after it", last.Kind)
	}
}

// A head judge who comes to a ring by a move that waited for another ring's next
// event has sat down there like any other (4.5, 5.10): the first entry is called.
func TestHeadJudgeMovedAtTheNextEventCallsTheFirstEntry(t *testing.T) {
	w := newWorld(t, nil)
	New(w.Store, w.Model, nil)
	competitor := &domain.CompetitorCreate{Key: "late", Name: "Late Entry"}
	w.Do(organizer, competitor)
	entered := func(key, ring string) string {
		ev := &domain.EventCreate{Key: key, Name: key, Ring: ring, Ruleset: domain.RulesetRef{ID: "uswu-ten-point", Version: 2}}
		w.Do(organizer, ev)
		en := &domain.EntryCreate{Key: key + "/late", Event: ev.ID, Competitor: competitor.ID}
		w.Do(organizer, en)
		return en.ID
	}
	next := entered("us-next", w.ring)
	other := &domain.RingCreate{Key: "ring-2", Name: "Ring 2"}
	w.Do(organizer, other)
	w.Do(organizer, &domain.RingSeats{Ring: other.ID, Judges: 5, Timekeeper: true})
	first := entered("us-other", other.ID)

	laptop := w.device("Laptop")
	w.Do(laptop, &domain.SeatClaim{Seat: w.head.ID, Device: laptop.ID})
	w.Do(organizer, &domain.SeatAssign{Seat: w.Ring(other.ID).Head.ID, Device: laptop.ID, When: "next-event"})
	cursor := func() (id string) {
		w.Store.Read(ctx, func(tx *sql.Tx) error {
			c, err := domain.GetCursor(tx, other.ID)
			id = c.EntryID
			return err
		})
		return id
	}
	if got := cursor(); got != "" {
		t.Fatalf("a move that waits called %s", got)
	}
	g := &domain.RingGoto{Entry: next}
	g.Ring, g.Expect, g.Confirm = w.ring, w.entries[0], domain.Confirmed
	w.Do(w.head, g)
	if got := cursor(); got != first {
		t.Errorf("after the head judge was moved there the ring is at %q, want its first entry %s", got, first)
	}
}

// A ring that cannot run its first event is left without a current entry
// when the head judge joins, and nothing is logged for the attempt; the head
// judge calls the first entry once the organizer has fixed the seats.
func TestHeadJudgeJoiningARingThatCannotRun(t *testing.T) {
	w := newWorld(t, nil)
	New(w.Store, w.Model, nil)
	w.Do(organizer, &domain.RingSeats{Ring: w.ring, Judges: 1, Timekeeper: true})
	laptop := w.device("Laptop")
	w.Do(laptop, &domain.SeatClaim{Seat: w.head.ID, Device: laptop.ID})
	if got := w.cursor(); got != "" {
		t.Fatalf("a ring with an invalid layout was moved to %s", got)
	}
	if last := w.lastEntry(); last.Kind != "seat.claim" {
		t.Errorf("the refused first call logged %s", last.Kind)
	}
}

// A pending advance is reported with the entry it advances from and the
// instant it is due, for the head judge's count down (5.12), and whoever
// asked is told when one is armed, outside any read of the store.
func TestPendingAdvanceIsReported(t *testing.T) {
	w := newWorld(t, domain.Settings{SettingAutoAdvance: true, SettingAutoAdvanceSeconds: 3.0})
	ft := &fakeTimers{}
	now := domain.Instant{Run: "run", Mono: 40 * time.Second, Wall: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	a := New(w.Store, w.Model, func() domain.Instant { return now })
	a.afterFunc = ft.afterFunc
	var told []string
	a.OnArmed = func(ring string) {
		told = append(told, ring)
		// The gateway rebuilds views here, which reads the store.
		if err := w.Store.Read(ctx, func(tx *sql.Tx) error { _, err := domain.GetCursor(tx, ring); return err }); err != nil {
			t.Errorf("reading the store when told: %v", err)
		}
		if _, _, ok := a.Due(ring); !ok {
			t.Error("told of an advance that is not reported")
		}
	}
	if _, _, ok := a.Due(w.ring); ok {
		t.Error("an advance is reported before any publish")
	}
	c := &domain.RingNext{}
	c.Ring = w.ring
	w.Do(w.head, c)
	w.publishCurrent()
	from, due, ok := a.Due(w.ring)
	if !ok || from != w.entries[0] || due.Run != "run" || due.Mono != 43*time.Second || !due.Wall.Equal(now.Wall.Add(3*time.Second)) {
		t.Errorf("due %v from %s (ok %v)", due, from, ok)
	}
	if len(told) != 1 || told[0] != w.ring {
		t.Errorf("told %v", told)
	}
	// The head judge moves first: nothing is pending, and nothing is told.
	c = &domain.RingNext{}
	c.Ring, c.Expect = w.ring, w.entries[0]
	w.Do(w.head, c)
	if _, _, ok := a.Due(w.ring); ok {
		t.Error("an advance is reported after the head judge moved")
	}
	if len(told) != 1 {
		t.Errorf("told again: %v", told)
	}
	// A restart arms the advance of a ring left on a published routine, and tells of it.
	w.publishCurrent()
	a.Stop()
	b := New(w.Store, w.Model, func() domain.Instant { return now })
	b.afterFunc = ft.afterFunc
	var again []string
	b.OnArmed = func(ring string) { again = append(again, ring) }
	if err := b.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if from, _, ok := b.Due(w.ring); !ok || from != w.entries[1] || len(again) != 1 {
		t.Errorf("after a restart: from %s ok %v told %v", from, ok, again)
	}
}
