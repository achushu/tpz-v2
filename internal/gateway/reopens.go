package gateway

import (
	"encoding/json"
	"strings"
	"sync"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// A judge whose input was reopened is told whether the head judge reopened the
// judge's own position or asked the whole panel to submit again (7.14). The
// state does not keep the difference: a reopened panel marks each position's
// row as a reopened position does, and a column for it would change the store's
// format for the sake of a sentence. So the gateway remembers it, as it does the
// asks to reopen (asks.go), and a restart forgets it: the judge then reads the
// message for a position.

// reopenedPanel names a panel of a routine.
type reopenedPanel struct {
	entry, panel string
}

// reopens are the panels that were reopened as a whole, each with the positions
// that were reopened alone since. A publish of the routine, a clear of the panel
// and a reset remove them, so there are no more than the routines left
// unpublished have panels.
type reopens struct {
	mu    sync.Mutex
	alone map[reopenedPanel]map[string]bool
}

// note keeps a reopen: of the whole panel with position "", which is then so
// for every position, or of one position, which is then no longer the panel's.
func (r *reopens) note(entry, panel, position string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := reopenedPanel{entry, panel}
	switch {
	case position == "":
		if r.alone == nil {
			r.alone = map[reopenedPanel]map[string]bool{}
		}
		r.alone[key] = map[string]bool{}
	case r.alone[key] != nil:
		r.alone[key][position] = true
	}
}

// withPanel says whether a position was last reopened with its whole panel.
func (r *reopens) withPanel(entry, panel, position string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	alone, whole := r.alone[reopenedPanel{entry, panel}]
	return whole && !alone[position]
}

// forget removes what is kept of a routine's panel, or with panel "" of all of
// the routine's.
func (r *reopens) forget(entry, panel string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key := range r.alone {
		if key.entry == entry && (panel == "" || key.panel == panel) {
			delete(r.alone, key)
		}
	}
}

// clear removes everything.
func (r *reopens) clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.alone = nil
}

// noteReopen keeps what a committed command says of reopened panels, before the
// commit's refresh builds the views.
func (g *Server) noteReopen(e store.Entry) {
	switch e.Kind {
	case domain.KindCompetitionReset:
		g.reopens.clear()
	case "publish":
		for _, entry := range publishedBy(e) {
			g.reopens.forget(entry, "")
		}
	case "panel.reopen", "panel.clear":
		var p struct {
			Panel    string `json:"panel"`
			Position string `json:"position"`
		}
		if json.Unmarshal(e.Payload, &p) != nil {
			return
		}
		if e.Kind == "panel.clear" {
			g.reopens.forget(e.Target, p.Panel)
			return
		}
		g.reopens.note(e.Target, p.Panel, p.Position)
	}
}

// fillReopens says in a judge's ring view which routines' input was reopened
// with the whole panel. It is about an input that does not stand: one submitted
// again is the judge's answer to it.
func (g *Server) fillReopens(v *domain.RingView) {
	if v.Panel == nil {
		return // no judge's, or a judge with no position under the event
	}
	position := strings.TrimPrefix(v.Position, v.Panel.ID)
	for i := range v.Current {
		r := &v.Current[i]
		r.ReopenedPanel = r.State != domain.RoutinePublished && !r.InputLocked(v.Panel.ID, position) && g.reopens.withPanel(r.Entry, v.Panel.ID, position)
	}
}
