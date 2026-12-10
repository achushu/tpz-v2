// Package domaintest is what a test outside internal/domain builds a
// competition with: a location in a temporary folder with the model over
// it, commands issued as an actor, a ring's seats as the actors who sit in
// them, and the one small competition several packages test against.
//
// It is for tests only. The tests of internal/domain and internal/store
// cannot use it (it imports both) and keep their own fixtures.
package domaintest

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// Organizer is the actor a test sets a competition up as.
var Organizer = store.Actor{Kind: store.ActorUser, ID: "organizer"}

// World is a competition location and the model over it.
type World struct {
	Dir   string
	Store *store.Store
	Model *domain.Model

	t testing.TB
}

// New opens a fresh location in a temporary folder. Records get counted
// identifiers (id001, id002, …), so that a failure reads the same from run
// to run. A nil clock is the store's own. The store is closed when the test
// ends.
func New(t testing.TB, clock store.Clock) *World {
	t.Helper()
	return open(t, t.TempDir(), domain.New(nil, &domain.Counter{}), clock)
}

// Open opens the location in dir, which may hold a competition already.
// Records get random identifiers, as in the program: a counter started
// again would issue the identifiers the location already holds. The store
// is closed when the test ends; closing it earlier does no harm.
func Open(t testing.TB, dir string, clock store.Clock) *World {
	t.Helper()
	return open(t, dir, domain.New(nil, nil), clock)
}

func open(t testing.TB, dir string, m *domain.Model, clock store.Clock) *World {
	t.Helper()
	s, err := store.Open(dir, m, clock)
	if err != nil {
		t.Fatal(err)
	}
	w := &World{Dir: dir, Store: s, Model: m, t: t}
	t.Cleanup(func() { w.Store.Close() })
	return w
}

// requests counts the requests of every world in the test program, so that
// a log restored from one world into another holds no identifier the other
// will issue.
var requests atomic.Int64

// Request is a new request from the actor, with an identifier no other
// request in the test program has.
func (w *World) Request(actor store.Actor) domain.Request {
	return domain.Request{ID: fmt.Sprintf("test%d", requests.Add(1)), Actor: actor}
}

// Do issues a command as the actor and fails the test when it is refused.
// The command is completed in place, so its ID can be read afterwards.
func (w *World) Do(actor store.Actor, c domain.Command) {
	w.t.Helper()
	if _, err := w.Model.Do(context.Background(), w.Store, w.Request(actor), c); err != nil {
		w.t.Fatalf("%s: %v", c.Kind(), err)
	}
}

// Ring is a ring's seats as a test addresses them.
type Ring struct {
	ID string
	// Seats are the ring's seats by label: "Head judge", "Judge 1",
	// "Timekeeper".
	Seats map[string]domain.Seat
	// Head is the head judge's seat as an actor, Judges the judges' seats in
	// panel order.
	Head   store.Actor
	Judges []store.Actor
}

// Ring reads the seats of a ring.
func (w *World) Ring(id string) Ring {
	w.t.Helper()
	r := Ring{ID: id, Seats: map[string]domain.Seat{}}
	err := w.Store.Read(context.Background(), func(tx *sql.Tx) error {
		seats, err := domain.ListSeats(tx, id)
		for _, s := range seats {
			r.Seats[s.Label()] = s
			actor := store.Actor{Kind: store.ActorSeat, ID: s.ID}
			switch s.Kind {
			case domain.SeatHead:
				r.Head = actor
			case domain.SeatJudge:
				r.Judges = append(r.Judges, actor)
			}
		}
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

// Lakeside is the competition several packages test against, "Lakeside
// Open": one ring
// ("ring-1") with a head judge, five judges and a timekeeper, and one USWU
// ten-point event ("us") of three entries ("us/c0" to "us/c2") in running
// order.
type Lakeside struct {
	Ring    Ring
	Event   string
	Entries []string
}

// Lakeside creates that competition in the world, with the settings given.
func (w *World) Lakeside(settings domain.Settings) Lakeside {
	w.t.Helper()
	w.Do(Organizer, &domain.CompetitionCreate{Name: "Lakeside Open", Settings: settings})
	ring := &domain.RingCreate{Key: "ring-1", Name: "Ring 1"}
	w.Do(Organizer, ring)
	w.Do(Organizer, &domain.RingSeats{Ring: ring.ID, Judges: 5, Timekeeper: true})
	ev := &domain.EventCreate{Key: "us", Name: "USWU", RingKey: "ring-1", Ruleset: domain.RulesetRef{ID: "uswu-ten-point", Version: 1}}
	w.Do(Organizer, ev)
	l := Lakeside{Event: ev.ID}
	for i := 0; i < 3; i++ {
		c := &domain.CompetitorCreate{Key: fmt.Sprint("c", i), Name: fmt.Sprint("Competitor ", i)}
		w.Do(Organizer, c)
		en := &domain.EntryCreate{Key: fmt.Sprint("us/c", i), Event: ev.ID, Competitor: c.ID}
		w.Do(Organizer, en)
		l.Entries = append(l.Entries, en.ID)
	}
	l.Ring = w.Ring(ring.ID)
	return l
}
