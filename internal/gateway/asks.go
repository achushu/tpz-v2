package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// A judge whose input is submitted can ask the head judge to reopen it
// (7.11). The ask decides nothing and changes no result, so it is not a
// command and is not in the log: the gateway keeps it in memory, as it keeps
// a ring's pending auto-advance, and a restart forgets it (the judge's
// screen then offers the ask again).
//
// An ask belongs to a seat and a routine, not to a device (design §1,
// decision 6): a device that takes the seat over shows it too. The ring view
// carries it (ViewRoutine.ReopenAsks), and the head judge's application
// marks the position and its Reopen button from the view alone; the server
// sends no notice, and the application raises none.

// reopenAsk is one ask: the seat, the routine, and the panel position the
// seat had under the routine's event when it asked.
type reopenAsk struct {
	seat, entry, panel, position string
}

// askKey names an ask: one for a seat and a routine.
type askKey struct {
	seat, entry string
}

// asks are the asks that stand or stood, by ring and then by seat and
// routine. A seat has one for each routine it asked about: with a pair on the
// floor a judge has two inputs submitted and may ask for both, and an ask for
// one must not take the place of the other's. (Kept by seat alone, the
// second ask removed the first from the view, the first screen asked again
// and removed the second, and so on without end.) A ring holds no more than
// its seats have asked for routines that were left unpublished; a publish
// and a reset remove them.
type asks struct {
	mu   sync.Mutex
	ring map[string]map[askKey]reopenAsk
}

// put keeps an ask and reports whether it is a new one: the same ask again
// changes nothing, and nobody is shown anything (one ask a seat and routine).
func (a *asks) put(ring string, ask reopenAsk) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ring == nil {
		a.ring = map[string]map[askKey]reopenAsk{}
	}
	if a.ring[ring] == nil {
		a.ring[ring] = map[askKey]reopenAsk{}
	}
	key := askKey{ask.seat, ask.entry}
	if a.ring[ring][key] == ask {
		return false
	}
	a.ring[ring][key] = ask
	return true
}

// of returns a ring's asks, a copy in no order.
func (a *asks) of(ring string) []reopenAsk {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.ring[ring]) == 0 {
		return nil
	}
	out := make([]reopenAsk, 0, len(a.ring[ring]))
	for _, ask := range a.ring[ring] {
		out = append(out, ask)
	}
	return out
}

// answered removes the asks for a routine that a command answered: one
// position's, a panel's with no position, the routine's with neither.
func (a *asks) answered(entry, panel, position string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, kept := range a.ring {
		for key, ask := range kept {
			if ask.entry == entry && (panel == "" || ask.panel == panel) && (position == "" || ask.position == position) {
				delete(kept, key)
			}
		}
	}
}

// clear removes every ask.
func (a *asks) clear() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ring = nil
}

// askAnswered removes the asks a committed command answers, before the
// commit's refresh builds the views. Whether an ask is shown is decided when
// a view is built (fillAsks), from the state the view reads, and that hides
// an answered ask by itself; it does not remove it. A position reopened and
// submitted again is locked again, and an ask left here would stand again,
// already answered. So a reopen and a clear remove the asks of their panel
// or position, and a publish those of its routine, or of both routines of a
// pair that it published together (23.7). An ask for a routine the
// ring left unpublished stays, and stands again if the ring comes back to
// it, since nobody answered it. A reset of the competition discards every
// input (13.10) and every ask with them: one left here would stand again
// when its seat next submitted for the same routine, with nobody asking.
func (g *Server) askAnswered(e store.Entry) {
	switch e.Kind {
	case domain.KindCompetitionReset:
		g.asks.clear()
	case "publish":
		for _, entry := range publishedBy(e) {
			g.asks.answered(entry, "", "")
		}
	case "panel.reopen", "panel.clear":
		var p struct {
			Panel    string `json:"panel"`
			Position string `json:"position"`
		}
		if json.Unmarshal(e.Payload, &p) != nil {
			return
		}
		g.asks.answered(e.Target, p.Panel, p.Position)
	}
}

// publishedBy names the routines that a publish made official: the one it
// targets, and the partner when a pair was published together (23.7).
func publishedBy(e store.Entry) []string {
	entries := []string{e.Target}
	var p struct {
		Both *domain.PublishPartner `json:"both"`
	}
	if json.Unmarshal(e.Payload, &p) == nil && p.Both != nil {
		entries = append(entries, p.Both.Entry)
	}
	return entries
}

// askReopen takes a judge device's ask for a routine. It is kept when the
// device's seat is a judge's with a position under the current event, the
// routine is current and unpublished, and the position's input for it is
// locked: a score or a checklist submitted and not reopened, or Done given.
// Anything else is logged and dropped: a notice has no answer, and the
// judge's screen follows the view either way.
func (g *Server) askReopen(ctx context.Context, device, entry string) {
	seat, err := g.seatOf(ctx, device)
	if err != nil {
		g.Logf("device %s: reading its seat for an ask to reopen: %v", device, err)
		return
	}
	if seat == nil || seat.Kind != domain.SeatJudge {
		g.Logf("device %s: an ask to reopen from a device that holds no judge's seat", device)
		return
	}
	view, err := readValue(ctx, g.store, func(tx *sql.Tx) (*domain.RingView, error) {
		return g.model.BuildRingView(tx, seat.RingID, domain.Viewer{Seat: seat})
	})
	if err != nil {
		g.Logf("%s: reading its ring for an ask to reopen: %v", seat.Label(), err)
		return
	}
	if view.Panel == nil || !strings.HasPrefix(view.Position, view.Panel.ID) {
		g.Logf("%s: an ask to reopen from a seat with no position under the current event", seat.Label())
		return
	}
	ask := reopenAsk{seat: seat.ID, entry: entry, panel: view.Panel.ID, position: strings.TrimPrefix(view.Position, view.Panel.ID)}
	locked := false
	for i := range view.Current {
		if r := &view.Current[i]; r.Entry == entry {
			locked = r.InputLocked(ask.panel, ask.position)
		}
	}
	if !locked {
		g.Logf("%s: an ask to reopen for a routine that is not on the floor, or with nothing submitted to reopen", seat.Label())
		return
	}
	if g.asks.put(seat.RingID, ask) {
		g.RefreshRing(seat.RingID)
	}
}

// fillAsks adds to a ring view the asks that stand, as its viewer may see
// them: every position's for the head judge and the organizer, a judge's own
// for the judge (judging is independent, design §6.2). An ask stands while
// its seat still has the position it asked from and that position's input
// for the routine is still locked, which is read from the view's own state,
// as the pending auto-advance is: a reopen, a publish or a move of the ring
// ends it by changing what the view reads. Nothing is removed here.
func (g *Server) fillAsks(v *domain.RingView, viewer domain.Viewer) {
	asked := g.asks.of(v.Ring.ID)
	if len(asked) == 0 {
		return
	}
	head := viewer.Organizer || (viewer.Seat != nil && viewer.Seat.Kind == domain.SeatHead)
	for _, ask := range asked {
		// The seat's position now, as this viewer is shown it.
		now := ""
		switch {
		case head:
			for i := range v.Seats {
				if v.Seats[i].ID == ask.seat {
					now = v.Seats[i].Position
				}
			}
		case viewer.Seat != nil && viewer.Seat.ID == ask.seat:
			now = v.Position
		}
		if now == "" || now != ask.panel+ask.position {
			continue
		}
		for i := range v.Current {
			if r := &v.Current[i]; r.Entry == ask.entry && r.InputLocked(ask.panel, ask.position) {
				r.ReopenAsks = append(r.ReopenAsks, now)
			}
		}
	}
	for i := range v.Current {
		slices.Sort(v.Current[i].ReopenAsks)
	}
}
