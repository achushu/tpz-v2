// Package clock is the server side of design §6.4 and the reference client
// algorithm. Server time is the server's monotonic clock, which no time
// synchronisation can move; the wall clock is recorded alongside for display
// and audit (6.6). Clients anchor a monotonic local timer to server time
// from round trips and never use their own date and time for anything that
// matters.
package clock

import (
	"sync"
	"time"

	"tpz/internal/store"
)

// Sample is one round trip as the client measured it: the client's monotonic
// readings at send and receive, and the server's stamp in between.
type Sample struct {
	ClientSend    time.Duration
	ClientReceive time.Duration
	Server        store.Stamp
}

// RTT is the round-trip time.
func (s Sample) RTT() time.Duration { return s.ClientReceive - s.ClientSend }

// Estimator is the client's clock estimate (design §6.4): the sample with the
// least delay anchors server time to the client's monotonic timer and is
// refreshed with every heartbeat. It is the reference the TypeScript sync
// module follows and what simulated clients use in tests.
type Estimator struct {
	mu      sync.Mutex
	anchor  *Sample
	samples int
	// MaxAge is how long an anchor may stand before a better or newer sample
	// replaces it regardless of delay; zero means forever.
	MaxAge time.Duration
}

// Add takes a round trip. A sample from another server run replaces the
// anchor outright, since monotonic readings do not span runs.
func (e *Estimator) Add(s Sample) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.samples++
	switch {
	case e.anchor == nil, e.anchor.Server.Run != s.Server.Run:
		e.anchor = &s
	case s.RTT() <= e.anchor.RTT():
		e.anchor = &s
	case e.MaxAge > 0 && s.ClientReceive-e.anchor.ClientReceive > e.MaxAge:
		e.anchor = &s
	}
}

// Ready reports whether an estimate exists. A client without one cannot mark
// or time (6.6, 22.7).
func (e *Estimator) Ready() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.anchor != nil
}

// Reset discards the estimate, as a client does on any sign of a gap: a
// missed heartbeat, the page becoming visible again, a reconnect.
func (e *Estimator) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.anchor = nil
}

// Now estimates server time at a client monotonic reading. The anchor's
// server stamp is taken to correspond to the midpoint of its round trip; the
// uncertainty is half the round trip.
func (e *Estimator) Now(clientMono time.Duration) (st store.Stamp, uncertainty time.Duration, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.anchor == nil {
		return store.Stamp{}, 0, false
	}
	a := e.anchor
	mid := a.ClientSend + a.RTT()/2
	elapsed := clientMono - mid
	return store.Stamp{Run: a.Server.Run, Mono: a.Server.Mono + elapsed, Wall: a.Server.Wall.Add(elapsed)}, a.RTT() / 2, true
}

// Offset is the difference between a device wall clock and server wall time
// at the anchor, for the health figures (19.2).
func (e *Estimator) Offset(deviceWallAtAnchor time.Time) (time.Duration, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.anchor == nil {
		return 0, false
	}
	return deviceWallAtAnchor.Sub(e.anchor.Server.Wall), true
}

// JumpDetector watches a wall clock against a monotonic clock and reports
// when the wall clock moved by more than the tolerance between two readings
// (6.6, 19.4). The server runs one on its own clock; clients report theirs.
type JumpDetector struct {
	mu        sync.Mutex
	last      *store.Stamp
	Tolerance time.Duration
}

// Observe takes a stamp and returns the jump when the wall clock moved
// against the monotonic clock by more than the tolerance since the last
// observation, else zero.
func (d *JumpDetector) Observe(st store.Stamp) time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	defer func() { d.last = &st }()
	if d.last == nil || d.last.Run != st.Run {
		return 0
	}
	monoDelta := st.Mono - d.last.Mono
	wallDelta := st.Wall.Sub(d.last.Wall)
	drift := wallDelta - monoDelta
	tol := d.Tolerance
	if tol == 0 {
		tol = time.Second
	}
	if drift > tol || drift < -tol {
		return drift
	}
	return 0
}
