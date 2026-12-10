// Package ring holds the ring controller's runtime: what the domain's
// commands cannot do on their own because it involves the clock or follows
// from another command. Today that is auto-advance (5.8) and calling a
// ring's first entry when its head judge sits down (5.10); the design's "one
// command at a time per ring" is kept by the store's single writer.
package ring

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// Settings keys read from the competition's settings (design §3).
const (
	SettingAutoAdvance        = "auto_advance"         // bool; on when absent
	SettingAutoAdvanceSeconds = "auto_advance_seconds" // number; DefaultAdvanceDelay when absent
)

// DefaultAdvanceDelay applies when auto-advance is on and no delay is set.
const DefaultAdvanceDelay = 8 * time.Second

// Enabled reports whether a competition's rings advance by themselves after
// a publish (5.8). They do unless the organizer has turned it off: a
// competition that never touched the setting advances.
func Enabled(s domain.Settings) bool {
	on, set := s[SettingAutoAdvance].(bool)
	return on || !set
}

// Advancer moves a ring to its next entry a set time after a publish unless
// auto-advance is turned off (5.8). It is cancelled by any head judge navigation,
// both by cancelling the pending timer and by the move's expected-state
// check, which refuses a move the head judge has pre-empted. An event
// boundary is crossed like any other move (5.7); the move records the
// seats whose panel position changed, for the head judge's notice.
//
// A pending advance is runtime state, not the competition's: it is not in
// the log, and the views built from the store know nothing of it. Due tells
// the gateway when a ring's advance is to fire, so that the head judge can
// be shown the count down to it (5.12), and OnArmed tells it that one was
// just armed, since the gateway has by then already pushed the views of the
// publish that armed it.
type Advancer struct {
	s     *store.Store
	m     *domain.Model
	clock func() domain.Instant
	Logf  func(format string, args ...any)
	// OnArmed, when set, is called with the ring's id after an advance has
	// been armed for it, outside any read of the store.
	OnArmed func(ringID string)

	mu      sync.Mutex
	pending map[string]*armed // by ring id
	stopped bool
	// AfterFunc lets tests replace the scheduling.
	afterFunc func(d time.Duration, f func()) *time.Timer
}

// armed is a pending advance: its timer, the entry the ring is to advance
// from, and the instant it is due.
type armed struct {
	timer *time.Timer
	from  string
	due   domain.Instant
}

// New makes an advancer over a store and model and subscribes it to the
// store's commits. clock supplies the instant stamped on the moves it
// issues; nil uses the system clock in the store's run.
func New(s *store.Store, m *domain.Model, clock func() domain.Instant) *Advancer {
	if clock == nil {
		run := store.NewRun()
		clock = func() domain.Instant {
			st := run.Now()
			return domain.Instant{Run: st.Run, Mono: st.Mono, Wall: st.Wall}
		}
	}
	a := &Advancer{s: s, m: m, clock: clock, Logf: log.Printf, pending: map[string]*armed{}, afterFunc: time.AfterFunc}
	s.Subscribe(a.onCommit)
	return a
}

// Start schedules advances for rings whose current routine is already
// published, which is how a pending advance survives a restart (17.2).
func (a *Advancer) Start(ctx context.Context) error {
	var armedRings []string
	defer func() { a.tellArmed(armedRings) }()
	return a.s.Read(ctx, func(tx *sql.Tx) error {
		rings, err := domain.ListRings(tx)
		if err != nil {
			return err
		}
		for _, r := range rings {
			if r.Status != domain.StatusActive {
				continue
			}
			cur, err := domain.GetCursor(tx, r.ID)
			if err != nil {
				return err
			}
			if cur.EntryID == "" {
				continue
			}
			published, err := allPublished(tx, r.ID)
			if err != nil {
				return err
			}
			if published && a.schedule(tx, r.ID, cur.EntryID) {
				armedRings = append(armedRings, r.ID)
			}
		}
		return nil
	})
}

// allPublished reports whether every current entry of the ring is published.
func allPublished(q domain.DB, ringID string) (bool, error) {
	current, err := domain.CurrentEntries(q, ringID)
	if err != nil || len(current) == 0 {
		return false, err
	}
	for _, id := range current {
		r, err := domain.GetRoutine(q, id)
		if err != nil {
			return false, err
		}
		if r == nil || r.State != domain.RoutinePublished {
			return false, nil
		}
	}
	return true, nil
}

func (a *Advancer) onCommit(entries []store.Entry) {
	for _, e := range entries {
		switch e.Kind {
		case "publish":
			var p domain.Publish
			if err := json.Unmarshal(e.Payload, &p); err != nil || p.RingID == "" {
				continue
			}
			ctx := context.Background()
			var scheduled bool
			a.s.Read(ctx, func(tx *sql.Tx) error {
				cur, err := domain.GetCursor(tx, p.RingID)
				if err != nil {
					return err
				}
				if ok, _ := allPublished(tx, p.RingID); ok {
					scheduled = a.schedule(tx, p.RingID, cur.EntryID)
				}
				return nil
			})
			if scheduled {
				a.tellArmed([]string{p.RingID})
			}
		case "ring.next", "ring.previous", "ring.goto":
			a.cancel(e.Target)
		case domain.KindCompetitionReset:
			a.cancelAll() // no ring has a current entry any more (13.10)
		case "seat.claim", "seat.assign":
			a.callFirst(e.Target)
		}
	}
}

// callFirst makes a ring's first entry current when a device has just taken
// its head judge seat and the ring has no current entry (5.10): the move the
// head judge would otherwise open with. It is an ordinary "next" issued by the
// server, so the first unpublished entry in running order is called and the
// ring's layout for its event is checked as for any move. A ring that cannot
// be moved — no entries, a layout that is not valid, a competition not
// running — is left as it is, for the head judge to call the first entry
// once it can be. Taking any other seat, and opening or reconnecting an
// application (5.6), calls nothing.
func (a *Advancer) callFirst(seatID string) {
	var ringID string
	err := a.s.Read(context.Background(), func(tx *sql.Tx) error {
		seat, err := domain.GetSeat(tx, seatID)
		if err != nil || seat == nil || seat.Kind != domain.SeatHead || seat.Device == "" {
			return err // a deferred assignment has not seated the device yet
		}
		cur, err := domain.GetCursor(tx, seat.RingID)
		if err != nil || cur.EntryID != "" {
			return err
		}
		ringID = seat.RingID
		return nil
	})
	if err != nil {
		a.Logf("calling the first entry for seat %s: %v", seatID, err)
		return
	}
	if ringID == "" {
		return
	}
	req := domain.Request{ID: fmt.Sprintf("ring-start/%s/%d", ringID, a.clock().Wall.UnixNano()), Actor: store.Actor{Kind: store.ActorSystem, ID: "ring-start"}}
	cmd := &domain.RingNext{}
	cmd.Ring = ringID
	if _, err := a.m.Do(context.Background(), a.s, req, cmd); err != nil {
		if _, ok := domain.IsRejection(err); ok {
			return // nothing to call yet, or the ring cannot run it
		}
		a.Logf("calling the first entry of ring %s: %v", ringID, err)
	}
}

// tellArmed reports the rings an advance was just armed for (OnArmed).
func (a *Advancer) tellArmed(rings []string) {
	if a.OnArmed == nil {
		return
	}
	for _, id := range rings {
		a.OnArmed(id)
	}
}

// schedule arms the ring's advance from the current cursor, replacing a
// pending one, and reports whether it armed one.
func (a *Advancer) schedule(q domain.DB, ringID, fromEntry string) bool {
	comp, err := domain.GetCompetition(q)
	if err != nil || comp == nil {
		return false
	}
	if !Enabled(comp.Settings) {
		return false
	}
	delay := DefaultAdvanceDelay
	if secs, ok := comp.Settings[SettingAutoAdvanceSeconds].(float64); ok && secs >= 0 {
		delay = time.Duration(secs * float64(time.Second))
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped {
		return false
	}
	if p := a.pending[ringID]; p != nil {
		p.timer.Stop()
	}
	due := a.clock()
	due.Mono += delay
	due.Wall = due.Wall.Add(delay)
	a.pending[ringID] = &armed{timer: a.afterFunc(delay, func() { a.fire(ringID, fromEntry) }), from: fromEntry, due: due}
	return true
}

// Stop cancels every pending advance and arms no more, for a program that
// is about to close the store. A pending advance is not lost: the next
// server to open the competition arms it again from the state (Start).
func (a *Advancer) Stop() {
	a.mu.Lock()
	a.stopped = true
	a.mu.Unlock()
	a.cancelAll()
}

func (a *Advancer) cancel(ringID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p := a.pending[ringID]; p != nil {
		p.timer.Stop()
		delete(a.pending, ringID)
	}
}

func (a *Advancer) cancelAll() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for ringID, p := range a.pending {
		p.timer.Stop()
		delete(a.pending, ringID)
	}
}

// fire issues the move as the server. A stale expectation means the head
// judge moved first, which is the intended outcome.
func (a *Advancer) fire(ringID, fromEntry string) {
	a.mu.Lock()
	delete(a.pending, ringID)
	a.mu.Unlock()
	req := domain.Request{ID: fmt.Sprintf("auto-advance/%s/%s/%d", ringID, fromEntry, a.clock().Wall.UnixNano()), Actor: store.Actor{Kind: store.ActorSystem, ID: "auto-advance"}}
	cmd := &domain.RingNext{Auto: true}
	cmd.Ring, cmd.Expect = ringID, fromEntry
	if _, err := a.m.Do(context.Background(), a.s, req, cmd); err != nil {
		if r, ok := domain.IsRejection(err); ok && (r.Code == domain.CodeStale || r.Code == domain.CodeWrongState) {
			return // the head judge moved first, or the ring is finished
		}
		a.Logf("auto-advance of ring %s: %v", ringID, err)
	}
}

// Due reports the advance armed for the ring: the entry the ring is to
// advance from and the instant it is due, in server time (5.12). The advance
// does nothing if the ring has meanwhile left that entry, if the routine was
// reopened or if no entry is left to call, so whoever shows it checks those
// against the ring's state.
func (a *Advancer) Due(ringID string) (from string, due domain.Instant, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.pending[ringID]
	if p == nil {
		return "", domain.Instant{}, false
	}
	return p.from, p.due, true
}

// Pending reports whether an advance is armed for the ring.
func (a *Advancer) Pending(ringID string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pending[ringID] != nil
}
