package gateway

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// The office is every connection nobody in a ring waits for: the organizer's
// application, the public results pages and the venue-wide display. Their
// views span the competition and take long to build late in a day, so they
// are not refreshed by the goroutine that committed a command, as a ring's
// are, but by a pass of their own over a connection to the store of their
// own (22.2, design §6.2). Changes that come close together share a pass.

const (
	// officeInterval is the least time between the beginnings of two passes
	// that nobody hurries.
	officeInterval = time.Second
	// officePatience is how long an organizer's answer waits for the pass
	// that shows its effect. A connection that waits answers no heartbeat, and
	// a client whose heartbeat is unanswered when its next is due, after three
	// seconds, subscribes again: the limit stays below that.
	officePatience = 2 * time.Second
)

// office is the state of the passes, under Server.mu.
type office struct {
	// next is the pass asked for that has not begun, and under the one that
	// has; nil for none. Whatever was asked for is covered by one of the two,
	// since a pass reads the store only after it has begun.
	next, under *officePass
	running     bool // the goroutine is there
	began       time.Time
}

type officePass struct {
	hurry   chan struct{} // closed when the pass is not to wait for its second
	hurried bool
	done    chan struct{} // closed when the pass has ended
}

// office reports whether the connection is one of the office's.
func (p peer) office() bool {
	return p.organizer || p.public || p.display == ViewVenue
}

// askOffice asks for a pass over the office's connections: one that begins
// after this call, and so shows every change made before it. Its goroutine is
// started when there is none and ends when no pass is asked for, so an idle
// server has nothing to stop.
func (g *Server) askOffice() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closing || g.office.next != nil {
		return
	}
	g.office.next = &officePass{hurry: make(chan struct{}), done: make(chan struct{})}
	if !g.office.running {
		g.office.running = true
		g.serving.Add(1) // Close waits for it as for a connection
		go g.runOffice()
	}
}

// settleOffice waits until the office has been shown everything that was
// asked for before this call, at most officePatience, and hurries the pass
// that does it. An organizer's command is answered after it, so that the view
// of a change is there before the answer to it, which the application's pages
// and its undo rely on (13.9). With nothing outstanding it returns at once.
func (g *Server) settleOffice() {
	g.mu.Lock()
	p := g.office.next
	if p == nil {
		p = g.office.under
	}
	if p == nil {
		g.mu.Unlock()
		return
	}
	if !p.hurried {
		p.hurried = true
		close(p.hurry)
	}
	g.mu.Unlock()
	limit := time.NewTimer(officePatience)
	defer limit.Stop()
	select {
	case <-p.done:
	case <-limit.C:
	case <-g.stopping:
	}
}

// runOffice makes the passes asked for, one after another, until there is
// none or the server closes.
func (g *Server) runOffice() {
	defer g.serving.Done()
	for {
		g.mu.Lock()
		p, wait := g.office.next, time.Until(g.office.began.Add(officeInterval))
		if p == nil {
			g.office.running = false
			g.mu.Unlock()
			return
		}
		g.mu.Unlock()
		if wait > 0 {
			second := time.NewTimer(wait)
			select {
			case <-second.C:
			case <-p.hurry:
			case <-g.stopping:
			}
			second.Stop()
		}
		g.mu.Lock()
		g.office.next, g.office.under, g.office.began = nil, p, time.Now()
		conns := make([]*conn, 0, len(g.conns))
		for c := range g.conns {
			if c.peer().office() {
				conns = append(conns, c)
			}
		}
		g.mu.Unlock()
		g.refreshOffice(conns)
		g.mu.Lock()
		g.office.under = nil
		g.mu.Unlock()
		close(p.done)
	}
}

// refreshOffice is one pass: the organizers first, who may be waiting for it,
// then the venue's display, then the public.
func (g *Server) refreshOffice(conns []*conn) {
	rank := func(c *conn) int {
		switch p := c.peer(); {
		case p.organizer:
			return 0
		case !p.public:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(conns, func(a, b *conn) int { return cmp.Compare(rank(a), rank(b)) })
	// No seats are read: nobody in the office holds one.
	cache := &viewCache{data: map[string]built{}}
	for _, c := range conns {
		select {
		case <-g.stopping:
			return
		default:
		}
		g.refreshOne(c, cache)
	}
}

// refreshOne refreshes one connection of the office. Nothing above this
// goroutine recovers from a panic, so a view that cannot be built would
// otherwise end the program, and every ring with it (16.11).
func (g *Server) refreshOne(c *conn, cache *viewCache) {
	defer func() {
		if r := recover(); r != nil {
			actor := c.peer().actor
			g.Logf("connection %s/%s: panic refreshing its views: %v; %s", actor.Kind, actor.ID, r, debug.Stack())
		}
	}()
	c.refresh(cache)
}

// ---- views kept by the log ----

// kept is something that follows from the log alone and takes long to work
// out: it is built again only when the log has grown. One build of it runs at
// a time, and whoever else wants it waits for that one, so that fifty results
// pages that reconnect together cost one build.
type kept struct {
	mu sync.Mutex
	b  built // no data until it was built once
}

// get returns what build makes of the state as it is now, marshalled, read
// through the group of connections given.
func (k *kept) get(ctx context.Context, g *Server, r store.Readers, build func(tx *sql.Tx) (any, error)) (built, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	err := g.store.View(ctx, r, func(tx *sql.Tx) error {
		b, err := g.stamped(tx)
		if err != nil || (k.b.data != nil && k.b.stamp.seq == b.stamp.seq) {
			return err
		}
		v, err := build(tx)
		if err != nil {
			return err
		}
		if b.data, err = json.Marshal(v); err != nil {
			return err
		}
		k.b = b
		return nil
	})
	if err != nil {
		return built{}, err
	}
	return k.b, nil
}

// keptView returns where a view that depends on the log alone is kept, and
// how it is built; nil for a view that shows more than the log: connections,
// health, a pending advance.
func (g *Server) keptView(view string, organizer bool) (*kept, func(tx *sql.Tx) (any, error)) {
	switch view {
	case ViewManage:
		return &g.kept.manage, func(tx *sql.Tx) (any, error) { return g.model.BuildManageView(tx) }
	case ViewVenue, ViewDisplay + ":" + ViewVenue:
		return &g.kept.venue, func(tx *sql.Tx) (any, error) { return g.model.BuildVenueView(tx) }
	case ViewResults:
		// The organizer's copy, or the public copy, empty until the
		// organizer makes results public (15.7); it fills in live.
		k := &g.kept.public
		if organizer {
			k = &g.kept.results
		}
		return k, func(tx *sql.Tx) (any, error) {
			return g.model.BuildResultsView(tx, domain.ResultsOptions{Organizer: organizer, Public: g.resultsPublic(tx)})
		}
	}
	return nil, nil
}
